package wiring

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/pkg/notify"
	"gelt/pkg/store"
)

func edgeTape(t *testing.T, raw []byte) shadowfleet.Options {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "bars.json")
	if raw != nil {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return shadowfleet.Options{Mode: "replay", Dir: dir, Tape: path, Manifests: "../../test/shadow_e2e/testdata/manifests"}
}

func TestReplayInputEdges(t *testing.T) {
	for _, tc := range []struct {
		name             string
		tape             []byte
		missingManifests bool
	}{
		{"empty", []byte{}, false},
		{"zero bars", []byte("[]"), false},
		{"unpaired", []byte("[{}]"), false},
		{"missing tape", nil, false},
		{"missing manifests", pairedTape(t, 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := edgeTape(t, tc.tape)
			var missing string
			if tc.tape == nil {
				missing = o.Tape
			}
			if tc.missingManifests {
				o.Manifests = filepath.Join(o.Dir, "missing")
				missing = o.Manifests
			}
			result, err := Replay(t.Context(), o)
			if err == nil || result.States != nil || result.Console != nil || result.Summary != nil {
				t.Fatalf("expected rejection without a result, got %+v, %v", result, err)
			}
			if missing == "" {
				if !errors.Is(err, errTape) {
					t.Fatal(err)
				}
			} else {
				var pathErr *os.PathError
				if !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != missing {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(o.Dir, "spine", "reports")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected reports directory: %v", err)
			}
		})
	}
}

func TestLedgerEdges(t *testing.T) {
	steps := make([]store.BarStep, 1)
	for _, dd := range []*big.Rat{nil, big.NewRat(1, 3)} {
		if err := storageDrawdowns([]shadowfleet.State{{Drawdown: dd}}, steps); err == nil {
			t.Fatalf("persisted missing or recurring drawdown %v", dd)
		}
	}
	if err := storageDrawdowns([]shadowfleet.State{{Drawdown: big.NewRat(1, 1_000_000_000_000_000_000)}}, steps); err != nil || steps[0].Book.Drawdown != money.MustParse("0.000000000000000001") {
		t.Fatalf("finite drawdown: %v, %v", steps[0].Book.Drawdown, err)
	}

	manifest := []byte(`{"slippage_bps":5}`)
	bar := store.MarketBar{Symbol: "BTC/USD", Timestamp: time.Unix(1, 0).UTC(), Open: money.Int(100)}
	fill := store.FleetFill{Side: "buy", Qty: money.MustParse("0.01"), Price: money.MustParse("100.05"), FeeUSD: money.MustParse("0.0025"), SlippageUSD: money.MustParse("0.0005")}
	if _, err := simulate("synthetic", manifest, bar, fill); err != nil {
		t.Fatal(err)
	}
	fill.SlippageUSD = fill.SlippageUSD.Add(money.MustParse("0.000000000000000001"))
	if _, err := simulate("synthetic", manifest, bar, fill); err == nil || err.Error() != "quote simulation does not match daily fill" {
		t.Fatalf("expected slippage mismatch, got %v", err)
	}
}

func TestPortfolioEdges(t *testing.T) {
	for _, tc := range []struct{ name, close, sell, want string }{
		{"daily limit", "95", "", ""},
		{"over daily limit", "94.999999999999999999", "", "TRIP_BREAKER DAILY_LOSS"},
		{"sell strategy lot", "100", "1", ""},
		{"touch owner lot", "100", "1.000000001", "BLOCK OWNER_BTC_FLOOR_PROTECTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router, err := notify.NewRouter(notify.RouterConfig{AuditPath: filepath.Join(t.TempDir(), "alerts.jsonl")})
			if err != nil {
				t.Fatal(err)
			}
			defer router.Close()
			r := replay{router: router, reports: json.NewEncoder(io.Discard)}
			if err := r.risk.init(); err != nil {
				t.Fatal(err)
			}
			const symbol = "BTC/USD"
			initial, one := money.Int(100), money.Int(1)
			step := store.BarStep{Initial: &initial,
				Bar:   store.MarketBar{Symbol: symbol, Timestamp: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Open: initial, Close: initial},
				Book:  store.VirtualBook{StrategyID: "synthetic", Qty: one, Basis: initial, Equity: initial, PeakEquity: initial},
				Fills: []store.FleetFill{{Side: "buy", Qty: one, Price: initial}}}
			if err := r.evaluate([]store.BarStep{step}); err != nil {
				t.Fatal(err)
			}
			if r.risk.previous != money.MustParse("100.0207247") || r.risk.books[step.Book.StrategyID].Qty != one {
				t.Fatal("owner lot must be marked exactly once, outside the strategy")
			}
			step.Bar.Timestamp = step.Bar.Timestamp.AddDate(0, 0, 1)
			step.Bar.Close = money.MustParse(tc.close)
			step.Book.Equity = step.Bar.Close
			step.Fills = nil
			if tc.sell != "" {
				step.Fills = []store.FleetFill{{Side: "sell", Qty: money.MustParse(tc.sell), Price: initial}}
				step.Book.Qty, step.Book.Basis, step.Book.Cash = money.Decimal{}, money.Decimal{}, initial
			}
			err = r.evaluate([]store.BarStep{step})
			if tc.want != "" {
				if err == nil || err.Error() != tc.want {
					t.Fatalf("got %v, want %s", err, tc.want)
				}
				if tc.sell != "" && r.risk.books[step.Book.StrategyID].Qty != one {
					t.Fatal("rejected sale replaced strategy book")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := step.Book.Equity.Add(money.MustParse("0.000207247").Mul(step.Bar.Close))
			if r.risk.previous != want || r.risk.books[step.Book.StrategyID] != step.Book {
				t.Fatalf("close %v, want %v", r.risk.previous, want)
			}
		})
	}
}

func pairedTape(t *testing.T, days int) []byte {
	t.Helper()
	var bars []shadowfleet.Bar
	for day := 0; day < days; day++ {
		for _, asset := range []struct {
			symbol string
			scale  int
		}{{"BTC/USD", 100}, {"ETH/USD", 1}} {
			price := strconv.Itoa((100 + day) * asset.scale)
			bars = append(bars, shadowfleet.Bar{Symbol: asset.symbol, T: time.Date(2025, 1, 1+day, 0, 0, 0, 0, time.UTC), O: price, H: price, L: price, C: price, V: "500"})
		}
	}
	tape, err := json.Marshal(bars)
	if err != nil {
		t.Fatal(err)
	}
	return tape
}

func TestReplaySummaryEdges(t *testing.T) {
	// The fifth paired day executes both breakouts. The ETH purchase
	// leaves less than a millionth of a dollar in rounding dust.
	tape := pairedTape(t, 5)
	var first []byte
	for range 2 {
		o := edgeTape(t, tape)
		got, err := Replay(t.Context(), o)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.States) != 2 {
			t.Fatalf("got %d strategies", len(got.States))
		}
		for _, state := range got.States {
			if len(state.Legs) != 1 || state.Bars != 5 {
				t.Fatalf("incomplete replay for %s", state.ID)
			}
			leg := state.Legs[0]
			funded := new(big.Rat).Add(leg.Cash, leg.Basis)
			valued := new(big.Rat).Add(leg.Cash, new(big.Rat).Mul(leg.Qty, leg.Mark))
			if funded.Cmp(new(big.Rat).Add(state.Initial, leg.Realized)) != 0 || valued.Cmp(state.Equity) != 0 {
				t.Fatalf("unbalanced %s before display", state.ID)
			}
		}
		saved, err := os.ReadFile(filepath.Join(o.Dir, "spine", "reports", "shadow-status.json")) // #nosec G304 -- temporary replay output
		if err != nil || !bytes.Equal(got.Summary, saved) || first != nil && !bytes.Equal(first, saved) {
			t.Fatalf("repeated or published summary differs: %v", err)
		}
		first = saved
	}
	var view struct {
		Books []struct {
			ID     string `json:"strategy_id"`
			Mark   string `json:"close_usd"`
			Dust   string `json:"dust_usd"`
			Net    string `json:"net_pnl_usd"`
			Ledger struct {
				Position, Fees string
				PnL            string `json:"total_pnl"`
			} `json:"accounting_before_dust"`
		}
		Plan struct{ Equity string } `json:"hypothetical_drift"`
	}
	if err := json.Unmarshal(first, &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Books) != 2 || view.Plan.Equity != "19940.029977296000000000" {
		t.Fatalf("unexpected synthetic holdings: %+v", view)
	}
	for i, want := range []struct{ id, mark, qty, dust, net string }{
		{"btc-short-window", "10400.000000000000000000", "0.958655287000000000", "0.000007707600000000", "-29.985015200000000000"},
		{"eth-short-window", "104.000000000000000000", "95.865528774000000000", "0.000000007752000000", "-29.985007504000000000"},
	} {
		b := view.Books[i]
		if b.ID != want.id || b.Mark != want.mark || b.Ledger.Position != want.qty || b.Ledger.Fees != "25.000000000000000000" || b.Dust != want.dust || b.Net != want.net {
			t.Fatalf("book %d: %+v", i, b)
		}
		if money.MustParse(b.Ledger.PnL).Sub(money.MustParse(b.Dust)) != money.MustParse(b.Net) {
			t.Fatalf("dust reconciliation: %+v", b)
		}
	}
	if token := regexp.MustCompile(`[:,\["\s]-?[0-9]+(?:\.[0-9]+)?[eE][+-]?[0-9]+\b`).Find(first); token != nil {
		t.Fatalf("scientific notation: %s", token)
	}
}

func TestSharedSymbolRiskAndHourlyDayOpen(t *testing.T) {
	router, err := notify.NewRouter(notify.RouterConfig{AuditPath: filepath.Join(t.TempDir(), "alerts.jsonl")})
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()
	r := replay{router: router, reports: json.NewEncoder(io.Discard), interval: time.Hour}
	if err = r.risk.init("BTC/USD"); err != nil {
		t.Fatal(err)
	}
	initial := money.Int(100)
	at := time.Date(2025, 1, 1, 11, 0, 0, 0, time.UTC)
	var steps []store.BarStep
	for _, id := range []string{"left", "right"} {
		steps = append(steps, store.BarStep{Initial: &initial, Bar: store.MarketBar{Symbol: "BTC/USD", Timestamp: at, Open: initial, Close: initial},
			Book:  store.VirtualBook{StrategyID: id, Qty: money.Int(1), Basis: initial, Equity: initial, PeakEquity: initial},
			Fills: []store.FleetFill{{Side: "buy", Qty: money.Int(1), Price: initial}}})
	}
	if err = r.evaluate(steps); err != nil {
		t.Fatal(err)
	}
	if r.risk.previous != money.MustParse("200.0207247") {
		t.Fatal("owner lot duplicated or peer lost")
	}
	for i := range steps {
		steps[i].Bar.Timestamp = at.Add(time.Hour)
		steps[i].Bar.Close = money.Int(97)
		steps[i].Book.Equity = money.Int(97)
		steps[i].Fills = nil
	}
	if err = r.evaluate(steps); err != nil {
		t.Fatal(err)
	}
	for i := range steps {
		steps[i].Bar.Timestamp = at.Add(2 * time.Hour)
		steps[i].Bar.Open = money.Int(97)
		steps[i].Bar.Close = money.Int(94)
		steps[i].Book.Equity = money.Int(94)
	}
	if err = r.evaluate(steps); err == nil || err.Error() != "TRIP_BREAKER DAILY_LOSS" {
		t.Fatal("hourly loss reset", err)
	}
}

func TestOffsettingPeerCannotHideShadowLoss(t *testing.T) {
	router, err := notify.NewRouter(notify.RouterConfig{AuditPath: filepath.Join(t.TempDir(), "alerts.jsonl")})
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()
	r := replay{router: router, reports: json.NewEncoder(io.Discard), interval: time.Hour}
	if err = r.risk.init("LINK/USD", "SOL/USD"); err != nil {
		t.Fatal(err)
	}
	initial := money.Int(1000)
	at := time.Date(2025, 1, 1, 2, 0, 0, 0, time.UTC)
	var steps []store.BarStep
	for i, symbol := range []string{"LINK/USD", "SOL/USD"} {
		closePrice := money.Int(int64(110 - 20*i))
		steps = append(steps, store.BarStep{Initial: &initial, Bar: store.MarketBar{Symbol: symbol, Timestamp: at, Open: money.Int(100), Close: closePrice},
			Book:  store.VirtualBook{StrategyID: []string{"gain", "loss"}[i], Qty: money.Int(10), Basis: initial, Equity: closePrice.Mul(money.Int(10))},
			Fills: []store.FleetFill{{Side: "buy", Qty: money.Int(10), Price: money.Int(100)}}})
	}
	if err = r.evaluate(steps); err == nil || err.Error() != "TRIP_BREAKER DAILY_LOSS" {
		t.Fatal("peer gain masked 10% loss", err)
	}
}
