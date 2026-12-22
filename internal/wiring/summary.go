package wiring

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/metrics"
	"gelt/internal/money"
	drift "gelt/pkg/portfolio"
	"gelt/pkg/reportdir"
	"gelt/pkg/store"
	"gelt/pkg/telemetry"
)

type fillHistory struct {
	fills []accounting.Fill
	dust  money.Decimal
}

func (r *replay) recordFill(step store.BarStep, f store.FleetFill, dust money.Decimal) {
	id := step.Book.StrategyID
	h := r.history[id]
	fill := accounting.Fill{ID: f.ID, Asset: step.Bar.Symbol, At: step.Bar.Timestamp,
		Side: f.Side, Quantity: f.Qty, Price: f.Price, Fee: f.FeeUSD}
	if fill.Side == "sell" {
		fill.Method = accounting.FIFO
	}
	h.fills = append(h.fills, fill)
	h.dust = h.dust.Add(dust)
	r.history[id] = h
}

type bookSummary struct {
	Strategy string            `json:"strategy_id"`
	Slot     int               `json:"metrics_slot"`
	Mark     string            `json:"close_usd"`
	Dust     string            `json:"dust_usd"`
	Net      string            `json:"net_pnl_usd"`
	Ledger   accounting.Report `json:"accounting_before_dust"`
}

// Shadowfleet debits rounding dust on both buys and sales. The lot ledger
// uses only execution price, quantity and actual fee. Compare the two at
// the same close, restoring the separately journaled dust exactly once.
func (h fillHistory) reconcile(step store.BarStep, slot int) (bookSummary, error) {
	b, mark := step.Book, step.Bar.Close
	ledger, err := accounting.Replay(step.Bar.Symbol, h.fills, mark, 0)
	if err != nil {
		return bookSummary{}, err
	}
	if b.Cash.Add(b.Qty.Mul(mark)) != b.Equity || ledger.Fees != b.Fees {
		return bookSummary{}, errors.New("closing valuation or fee mismatch")
	}
	net := b.Equity.Sub(*step.Initial)
	if err = ledger.Reconcile(b.Qty, net.Add(h.dust)); err != nil {
		return bookSummary{}, err
	}
	return bookSummary{Strategy: b.StrategyID, Slot: slot, Mark: mark.Fixed(18),
		Dust: h.dust.Fixed(18), Net: net.Fixed(18), Ledger: ledger}, nil
}

type replaySummary struct {
	Schema  string          `json:"schema"`
	Source  string          `json:"tape_sha256"`
	Last    time.Time       `json:"last_bar"`
	Books   []bookSummary   `json:"books"`
	Plan    drift.DriftPlan `json:"hypothetical_drift"`
	Metrics string          `json:"openmetrics"`
}

func (r *replay) summarize(ctx context.Context, log telemetry.TelemetryLogger) (replaySummary, error) {
	s := replaySummary{Schema: "gelt.synthetic.spine.v1", Source: r.source, Last: r.final[0].Bar.Timestamp}
	var snapshot metrics.Snapshot
	var cash money.Decimal
	var assets []drift.DriftAsset
	index := map[string]int{}
	for i, step := range r.final {
		b := step.Book
		row, err := r.history[b.StrategyID].reconcile(step, i+1)
		if err != nil {
			return s, fmt.Errorf("%s: %w", b.StrategyID, err)
		}
		s.Books = append(s.Books, row)
		cash = cash.Add(b.Cash)
		k, ok := index[step.Bar.Symbol]
		if !ok {
			k = len(assets)
			index[step.Bar.Symbol] = k
			assets = append(assets, drift.DriftAsset{Symbol: step.Bar.Symbol, Price: step.Bar.Close, BenefitRate: money.MustParse("0.01")})
		}
		assets[k].Quantity = assets[k].Quantity.Add(b.Qty)
		// The gauge describes current loss from peak, not the worst historical drawdown.
		loss := b.PeakEquity.Sub(b.Equity).Mul(money.Int(10000)).Quo(b.PeakEquity)
		snapshot.Books = append(snapshot.Books, metrics.Book{Slot: row.Slot,
			EquityUSD: b.Equity.Fixed(18), DrawdownBPS: loss.Float64()})
		log.Log(ctx, telemetry.SeverityInfo, "synthetic replay reconciled",
			telemetry.Field{Key: "strategy_id", Value: row.Strategy},
			telemetry.Field{Key: "asset", Value: row.Ledger.Asset},
			telemetry.Field{Key: "net_pnl_usd", Value: row.Net})
	}
	// A separate hypothetical allocation of synthetic holdings only. Never
	// add the governor's protected owner lot or feed decisions back as fills.
	for i := range assets {
		assets[i].TargetWeight = money.MustParse("0.9").Quo(money.Int(int64(len(assets))))
	}
	plan, err := drift.PlanDrift(cash, assets, drift.DriftPolicy{Band: money.MustParse("0.01"),
		MinNotional: money.Int(10), FeeRate: money.MustParse("0.0025"), SlippageRate: money.MustParse("0.0005")})
	if err != nil {
		return s, err
	}
	s.Plan = plan
	var exporter metrics.Exporter
	if err = exporter.Publish(snapshot); err != nil {
		return s, err
	}
	out := httptest.NewRecorder()
	exporter.ServeHTTP(out, httptest.NewRequestWithContext(ctx, http.MethodGet, "/metrics", nil))
	if out.Code != http.StatusOK {
		return s, errors.New("failed to render replay metrics")
	}
	s.Metrics = out.Body.String()
	return s, nil
}

func (r *replay) export(ctx context.Context) ([]byte, error) {
	var diagnostics bytes.Buffer
	log := telemetry.NewSlogBackend(&diagnostics, slog.LevelInfo)
	s, err := r.summarize(ctx, log)
	if err != nil {
		return nil, err
	}
	if err = log.Flush(ctx); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	// Stage the entire export before publishing. Only shadow-status.json
	// enters the reportdir allowlist. Wall-clock diagnostics stay outside.
	stage, err := os.MkdirTemp(r.dir, ".reports-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err = os.WriteFile(filepath.Join(stage, "shadow-status.json"), raw, 0600); err != nil {
		return nil, err
	}
	bundle, err := reportdir.LoadDirectory(stage)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(stage, "report-bundle.json"), bundle, 0600); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(stage, "telemetry.jsonl"), diagnostics.Bytes(), 0600); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = os.Rename(stage, filepath.Join(r.dir, "reports")); err != nil {
		return nil, err
	}
	return raw, nil
}
