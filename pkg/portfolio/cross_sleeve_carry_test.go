package portfolio

import (
	"encoding/json"
	"strings"
	"testing"

	"gelt/internal/money"
)

type carryFixture map[string]any

func carrySample() carryFixture {
	return carryFixture{
		"schema": "gelt.synthetic.cross_sleeve_carry.v1", "tier3_locked": true,
		"owner_btc_floor_segregated": true, "mode": sweepMode, "crypto_active": false,
		"uncorrelated_defensive_sector": true, "max_diversion_ratio": "0.50",
		"tbill_etf": "BIL", "tbill_bps_per_side": 10, "min_hold_sessions": 2,
		"held_sessions": 0, "sweep_apy_pct": "4.25", "total_equity_usd": "500",
		"reserve_usd": "50", "core_usd": "225", "options_usd": "0", "free_cash_usd": "225",
		"diverted_usd": "0", "tbill_parked_usd": "0", "unsettled_usd": "0",
	}
}

func (f carryFixture) raw(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f carryFixture) route(t *testing.T) CarryReceipt {
	t.Helper()
	r, err := RouteCrossSleeveCarry(f.raw(t))
	if err != nil || !r.Tier3Locked || !r.Segregated || r.OwnerBTCFloor != "0.000207247" ||
		!r.Conserved || len(r.Comparison) != 3 || r.Selected.Mode != f["mode"] {
		t.Fatal(err, r)
	}
	for i, row := range r.Comparison {
		if row.Mode != []string{sweepMode, billMode, sectorMode}[i] || row.Mode == r.Selected.Mode && row != r.Selected {
			t.Fatal(row)
		}
		var sum money.Decimal
		for _, s := range []string{row.Allocated, row.Diverted, row.Parked, r.Reserve, row.Free} {
			v, err := money.Parse(s)
			if err != nil || v.Sign() < 0 {
				t.Fatal(s, err)
			}
			sum = sum.Add(v)
		}
		if sum != money.MustParse(f["total_equity_usd"].(string)) {
			t.Fatal("receipt lost capital", row)
		}
	}
	return r
}

func TestCrossSleeveSweep(t *testing.T) {
	for apy, want := range map[string]string{"0.00": "0.00", "3.50": "63/2920", "4.25": "153/5840"} {
		f := carrySample()
		f["sweep_apy_pct"] = apy
		r := f.route(t)
		if r.APY != apy || r.Selected.Daily != want || r.Selected.Sweep != "225.00" ||
			r.Selected.SwitchCost != "0.00" || r.Selected.PerSide != 0 || r.Selected.Action != "SWEEP" {
			t.Fatal(r)
		}
	}
	f := carrySample()
	f["unsettled_usd"] = "125.000001"
	r := f.route(t)
	if r.Selected.Sweep != "99.999999" || r.Comparison[1].Parked != "0.00" || r.Comparison[2].Diverted != "0.00" {
		t.Fatal(r)
	}
	f["unsettled_usd"] = "125"
	if r := f.route(t); r.Comparison[1].Parked != "100.00" || r.Comparison[1].Pending != "125.00" {
		t.Fatal(r)
	}
}

func TestCrossSleeveBillSwitch(t *testing.T) {
	f := carrySample()
	f["mode"] = billMode
	for _, symbol := range []string{"BIL", "SGOV"} {
		for bps, drag := range map[int]string{5: "0.225", 10: "0.45", 15: "0.675"} {
			f["tbill_etf"], f["tbill_bps_per_side"] = symbol, bps
			r := f.route(t)
			got := r.Selected
			cost := money.MustParse(drag)
			if got.Bill != symbol || got.RoundTrip != drag || got.Parked != "225.00" || got.Daily != "0.00" ||
				money.MustParse(got.SwitchCost).Mul(money.Int(2)) != cost ||
				cost.Mul(money.Int(5840)).Cmp(money.Int(153)) <= 0 {
				t.Fatal(r)
			}
		}
	}
	f["mode"], f["tbill_parked_usd"], f["free_cash_usd"] = sectorMode, "225", "0"
	f["held_sessions"], f["tbill_bps_per_side"] = 1, 10
	if got := f.route(t).Selected; got.Action != "HOLD_TBILL" || got.SwitchCost != "0.00" {
		t.Fatal(got)
	}
	f["held_sessions"] = 2
	if got := f.route(t).Selected; got.Action != "EXIT_TO_PENDING" || got.Pending != "225.00" ||
		got.SwitchCost != "0.225" || got.Diverted != "0.00" || got.Sweep != "0.00" {
		t.Fatal(got)
	}
	f["held_sessions"], f["crypto_active"] = 0, true
	if r := f.route(t); r.Latency != 1 || r.Selected.Action != "DEFER_CRYPTO" || r.Selected.Parked != "0.00" {
		t.Fatal(r)
	}
}

