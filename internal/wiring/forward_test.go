//go:build linux

package wiring

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
	"gelt/pkg/rules"
	"gelt/pkg/store"
)

const forwardHour = `{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"ETH/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}`
const forwardDay = `{"schema":"crypto-rules/v4","venue":"alpaca","symbol":"ETH/USD","timeframe":"1Day","position":"LONG","cash":"zero","stop_bp":0,"signals":[{"kind":"momentum","n":1,"m":0}]}`
const forwardRotate = `{"schema":"crypto-rules/v5.1","venue":"alpaca","symbols":["BTC/USD","ETH/USD","SOL/USD","AVAX/USD","LTC/USD","LINK/USD"],"timeframe":"1h","position":"LONG","cash":"zero","feature":"momentum_rotation","window":5,"band_mult_bps":0,"top_k":2,"sizing":"rv20","target_vol_bps":25,"stop":"atr_trail","atr_period":4,"atr_mult_bps":15000}`

func forwardFixture(t *testing.T) shadowfleet.Options {
	t.Helper()
	return shadowfleet.Options{Mode: "live-forward", Manifests: t.TempDir(), Tape: filepath.Join(t.TempDir(), "frames.json"), Dir: t.TempDir()}
}

func addBook(t *testing.T, o shadowfleet.Options, id, packet string) string {
	t.Helper()
	raw := fmt.Appendf(nil, `{"version":1,"strategy_id":"%s","fee_bps":0,"slippage_bps":0,"starting_cash":"10000","rules":[%s]}`, id, packet)
	if err := os.WriteFile(filepath.Join(o.Manifests, id+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return digest(raw)
}

func frames633(t *testing.T, n int, interval time.Duration, symbols ...string) []observation {
	t.Helper()
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	var out []observation
	for i := range n {
		open := start.Add(time.Duration(i) * interval)
		var bars []row
		for j, s := range symbols {
			price := 99 + 2*(i%2)
			if len(symbols) > 1 {
				price = 100 + (i+j)%7
			}
			bars = append(bars, row{"Symbol": s, "T": open, "O": "100", "H": fmt.Sprint(max(price, 100)), "L": fmt.Sprint(min(price, 100)), "C": fmt.Sprint(price), "V": "100",
				"Timeframe": map[bool]string{true: "1h", false: "1d"}[interval == time.Hour], "Closed": true})
		}
		raw, err := json.Marshal(bars)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, observation{At: open.Add(interval), Bars: raw})
	}
	return out
}

func play633(t *testing.T, o shadowfleet.Options, frames []observation) (Result, error) {
	t.Helper()
	raw, err := json.Marshal(frames)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(o.Tape, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return Forward(t.Context(), o)
}

func journal633(t *testing.T, o shadowfleet.Options) string {
	t.Helper()
	s, err := store.OpenFleetStore((&url.URL{Scheme: "file", Path: filepath.Join(o.Dir, "forward", "fleet.db"), RawQuery: "mode=ro"}).String())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = errors.Join(s.ExportJSONL(t.Context(), &buf), s.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestForwardLifecycleAndRouter(t *testing.T) {
	o := forwardFixture(t)
	key := addBook(t, o, "alpha", forwardDay)
	day := 24 * time.Hour
	frames := frames633(t, 19, day, "ETH/USD")
	for i := range frames {
		slip := 5
		if i == 18 {
			slip = 16
		}
		raw := fmt.Appendf(nil, `[{"strategy_id":"alpha","bar_ts":"%s","rule_digest":"%s","oos_days":90,"closed_trades":12,"net_expectancy_bps_2x":"101","max_pairwise_corr":"0.1","realized_slippage_bps":%d,"modeled_slippage_bps":5}]`, frames[i].At.Add(-day).Format(time.RFC3339), key, slip)
		if err := json.Unmarshal(raw, &frames[i].Evidence); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := play633(t, o, frames[:18]); err != nil {
		t.Fatal(err)
	}
	read := func() (router.Sleeve, lifecycle.Snapshot) {
		var plan router.Plan
		var snap lifecycle.Snapshot
		for file, dst := range map[string]any{"routes.json": &plan, "snapshot.json": &snap} {
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(o.Dir, "forward", "current", file)))
			if err != nil || json.Unmarshal(raw, dst) != nil {
				t.Fatal(err)
			}
		}
		if !plan.Locked || !snap.Locked || plan.Inventory["BTC"] != ownerFloor {
			t.Fatal(plan)
		}
		return plan.Sleeves["alpha"], snap
	}
	route, snap := read()
	if route.Action != "PROMOTE" || route.Route != router.Paper || route.Halt || route.Weight.Sign() <= 0 || snap.Stages["alpha"] != "paper_allocated" ||
		snap.Recent[16].To != "shadow_active" || snap.Recent[17].Metrics["shadow_trades"] != "15" {
		t.Fatal(route, snap.Recent[17])
	}
	if _, err := play633(t, o, frames[17:]); err != nil {
		t.Fatal(err)
	}
	route, snap = read()
	if route.Action != "DEMOTE" || route.Route != router.ShadowOnly || !route.Halt || snap.Stages["alpha"] != "demoted" || route.Reason != "SLIPPAGE_DRIFT" {
		t.Fatal(route)
	}
	log := journal633(t, o)
	if strings.Count(log, `"table":"lifecycle_receipts"`) != 19 || !strings.Contains(log, `"to_stage":"paper_allocated"`) || !strings.Contains(log, `"to_stage":"demoted"`) {
		t.Fatal("missing durable decisions")
	}
}

func TestForwardHotEnrollmentAndRotation(t *testing.T) {
	o := forwardFixture(t)
	addBook(t, o, "alpha", forwardHour)
	frames := frames633(t, 28, time.Hour, "AVAX/USD", "BTC/USD", "ETH/USD", "LINK/USD", "LTC/USD", "SOL/USD")
	if _, err := play633(t, o, frames[:3]); err != nil {
		t.Fatal(err)
	}
	addBook(t, o, "rotate", forwardRotate)
	result, err := play633(t, o, frames[3:])
	if err != nil {
		t.Fatal(err)
	}
	if len(result.States) != 2 || result.States[0].Bars != 28 || result.States[1].Bars != 25 || len(result.States[1].Legs) != 6 {
		t.Fatal(result.States)
	}
	before := journal633(t, o)
	rotationFills := 0
	for line := range strings.Lines(before) {
		if strings.Contains(line, `"strategy_id":"rotate"`) && strings.Contains(line, `"table":"fills"`) {
			rotationFills++
		}
	}
	if rotationFills == 0 {
		t.Fatal("rotation did not simulate fills")
	}
	if err = os.Remove(filepath.Join(o.Manifests, "rotate.json")); err != nil {
		t.Fatal(err)
	}
	if _, err = play633(t, o, frames); err != nil {
		t.Fatal(err)
	}
	if before != journal633(t, o) {
		t.Fatal("recovery rewrote journal")
	}
}

func TestForwardRejectWithoutAdvance(t *testing.T) {
	o := forwardFixture(t)
	addBook(t, o, "alpha", forwardHour)
	frames := frames633(t, 5, time.Hour, "ETH/USD")
	if _, err := play633(t, o, frames[:3]); err != nil {
		t.Fatal(err)
	}
	before := journal633(t, o)
	bad := func(obs observation, old, next string) observation {
		obs.Bars = bytes.Replace(obs.Bars, []byte(old), []byte(next), 1)
		return obs
	}
	for _, obs := range []observation{frames[0], frames[4], bad(frames[2], `"100"`, `"99"`), bad(frames[3], `"Closed":true`, `"Closed":false`),
		bad(frames[3], `"Closed":true`, `"Stale":true,"Closed":true`), bad(frames[3], "ETH/USD", "BTC/USD"), bad(frames[3], "1h", "1d"),
		bad(frames[3], `"V":"100"`, `"V":"-1"`)} {
		if _, err := play633(t, o, []observation{obs}); err == nil {
			t.Fatalf("accepted %s", obs.Bars)
		}
		if journal633(t, o) != before {
			t.Fatal("invalid tick moved checkpoint")
		}
	}
	addBook(t, o, "invalid", `{}`)
	if _, err := play633(t, o, frames[3:]); err == nil || journal633(t, o) != before {
		t.Fatal("invalid enrollment advanced checkpoint")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Forward(ctx, o); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestForwardSimulatedHotScanAndRiskIsolation(t *testing.T) {
	o := forwardFixture(t)
	addBook(t, o, "alpha", forwardHour)
	frames := frames633(t, 5, time.Hour, "ETH/USD", "BTC/USD")
	f := forward{work: t.TempDir(), books: map[string]*forwardBook{}}
	// Both see a breakout. The ETH position then loses 10% at its
	// opening bar's close. BTC earns nothing that can cushion that loss.
	for i := range frames {
		if i == 1 {
			addBook(t, o, "peer", strings.Replace(forwardHour, "ETH/USD", "BTC/USD", 1))
		}
		if i == 2 {
			var bars []map[string]json.RawMessage
			if err := json.Unmarshal(frames[i].Bars, &bars); err != nil {
				t.Fatal(err)
			}
			bars[0]["L"], bars[0]["C"] = json.RawMessage(`"90"`), json.RawMessage(`"90"`)
			var err error
			frames[i].Bars, err = json.Marshal(bars)
			if err != nil {
				t.Fatal(err)
			}
		}
		added, err := f.scan(t.Context(), o.Manifests)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.step(checkpoint{Input: frames[i], Added: added}); err != nil {
			t.Fatal(err)
		}
		if i == 2 && (!f.books["alpha"].halted || f.books["peer"].halted || f.books["peer"].state.Bars != 2) {
			t.Fatal("peer masked a loss or inherited another book's halt")
		}
	}
	if f.books["alpha"].state.Bars != 5 || !f.books["alpha"].halted || f.books["alpha"].trades != 2 || f.books["alpha"].state.Legs[0].Qty.Sign() != 0 || f.books["peer"].state.Bars != 4 || f.books["peer"].trades == 0 || f.plan.Inventory["BTC"] != ownerFloor {
		t.Fatal("unexpected halt, warmup, fill or owner inventory")
	}
}

func TestForwardRecoverInterruptedPublish(t *testing.T) {
	o := forwardFixture(t)
	addBook(t, o, "one", forwardHour)
	frames := frames633(t, 4, time.Hour, "ETH/USD")
	if _, err := play633(t, o, frames[:2]); err != nil {
		t.Fatal(err)
	}
	// Fail projection after the transaction containing the first fill.
	block := filepath.Join(o.Dir, "forward", snapshotName(frames[2].At))
	if err := os.WriteFile(block, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := play633(t, o, frames[2:]); err == nil {
		t.Fatal("ignored projection failure")
	}
	before := journal633(t, o)
	if strings.Count(before, `"table":"fills"`) != 1 || strings.Count(before, `"table":"lifecycle_receipts"`) != 3 {
		t.Fatal("committed tick lost or next frame advanced")
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if _, err := play633(t, o, frames[2:3]); err != nil {
		t.Fatal(err)
	}
	if before != journal633(t, o) {
		t.Fatal("repeated transaction during repair")
	}
	if _, err := play633(t, o, frames[3:]); err != nil {
		t.Fatal(err)
	}
	// An unaccounted journal row must stop fresh recovery.
	db, err := store.OpenFleetStore(filepath.Join(o.Dir, "forward", "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	err = db.AppendAlert(t.Context(), store.FleetAlert{ID: "unexpected", Timestamp: frames[0].At, EventType: "gap", Severity: "warning", Message: "fixture", Decision: "stop"})
	if err = errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := play633(t, o, frames[3:]); err == nil {
		t.Fatal("accepted unrelated SQLite content")
	}
}

func TestForwardReservedBTCDoesNotMaskPreTradeLoss(t *testing.T) {
	o := forwardFixture(t)
	addBook(t, o, "rotate", forwardRotate)
	f := forward{}
	if _, err := f.scan(t.Context(), o.Manifests); err != nil {
		t.Fatal(err)
	}
	h := f.registry.Snapshot()[0]
	at := time.Date(2025, 1, 2, 1, 0, 0, 0, time.UTC)
	// The strategy owns $5,000 in BTC at this open. The independent
	// protected lot marks at $10,362.35 and cannot absorb any loss.
	for _, tc := range []struct {
		name          string
		cash, dayOpen int64
		halt          bool
	}{
		{"daily at 5 percent", 4500, 10000, false},
		{"daily 6 percent", 4400, 10000, true},
		{"rolling at 15 percent", 3500, 8500, false},
		{"rolling 16 percent", 3400, 8400, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := newForwardBook(h, at.Add(-time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			b.dayOpen, b.barIndex = money.Int(tc.dayOpen), 2
			var bars []shadowfleet.Bar
			for i, symbol := range h.Symbols() {
				p := &b.state.Legs[i]
				p.Cash = rat(money.Int(tc.cash).Quo(money.Int(6)))
				price, weight := "100", 0
				switch symbol {
				case "BTC/USD":
					p.Qty = rat(money.MustParse("0.0001"))
					p.Basis = rat(money.Int(10000 - tc.cash))
					price, weight = "50000000", 5000
				case "ETH/USD":
					weight = 5000
				}
				bars = append(bars, shadowfleet.Bar{Symbol: symbol, T: at, O: price, H: price, L: price, C: price, V: "1"})
				b.targets = append(b.targets, rules.AllocationV51{Symbol: symbol, Weight: weight})
			}
			var rows batch
			if err = b.rebalance(bars, &rows); err != nil {
				t.Fatal(err)
			}
			sold := strings.Count(rows.String(), `"side":"sell"`)
			bought := strings.Count(rows.String(), `"side":"buy"`)
			wantBuys := 1
			if tc.halt {
				wantBuys = 0
			}
			if sold != 1 || bought != wantBuys || b.halted != tc.halt {
				t.Fatalf("sold=%d bought=%d halted=%t, want halt=%t", sold, bought, b.halted, tc.halt)
			}
		})
	}
}

func TestForwardHaltObservesAndFlattens(t *testing.T) {
	o := forwardFixture(t)
	addBook(t, o, "rotate", forwardRotate)
	f := forward{}
	if _, err := f.scan(t.Context(), o.Manifests); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	b, err := newForwardBook(f.registry.Snapshot()[0], start)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 25 {
		open, closePrice := 100+i, 100+i
		if i == 21 {
			closePrice = 100
		}
		if i == 22 {
			open = 100
		}
		at := start.Add(time.Duration(i) * time.Hour)
		frame := map[string]shadowfleet.Bar{}
		for _, symbol := range b.handle.Symbols() {
			frame[symbol] = shadowfleet.Bar{Symbol: symbol, T: at, O: fmt.Sprint(open), H: fmt.Sprint(max(open, closePrice)), L: fmt.Sprint(min(open, closePrice)), C: fmt.Sprint(closePrice), V: "1"}
		}
		var rows batch
		if err := b.advance(frame, at.Add(time.Hour), &rows); err != nil {
			t.Fatal(err)
		}
		if i < 21 {
			continue
		}
		if !b.halted || b.state.Freshness != "halted" {
			t.Fatal("lost drawdown halt", i)
		}
		weight := 0
		for _, target := range b.targets {
			weight += target.Weight
		}
		if i == 21 {
			if strings.Count(rows.String(), `"side":"buy"`) != 2 || weight != 0 {
				t.Fatal("expected invested drawdown and zero next target")
			}
			continue
		}
		if i == 22 && (strings.Count(rows.String(), `"side":"sell"`) != 2 || weight == 0) {
			t.Fatal("expected liquidation and a fresh positive signal")
		}
		if strings.Contains(rows.String(), `"side":"buy"`) {
			t.Fatal("reentered after halt")
		}
		for _, leg := range b.state.Legs {
			if leg.Qty.Sign() != 0 {
				t.Fatal("retained exposure")
			}
		}
	}
}
