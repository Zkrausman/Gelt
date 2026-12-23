//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

func TestDonchianCandidates(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	tape := filepath.Join(t.TempDir(), "bars.json")
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	var frames []any
	for i := range 70 {
		at := start.AddDate(0, 0, i)
		// Zero-based days. The high on 0 blocks 55 but rolls off on 56.
		// The low on 39 blocks 59 but rolls off on 60. Both fills lag two bars.
		h, l, c := 100, 100, 100
		switch i {
		case 0:
			h = 104
		case 39:
			l = 96
		case 55:
			h, c = 101, 101
		case 56:
			h, c = 102, 102
		case 59:
			l, c = 99, 99
		case 60:
			l, c = 98, 98
		}
		var bars []any
		for j, symbol := range []string{"BTC/USD", "ETH/USD"} {
			price := func(n int) string { return fmt.Sprint(n * (j + 1)) }
			bars = append(bars, map[string]any{"Symbol": symbol, "T": at, "O": price(100), "H": price(h), "L": price(l), "C": price(c), "V": "1", "Timeframe": "1d", "Closed": true})
		}
		frames = append(frames, map[string]any{"as_of": at.AddDate(0, 0, 1), "bars": bars})
	}
	for _, n := range []int{58, 59, 62, 63, 70} {
		data, err := json.Marshal(frames[:n])
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(tape, data, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestReplayCLI$", "--", "-mode", "live-forward", "-spine", "-state", state, "-manifests", "manifests/candidates", "-tape", tape) // #nosec G204 -- test executable with synthetic data only
		cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0", "GOMAXPROCS=2"}
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("day %d: %v %s", n, err, raw)
		}
		checkCandidates(t, state, n)
	}
}

func checkCandidates(t *testing.T, state string, n int) {
	t.Helper()
	var export struct{ Fleet []shadowfleet.State }
	var plan router.Plan
	for name, dst := range map[string]any{"fleet.export.json": &export, "routes.json": &plan} {
		raw, err := os.ReadFile(filepath.Clean(filepath.Join(state, "forward", "current", name)))
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	if !plan.Locked || plan.MockPaper != nil || plan.Floor.String() != "0.000207247" || plan.Inventory["BTC"].String() != "0.000207247" || len(plan.Sleeves) != 2 || len(export.Fleet) != 2 {
		t.Fatalf("unsafe plan or missing books at %d", n)
	}
	// Exact independent expectations: truncate net entry units to 9 places,
	// then net sale proceeds to 6 places with 25 bp fees and 5 bp slip per side.
	want := map[string]struct{ symbol, qty, fees, cash string }{
		"btc-donchian-55-20": {"BTC/USD", "99.700149925", "49.912574962509375", "9940.117410"},
		"eth-donchian-55-20": {"ETH/USD", "49.850074962", "49.9125749622595", "9940.117409"},
	}
	for _, s := range export.Fleet {
		w, ok := want[s.ID]
		delete(want, s.ID)
		sleeve := plan.Sleeves[s.ID]
		if !ok || s.Bars != n || len(s.Legs) != 1 || s.Legs[0].Symbol != w.symbol || sleeve.Route != "ROUTE_SHADOW_ONLY" || !sleeve.Weight.IsZero() || len(sleeve.Positions) != 0 {
			t.Fatalf("day %d invalid book or route %s", n, s.ID)
		}
		p := s.Legs[0]
		cash, qty, fees := "10000", "0", "0"
		if n >= 63 {
			cash, fees = w.cash, w.fees
		} else if n >= 59 {
			cash, qty, fees = "0", w.qty, "25"
		}
		for field, v := range map[string]struct {
			got  *big.Rat
			want string
		}{"cash": {p.Cash, cash}, "qty": {p.Qty, qty}, "fees": {p.Fees, fees}, "initial": {s.Initial, "10000"}} {
			expected, valid := new(big.Rat).SetString(v.want)
			if !valid || v.got == nil || v.got.Cmp(expected) != 0 {
				t.Fatalf("%s day %d %s got %v want %s", s.ID, n, field, v.got, v.want)
			}
		}
		value := new(big.Rat).Mul(p.Qty, p.Mark)
		pnl := new(big.Rat).Add(p.Realized, p.Unrealized)
		if value.Add(value, p.Cash).Cmp(s.Equity) != 0 || pnl.Add(pnl, s.Initial).Cmp(s.Equity) != 0 || new(big.Rat).Add(p.Cash, p.Basis).Cmp(new(big.Rat).Add(s.Initial, p.Realized)) != 0 {
			t.Fatalf("%s day %d failed conservation", s.ID, n)
		}
	}
}
