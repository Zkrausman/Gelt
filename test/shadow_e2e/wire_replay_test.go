//go:build linux

package shadow_e2e

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/books"
	"gelt/internal/execsim"
	"gelt/internal/money"
	"gelt/pkg/risk"
	"gelt/pkg/store"
)

type oracle struct {
	Symbols []string
	Replay  struct {
		T0       time.Time
		Bars     int             `json:"bars_per_symbol"`
		Seconds  int             `json:"step_s"`
		Initial  money.Decimal   `json:"initial_usd"`
		Taker    int64           `json:"taker_bps"`
		Open     money.Decimal   `json:"open_price"`
		Exit     []money.Decimal `json:"exit_price"`
		Seed     []uint64        `json:"shuffle_seed"`
		Turn     int
		Strategy store.Strategy
		Step     struct {
			Timeframe, Source, Regime, Mode, Freshness string
			Volume                                     money.Decimal
		}
		PnL    []string
		Digest string `json:"pnl_sha256"`
		Size   int    `json:"jsonl_bytes"`
		Hash   string `json:"jsonl_sha256"`
		Risk   struct {
			Bar, CooldownBars     uint64
			MaxSnapshotAgeSeconds int64
			Weights, Price, Cash  money.Decimal
			Loss                  money.Decimal `json:"loss_bps"`
			Qty                   money.Decimal `json:"btc_qty"`
		}
	} `json:"replay_oracle"`
}

func check(t *testing.T, err error) { require(t, err == nil, err) }
func require(t *testing.T, ok bool, details ...any) {
	t.Helper()
	if !ok {
		t.Fatal(details...)
	}
}

func fixture(t *testing.T) oracle {
	var f oracle
	data, err := os.ReadFile("../../testdata/wire_contracts.json")
	check(t, err)
	require(t, fmt.Sprintf("%x", sha256.Sum256(data)) == "cdb1ac14ccf88fde6c8b91f316174fb894213ff64bbc7e9c55eac4e1d3a945bf", "corpus drift")
	check(t, json.Unmarshal(data, &f))
	return f
}

