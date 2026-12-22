//go:build linux

package chaos_soak

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gelt/internal/execsim"
	"gelt/internal/money"
	"gelt/pkg/store"
)

func open(t *testing.T, path string) *store.FleetStore {
	t.Helper()
	db, err := store.OpenFleetStore(path)
	check(t, err)
	t.Cleanup(func() { check(t, db.Close()) })
	return db
}

func counted(t *testing.T, db *store.FleetStore, fills, points int) []byte {
	t.Helper()
	check(t, db.VerifyIntegrity(t.Context()))
	var b bytes.Buffer
	check(t, db.ExportJSONL(t.Context(), &b))
	counts := map[string]int{}
	for line := range bytes.Lines(b.Bytes()) {
		var rec struct{ Table string }
		check(t, json.Unmarshal(line, &rec))
		counts[rec.Table]++
	}
	if counts["fills"] != fills || counts["equity_points"] != points || counts["market_bars"] != points {
		t.Fatal(counts)
	}
	return b.Bytes()
}

func spreadStep(t *testing.T, r row, side string, b store.VirtualBook) store.BarStep {
	t.Helper()
	one, initial, p := money.Int(1), money.Int(100000), money.MustParse(r.O)
	half := p.Mul(money.Int(r.Spread)).Quo(money.Int(20000))
	q := execsim.Quote{Time: r.T, Source: r.Provenance, Symbol: r.Symbol, Bid: p.Sub(half), Ask: p.Add(half), AskSize: one, BidSize: one}
	report, err := execsim.Simulate(execsim.Decision{Strategy: r.Symbol, Symbol: r.Symbol, Side: side, Qty: one, Participation: one, Taker: money.Int(25), Quotes: []execsim.Quote{q}})
	check(t, err)
	f := report.Fill
	if report.Spread != money.Int(r.Spread).Quo(money.Int(2)) || f.Qty != one || f.Fee == nil || *f.Fee != f.Price.Quo(money.Int(400)) {
		t.Fatal(report)
	}
	if side == "buy" {
		b = store.VirtualBook{StrategyID: r.Symbol, Mode: "replay", Freshness: "current", Qty: one, Basis: f.Price.Add(*f.Fee), PeakEquity: initial}
		b.Cash = initial.Sub(b.Basis)
	} else {
		proceeds := f.Price.Sub(*f.Fee)
		b.RealizedPnL = proceeds.Sub(b.Basis)
		b.Cash = b.Cash.Add(proceeds)
		b.Basis, b.Qty = money.Int(0), money.Int(0)
	}
	b.Fees = b.Fees.Add(*f.Fee)
	b.LastBar = r.T
	c := money.MustParse(r.C)
	b.Equity = b.Cash.Add(b.Qty.Mul(c))
	if b.Equity.Cmp(b.PeakEquity) > 0 {
		b.PeakEquity = b.Equity
	}
	b.Drawdown = b.PeakEquity.Sub(b.Equity).Quo(b.PeakEquity)
	return store.BarStep{Initial: &initial, Book: b, Regime: "stress", Bar: store.MarketBar{Symbol: r.Symbol, Timeframe: "1d", Timestamp: r.T, Open: p, High: money.MustParse(r.H), Low: money.MustParse(r.L), Close: c, Volume: money.MustParse(r.V), Source: r.Provenance}, Fills: []store.FleetFill{{ID: side, Side: side, Qty: one, Price: f.Price, FeeUSD: *f.Fee, SlippageUSD: half}}}
}

func TestSpreadRestart(t *testing.T) {
	const dbName = "spread.db"
	if os.Getenv("GELT_CHAOS_CHILD") == "1" {
		var first store.BarStep
		check(t, json.NewDecoder(os.Stdin).Decode(&first))
		if _, err := os.Stat(dbName); !os.IsNotExist(err) {
			t.Fatal("expected fresh fixture")
		}
		db := open(t, dbName)
		check(t, db.RegisterStrategy(t.Context(), store.Strategy{ID: first.Bar.Symbol, Symbol: first.Bar.Symbol, RuleDigest: "fixture", SchemaName: "stress", Stage: "shadow", ConfigJSON: "{}", CreatedUTC: first.Bar.Timestamp}))
		check(t, db.ApplyBarStep(t.Context(), first))
		os.Exit(23) // Deliberately skip cleanup with the committed buy in the WAL.
	}
	rows := tape(t, "spread", "BTC/USD")
	before, event := rows[179], rows[180]
	if before.Spread != 5 || event.Spread != 10*before.Spread || event.Phase != "event" {
		t.Fatal(before, event)
	}
	buy := spreadStep(t, before, "buy", store.VirtualBook{})
	raw, err := json.Marshal(buy)
	check(t, err)
	exe, err := os.Executable()
	check(t, err)
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestSpreadRestart$") // #nosec G204 -- current test binary
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"GELT_CHAOS_CHILD=1", "GOMAXPROCS=2"}
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("child: %v %s", err, out)
	}
	db := open(t, filepath.Join(cmd.Dir, dbName))
	read := func(step store.BarStep) store.VirtualBook {
		got, err := db.Book(t.Context(), step.Bar.Symbol)
		check(t, err)
		if got != step.Book || got.Cash.Add(got.Basis) != step.Initial.Add(got.RealizedPnL) {
			t.Fatal(got)
		}
		return got
	}
	prior := counted(t, db, 1, 1)
	retry := buy
	for _, want := range []error{store.ErrDuplicate, store.ErrConflict} {
		if err := db.ApplyBarStep(t.Context(), retry); !errors.Is(err, want) || !bytes.Equal(prior, counted(t, db, 1, 1)) {
			t.Fatal(err, want)
		}
		retry.Bar.High = retry.Bar.High.Add(money.Int(1))
	}
	sell := spreadStep(t, event, "sell", read(buy))
	check(t, db.ApplyBarStep(t.Context(), sell))
	read(sell)
	counted(t, db, 2, 2)
}
