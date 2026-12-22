package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"gelt/internal/execsim"
	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/pkg/store"
)

type entry struct {
	Bars  []shadowfleet.Bar
	Fills []struct {
		Symbol, Side                             string
		Price, Qty, FeeUSD, SlippageUSD, DustUSD *big.Rat
	}
}

// Convert only finite storage fields. A recurring drawdown cannot be
// written to fleet v1 without losing information.
func exact(values map[*money.Decimal]*big.Rat) error {
	for dst, src := range values {
		if src == nil {
			return errors.New("missing fleet value")
		}
		places, finite := src.FloatPrec()
		if !finite {
			return errors.New("store v1 cannot persist recurring exact field")
		}
		d, err := money.Parse(src.FloatString(places))
		if err != nil {
			return err
		}
		*dst = d
	}
	return nil
}

func (r *replay) step(s shadowfleet.State, line []byte) (store.BarStep, error) {
	var step store.BarStep
	var ev entry
	p := s.Legs[0]
	if json.Unmarshal(line, &ev) != nil || len(ev.Bars) != 1 || ev.Bars[0].Symbol != p.Symbol || !ev.Bars[0].T.Equal(s.Last) || len(ev.Fills) > 1 {
		return step, errors.New("invalid replay ledger entry")
	}
	bar := ev.Bars[0]
	frame, layout := "1d", time.DateOnly
	if r.interval == time.Hour {
		frame, layout = "1h", time.RFC3339
	}
	step.Bar = store.MarketBar{Timestamp: s.Last, Symbol: p.Symbol, Timeframe: frame, Source: "replay:" + r.source}
	b := &step.Bar
	for dst, raw := range map[*money.Decimal]string{&b.Open: bar.O, &b.High: bar.H, &b.Low: bar.L, &b.Close: bar.C, &b.Volume: bar.V} {
		d, err := money.Parse(raw)
		if err != nil {
			return step, err
		}
		*dst = d
	}
	step.Regime = p.Regime
	step.Initial = new(money.Decimal)
	step.Book = store.VirtualBook{StrategyID: s.ID, Mode: s.Mode, LastBar: s.Last, Freshness: s.Freshness}
	v := &step.Book
	if err := exact(map[*money.Decimal]*big.Rat{
		step.Initial: s.Initial, &v.Cash: p.Cash, &v.Qty: p.Qty, &v.Basis: p.Basis, &v.RealizedPnL: p.Realized,
		&v.Fees: p.Fees, &v.Equity: s.Equity, &v.PeakEquity: s.Peak,
	}); err != nil {
		return step, err
	}
	for _, f := range ev.Fills {
		var dust money.Decimal
		fill := store.FleetFill{ID: s.Last.Format(layout), Side: f.Side}
		if err := exact(map[*money.Decimal]*big.Rat{&dust: f.DustUSD, &fill.Qty: f.Qty, &fill.Price: f.Price, &fill.FeeUSD: f.FeeUSD, &fill.SlippageUSD: f.SlippageUSD}); err != nil {
			return step, err
		}
		if f.Symbol != p.Symbol || dust.Sign() < 0 || fill.Qty.Sign() <= 0 || fill.Price.Sign() <= 0 {
			return step, errors.New("invalid ledger fill")
		}
		sim, err := simulate(s.ID, r.manifests[s.Config], *b, fill)
		if err != nil {
			return step, err
		}
		if err = r.reports.Encode(sim); err != nil {
			return step, err
		}
		step.Fills = append(step.Fills, fill)
		r.recordFill(step, fill, dust)
	}
	return step, nil
}

// Drawdown is a storage column only. Check all books after the
// governor has processed the close and before committing any book.
func storageDrawdowns(states []shadowfleet.State, steps []store.BarStep) error {
	for i, s := range states {
		if err := exact(map[*money.Decimal]*big.Rat{&steps[i].Book.Drawdown: s.Drawdown}); err != nil {
			return err
		}
	}
	return nil
}

// Synthetic top of book, not a historical quote. Shadowfleet charges
// buys on gross cash before quantity truncation. Calibrate the equivalent
// notional fee rate exactly so shortfall explains that same receipt.
func simulate(id string, manifest []byte, b store.MarketBar, f store.FleetFill) (execsim.Report, error) {
	var m struct {
		Slip int64 `json:"slippage_bps"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return execsim.Report{}, err
	}
	scale := money.Int(10000)
	spread := b.Open.Mul(money.Int(m.Slip)).Quo(scale)
	q := execsim.Quote{Time: b.Timestamp, Symbol: b.Symbol, Source: "synthetic-open", Bid: b.Open.Sub(spread), Ask: b.Open.Add(spread), BidSize: f.Qty, AskSize: f.Qty}
	report, err := execsim.Simulate(execsim.Decision{
		Strategy: id, Symbol: b.Symbol, Side: f.Side, Qty: f.Qty, Participation: money.Int(1),
		Taker: f.FeeUSD.Mul(scale).Quo(f.Price.Mul(f.Qty)), Quotes: []execsim.Quote{q},
	})
	if err != nil {
		return report, err
	}
	if report.Fill.Qty != f.Qty || report.Fill.Price != f.Price || report.Fill.Fee == nil || *report.Fill.Fee != f.FeeUSD || spread.Mul(f.Qty) != f.SlippageUSD {
		return report, errors.New("quote simulation does not match daily fill")
	}
	return report, nil
}

func (r *replay) persist(ctx context.Context, states []shadowfleet.State, steps []store.BarStep, dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "snapshot.json")) // #nosec G304 -- local lifecycle output
	if err != nil {
		return err
	}
	var snap lifecycle.Snapshot
	if json.Unmarshal(raw, &snap) != nil || !snap.Locked || snap.Mode != "replay" || len(snap.Recent) < len(states) || snap.Cash != money.Int(1) {
		return errors.New("invalid or unlocked lifecycle snapshot")
	}
	receipts := snap.Recent[len(snap.Recent)-len(states):]
	for i, s := range states {
		rec := receipts[i]
		if rec.ID != s.ID || rec.Digest != s.Config || rec.From != "shadow_active" || rec.To != rec.From || !rec.At.Equal(s.Last.Add(r.interval)) {
			return errors.New("unexpected lifecycle transition or identity")
		}
		if s.Bars == 1 {
			err = r.db.RegisterStrategy(ctx, store.Strategy{ID: s.ID, RuleDigest: s.Config, Symbol: s.Legs[0].Symbol, SchemaName: "shadowfleet.manifest.v1", Stage: rec.From, ConfigJSON: string(r.manifests[s.Config]), CreatedUTC: s.TradeFrom})
			if err != nil {
				return err
			}
		}
		if err = r.db.ApplyBarStep(ctx, steps[i]); err != nil {
			return err
		}
		metrics, err := json.Marshal(rec.Metrics)
		if err != nil {
			return err
		}
		if err = r.db.AppendReceipt(ctx, store.LifecycleReceipt{IdempotencyKey: rec.Key, Seq: int64(rec.Seq), Timestamp: rec.At, StrategyID: rec.ID, FromStage: rec.From, ToStage: rec.To, RuleDigest: rec.Digest, ReasonCode: rec.Reason, MetricsJSON: string(metrics)}); err != nil {
			return err
		}
		stored, err := r.db.Book(ctx, s.ID)
		if err != nil {
			return err
		}
		if stored != steps[i].Book {
			return fmt.Errorf("SQLite readback mismatch for %s", s.ID)
		}
	}
	return nil
}