func TestReplay(t *testing.T) {
	f := fixture(t)
	o := f.Replay
	var baseline string
	for mode, offset := range []int{0, -420, 330, 0, 0} {
		path := filepath.Join(t.TempDir(), "fleet.db")
		db, err := store.OpenFleetStore(path)
		check(t, err)
		t.Cleanup(func() { check(t, db.Close()) })
		ctx, zone := t.Context(), time.FixedZone("fixture", offset*60)
		export := func() []byte {
			var buf bytes.Buffer
			check(t, db.ExportJSONL(ctx, &buf))
			return buf.Bytes()
		}
		type tick struct {
			at       time.Time
			asset, i int
		}
		var ticks, held []tick
		for k, s := range f.Symbols {
			st := o.Strategy
			st.ID, st.Symbol, st.CreatedUTC = s, s, o.T0.In(zone)
			check(t, db.RegisterStrategy(ctx, st))
			for i := range o.Bars {
				ticks = append(ticks, tick{o.T0.Add(time.Duration(i*o.Seconds) * time.Second).In(zone), k, i})
			}
		}
		if mode == 1 {
			slices.Reverse(ticks)
		} else if mode == 2 {
			rand.New(rand.NewPCG(o.Seed[0], o.Seed[1])).Shuffle(len(ticks), func(i, j int) { ticks[i], ticks[j] = ticks[j], ticks[i] }) // #nosec G404 -- reproducible fixture order
		}
		if mode != 4 { // Mode 4 preserves the generated BTC-first, then ETH schedule.
			slices.SortFunc(ticks, func(a, b tick) int { return cmp.Or(a.at.Compare(b.at), a.asset-b.asset) })
		}
		one := money.Int(1)
		for n := 0; n < len(ticks); n++ {
			x := ticks[n]
			s, p := f.Symbols[x.asset], o.Open
			if x.i >= o.Turn {
				p = o.Exit[x.asset]
			}
			b := store.VirtualBook{StrategyID: s, Mode: o.Step.Mode, Freshness: o.Step.Freshness, Cash: o.Initial, PeakEquity: o.Initial}
			if x.i > 0 {
				b, err = db.Book(ctx, s)
				check(t, err)
			}
			b.LastBar = x.at.UTC()
			step := store.BarStep{Initial: &o.Initial, Regime: o.Step.Regime, Bar: store.MarketBar{Symbol: s, Timestamp: x.at, Timeframe: o.Step.Timeframe, Source: o.Step.Source, Open: p, High: p, Low: p, Close: p, Volume: o.Step.Volume}}
			gap := mode == 3 && x.asset == 0 && x.i >= o.Turn && n < 2*o.Bars
			if x.i == 0 || x.i == o.Turn {
				side := map[int]string{0: "buy", o.Turn: "sell"}[x.i]
				d := execsim.Decision{Strategy: s, Symbol: s, Side: side, Qty: one, Participation: one, Taker: money.Int(o.Taker)}
				if !gap {
					d.Quotes = []execsim.Quote{{Symbol: s, Time: x.at, Source: o.Step.Source, Bid: p, Ask: p, BidSize: one, AskSize: one}}
				}
				report, e := execsim.Simulate(d)
				if gap {
					require(t, errors.Is(e, execsim.ErrGap), e)
				} else {
					check(t, e)
					fill := report.Fill
					require(t, fill.Price == p && fill.Qty == one && fill.Fee != nil && *fill.Fee == p.Quo(money.Int(400)), fill)
					fee := *fill.Fee
					b.Fees = b.Fees.Add(fee)
					if side == "buy" {
						b.Qty, b.Basis = one, p.Add(fee)
						b.Cash = b.Cash.Sub(b.Basis)
					} else {
						b.Cash = b.Cash.Add(p).Sub(fee)
						b.RealizedPnL = p.Sub(fee).Sub(b.Basis)
						b.Qty, b.Basis = money.Int(0), money.Int(0)
					}
					step.Fills = []store.FleetFill{{ID: s + side, Side: side, Price: p, Qty: one, FeeUSD: fee}}
				}
			}
			if gap {
				held = append(held, x)
				continue
			}
			b.Equity = b.Cash.Add(b.Qty.Mul(p))
			if b.Equity.Cmp(b.PeakEquity) > 0 {
				b.PeakEquity = b.Equity
			}
			b.Drawdown = b.PeakEquity.Sub(b.Equity).Quo(b.PeakEquity)
			step.Book = b
			check(t, db.ApplyBarStep(ctx, step))
			got, e := db.Book(ctx, s)
			check(t, e)
			require(t, got == b && got.Cash.Add(got.Basis) == o.Initial.Add(got.RealizedPnL) && got.Equity == o.Initial.Add(p.Sub(o.Open)).Sub(got.Fees), got)
			if x.i == o.Turn && x.asset == 0 {
				before := export()
				for _, want := range []error{store.ErrDuplicate, store.ErrConflict} {
					e = db.ApplyBarStep(ctx, step)
					require(t, errors.Is(e, want) && bytes.Equal(before, export()), e, want)
					step.Bar.High = step.Bar.High.Add(one)
				}
			}
			if mode == 2 && n == 23 {
				check(t, db.Close())
				db, err = store.OpenFleetStore(path)
				check(t, err)
			}
			if mode == 3 && n == 2*o.Bars-1 {
				for i, sym := range f.Symbols {
					book, e := db.Book(ctx, sym)
					check(t, e)
					require(t, book.LastBar.Equal(o.T0.Add(time.Duration([]int{11, 23}[i]*o.Seconds)*time.Second)), book)
				}
				ticks = append(ticks, held...)
			}
		}
		check(t, db.VerifyIntegrity(ctx))
		raw := export()
		baseline = cmp.Or(baseline, string(raw))
		var pnl string
		for i, s := range f.Symbols {
			b, e := db.Book(ctx, s)
			check(t, e)
			r, ok := new(big.Rat).SetString(b.RealizedPnL.String())
			require(t, ok && r.RatString() == o.PnL[i], b)
			pnl += s + "=" + r.RatString() + "\n"
		}
		t.Logf("mode=%d bytes=%d jsonl=%x pnl=%x", mode, len(raw), sha256.Sum256(raw), sha256.Sum256([]byte(pnl)))
		require(t, baseline == string(raw) && len(raw) == o.Size && fmt.Sprintf("%x", sha256.Sum256(raw)) == o.Hash && fmt.Sprintf("%x", sha256.Sum256([]byte(pnl))) == o.Digest, "oracle mismatch")
	}
}