func TestCrossSleeveDiversion(t *testing.T) {
	f := carrySample()
	f["mode"] = sectorMode
	r := f.route(t)
	if r.Selected.Diverted != "112.50" || r.Selected.Sweep != "112.50" || r.Selected.Daily != "153/11680" {
		t.Fatal(r)
	}
	f["uncorrelated_defensive_sector"] = false
	if got := f.route(t).Selected; got.Action != "SWEEP" {
		t.Fatal(got)
	}
	f["uncorrelated_defensive_sector"], f["unsettled_usd"] = true, "25.000001"
	if got := f.route(t).Selected; got.Diverted != "0.00" {
		t.Fatal(got)
	}
	f["unsettled_usd"] = "25"
	if got := f.route(t).Selected; got.Diverted != "100.00" || got.Sweep != "100.00" {
		t.Fatal(got)
	}
	f["total_equity_usd"], f["free_cash_usd"], f["max_diversion_ratio"] = "2500", "2200", "0.333333"
	f["core_usd"] = "250"
	if got := f.route(t).Selected; got.Diverted != "399.9996" || got.Sweep != "1775.0004" {
		t.Fatal(got)
	}
}

func TestCrossSleeveReclaimNeedsSettlement(t *testing.T) {
	f := carrySample()
	f["mode"] = sectorMode
	prior := f.route(t).Selected
	f["crypto_active"], f["free_cash_usd"], f["diverted_usd"] = true, prior.Free, prior.Diverted
	// Even a tightened cap must allow the existing diversion to exit.
	f["max_diversion_ratio"] = "0"
	// Synthetic July 3 sale. Only the original liquid half can fund entry.
	r := f.route(t)
	if r.Latency != 1 || r.Reclaim != "112.50" || r.Available != "112.50" || r.Required != "150.75" ||
		r.Selected.Free != "225.00" || r.Selected.Pending != "112.50" {
		t.Fatal(r)
	}
	for _, row := range r.Comparison {
		if row.Action != "DEFER_CRYPTO" || row.Crypto != "0.00" || row.Diverted != "0.00" ||
			row.Parked != "0.00" || row.Sweep != "112.50" {
			t.Fatal(row)
		}
	}
	f["diverted_usd"], f["free_cash_usd"], f["unsettled_usd"] = r.Selected.Diverted, r.Selected.Free, r.Selected.Pending
	for _, day := range []string{"holiday", "Saturday", "Sunday"} {
		if got := f.route(t); got.Latency != 0 || got.Available != "112.50" || got.Selected.Action != "DEFER_CRYPTO" {
			t.Fatal(day, got)
		}
	}
	f["unsettled_usd"] = "74.250001"
	if got := f.route(t).Selected; got.Action != "DEFER_CRYPTO" {
		t.Fatal(got)
	}
	f["unsettled_usd"] = "74.25"
	if got := f.route(t).Selected; got.Crypto != "150.75" || got.Free != "74.25" || got.Sweep != "0.00" {
		t.Fatal(got)
	}
	f["unsettled_usd"] = "0"
	if got := f.route(t).Selected; got.Action != "BUDGET_CRYPTO" || got.Crypto != "225.00" {
		t.Fatal(got)
	}
}

func TestCrossSleeveBreakerAndOptions(t *testing.T) {
	f := carrySample()
	f["crypto_active"], f["total_equity_usd"], f["core_usd"] = true, "425", "75"
	f["free_cash_usd"], f["diverted_usd"], f["tbill_parked_usd"] = "100", "100", "100"
	r := f.route(t)
	if !r.Halted || r.Latency != 0 || r.Reserve != "50.00" || r.Options != "0.00" {
		t.Fatal(r)
	}
	for _, row := range r.Comparison {
		if row.Action != "FLATTEN_TO_ZERO" || row.Allocated != "0.00" || row.Diverted != "0.00" ||
			row.Parked != "0.00" || row.Free != "375.00" || row.Sweep != "0.00" || row.Pending != "275.00" {
			t.Fatal(row)
		}
	}
	f["total_equity_usd"], f["core_usd"] = "425.000001", "75.000001"
	if got := f.route(t); got.Halted || got.Reclaim != "200.00" {
		t.Fatal(got)
	}
	f = carrySample()
	f["total_equity_usd"], f["core_usd"], f["options_usd"] = "2500", "2200", "25"
	if got := f.route(t); got.Options != "25.00" || got.Selected.Allocated != "2225.00" {
		t.Fatal(got)
	}
	f["total_equity_usd"], f["core_usd"] = "2499.999999", "2199.999999"
	if _, err := RouteCrossSleeveCarry(f.raw(t)); err == nil {
		t.Fatal("options below unlock")
	}
	f["total_equity_usd"], f["core_usd"], f["options_usd"], f["reserve_usd"], f["free_cash_usd"] = "0", "0", "0", "0", "0"
	if got := f.route(t); !got.Halted || got.Reserve != "0.00" {
		t.Fatal(got)
	}
}