func TestRisk(t *testing.T) {
	o := fixture(t).Replay
	r := o.Risk
	floor := money.MustParse("0.000207247")
	eq := r.Cash.Add(r.Qty.Mul(r.Price))
	for _, tc := range []struct {
		age         int
		qty, reason string
	}{{300, "0.000000001", ""}, {0, "0.000000002", "OWNER_BTC_FLOOR_PROTECTED"}, {-1, "0.000000001", "INVALID_SNAPSHOT"}, {301, "0.000000001", "STALE_EQUITY_SNAPSHOT"}} {
		g, e := risk.NewGovernor(risk.GovernorPolicy{MaxGrossExposure: r.Weights, MaxAssetWeight: r.Weights, MaxClusterWeight: r.Weights, MaxDailyLossBPS: r.Loss, MaxRollingDrawdownBPS: r.Loss, CooldownBars: r.CooldownBars, MaxSnapshotAgeSeconds: r.MaxSnapshotAgeSeconds, OwnerBTCFloor: floor})
		check(t, e)
		s := risk.GovernorSnapshot{AsOf: o.T0, Bar: r.Bar, Equity: eq, DayOpenEquity: eq, RollingPeakEquity: eq, Cash: r.Cash, Positions: map[string]risk.SpotMark{books.Pair: {Qty: r.Qty, Price: r.Price}}}
		d := g.PreTrade(o.T0.Add(time.Duration(tc.age)*time.Second), s, risk.SpotProposal{Symbol: books.Pair, Side: "SELL", Qty: money.MustParse(tc.qty)})
		if tc.reason == "" {
			require(t, d.Action == risk.Allow && r.Qty.Sub(d.ApprovedQty) == floor, d)
		} else if d.Action != risk.Block || !d.ApprovedQty.IsZero() || !slices.Equal(d.ReasonCodes, []string{tc.reason}) {
			t.Fatal(d)
		}
	}
}

func TestStop(t *testing.T) {
	at := fixture(t).Replay.T0
	a := books.Approval{Strategy: books.Fixed, ConfigSHA256: books.FixedDigest, Initial: books.Ticket, Proof: books.Evidence{Synthetic: true, Status: "PASS", ReceiptID: "demo", Strategy: books.Fixed, ConfigSHA256: books.FixedDigest}}
	for _, stop := range []bool{true, false} {
		dir := filepath.Join(t.TempDir(), "journal")
		check(t, os.Mkdir(dir, 0700))
		j := books.Journal{Dir: dir, Account: "fx"}
		check(t, j.Init(books.Plan{Approvals: []books.Approval{a}, Cap: books.Ticket, Windows: []books.Window{{Run: "r", Start: at, End: at.Add(2 * time.Hour)}}}))
		_, e := j.Tick(books.Sample{At: at})
		check(t, e)
		if stop {
			check(t, j.Stop())
			check(t, j.Stop())
		}
		before, e := j.Read()
		check(t, e)
		j = books.Journal{Dir: dir, Account: "fx"}
		_, e = j.Tick(books.Sample{At: at.Add(time.Hour)})
		require(t, stop && errors.Is(e, books.ErrHold) || !stop && e == nil, e)
		after, e := j.Read()
		check(t, e)
		require(t, len(before.Decisions) == 1 && after.Stopped == stop && ((stop && reflect.DeepEqual(before, after)) || (!stop && len(after.Decisions) == 2)), after)
	}
}