func TestCrossSleeveRefuse(t *testing.T) {
	for key, value := range map[string]any{
		"total_equity_usd": "-1", "sweep_apy_pct": "-0.01", "max_diversion_ratio": "0.50000000001",
		"tier3_locked": false, "owner_btc_floor_segregated": false, "crypto_active": nil,
		"core_usd": "224.9999999999999999", "tbill_etf": "SPY", "tbill_bps_per_side": 0,
		"mode": "live", "min_hold_sessions": 0, "held_sessions": -1, "unsettled_usd": "226",
		"diverted_usd": 0, "free_cash_usd": "225e0", "options_usd": "1/3", "reserve_usd": "-50",
	} {
		f := carrySample()
		f[key] = value
		if _, err := RouteCrossSleeveCarry(f.raw(t)); err == nil {
			t.Fatal(key)
		}
	}
	for _, fields := range []carryFixture{
		{"free_cash_usd": "226", "reserve_usd": "49"},
		{"free_cash_usd": "110", "diverted_usd": "100", "tbill_parked_usd": "15"},
		{"free_cash_usd": "112.49", "diverted_usd": "112.51"},
		{"tbill_parked_usd": "9.99", "free_cash_usd": "215.01", "crypto_active": true},
	} {
		f := carrySample()
		for k, v := range fields {
			f[k] = v
		}
		if _, err := RouteCrossSleeveCarry(f.raw(t)); err == nil {
			t.Fatal(fields)
		}
	}
	f := carrySample()
	raw := string(f.raw(t))
	delete(f, "owner_btc_floor_segregated")
	for _, input := range []string{
		string(f.raw(t)), raw + "{}", strings.Replace(raw, "tier3_locked", "Tier3_locked", 1),
		`{"tier3_locked":false,` + raw[1:], strings.Repeat(" ", 256<<10) + raw,
	} {
		if _, err := RouteCrossSleeveCarry([]byte(input)); err == nil {
			t.Fatal("malformed input accepted")
		}
	}
}

func TestCrossSleeveProtectsUnusedCore(t *testing.T) {
	f := carrySample()
	f["mode"], f["core_usd"], f["free_cash_usd"] = sectorMode, "0", "450"
	r := f.route(t)
	if r.Available != "450.00" || r.CryptoAvailable != "225.00" ||
		r.Selected.Diverted != "112.50" || r.Selected.Sweep != "337.50" ||
		r.Comparison[1].Parked != "225.00" || r.Comparison[1].Sweep != "225.00" {
		t.Fatal(r)
	}
	f["crypto_active"] = true
	for _, row := range f.route(t).Comparison {
		if row.Crypto != "225.00" || row.Sweep != "225.00" || row.Free != "225.00" {
			t.Fatal(row)
		}
	}
	f["crypto_active"], f["tbill_parked_usd"], f["free_cash_usd"] = false, "225.01", "224.99"
	if _, err := RouteCrossSleeveCarry(f.raw(t)); err == nil {
		t.Fatal("prior bill holding consumed core cash")
	}
	f["crypto_active"], f["tbill_parked_usd"] = true, "0"
	// A partially funded core still owns its unallocated cash through reclaim.
	f["core_usd"], f["free_cash_usd"], f["diverted_usd"] = "100", "237.50", "112.50"
	r = f.route(t)
	if r.Selected.Action != "DEFER_CRYPTO" || r.CryptoAvailable != "112.50" || r.Selected.Pending != "112.50" {
		t.Fatal(r)
	}
	f["free_cash_usd"], f["diverted_usd"], f["unsettled_usd"] = r.Selected.Free, "0", r.Selected.Pending
	if got := f.route(t); got.CryptoAvailable != "112.50" || got.Selected.Action != "DEFER_CRYPTO" {
		t.Fatal(got)
	}
	f["crypto_active"], f["unsettled_usd"], f["free_cash_usd"], f["diverted_usd"] = false, "0", "237.49", "112.51"
	if _, err := RouteCrossSleeveCarry(f.raw(t)); err == nil {
		t.Fatal("sibling cash masked excess prior diversion")
	}
}
