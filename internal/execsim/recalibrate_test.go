package execsim

import (
	"fmt"
	"strings"
	"testing"

	"gelt/internal/money"
)

func syntheticAudit(symbol string, n int, signed string) DriftFloorInput {
	abs := strings.TrimPrefix(signed, "-")
	r := DriftFloorInput{Matched: n, ThresholdBPS: "10", MedianAbsDriftBPS: abs}
	for i := range n {
		r.Fills = append(r.Fills, DriftFloorFill{
			Key: fmt.Sprintf("decision-%d", i), Symbol: symbol, Side: "buy",
			FillBPS: signed, AbsFillBPS: abs, FeeBPS: "0", AbsFeeBPS: "0",
			SlippageBPS: signed, AbsSlippageBPS: abs,
		})
	}
	if money.MustParse(abs).Cmp(money.Int(10)) > 0 {
		r.Reason, r.RecommendAction = "SLIPPAGE_DRIFT", "DEMOTE_SLIPPAGE_DRIFT"
		adjustment := signed
		if strings.HasPrefix(signed, "-") {
			adjustment = "0"
		}
		r.SpreadFloorAdjustmentBPS = map[string]string{symbol: adjustment}
	}
	return r
}

func TestRecalibrateSpreadFloors(t *testing.T) {
	for _, tc := range []struct {
		n                  int
		drift              string
		current, cap, want int64
		action             string
	}{
		{14, "198", 61, 0, 61, "HOLD_INSUFFICIENT_SAMPLES"},
		{15, "0", 45, 0, 45, "HOLD_WITHIN_THRESHOLD"},
		{15, "-9", 40, 0, 40, "HOLD_WITHIN_THRESHOLD"},
		{15, "10", 20, 0, 20, "HOLD_WITHIN_THRESHOLD"},
		{15, "10.000000000001", 20, 0, 31, "RAISED_FLOOR"},
		{15, "11", 21, 0, 32, "RAISED_FLOOR"},
		{15, "-17.8", 48, 0, 66, "RAISED_FLOOR"},
		{15, "150", 50, 0, 200, "CAPPED_HALT_RECOMMENDED"},
		{15, strings.Repeat("9", 100), 20, 0, 200, "CAPPED_HALT_RECOMMENDED"},
		{15, "35.4", 39, 62, 62, "CAPPED_HALT_RECOMMENDED"},
		{15, "35", 62, 62, 62, "CAPPED_HALT_RECOMMENDED"},
	} {
		t.Run(tc.drift, func(t *testing.T) {
			report := syntheticAudit("BTC/USD", tc.n, tc.drift)
			out, err := RecalibrateSpreadFloors(report, FloorRecalibrateConfig{
				CurrentFloorBPS: map[string]int64{"BTC/USD": tc.current}, MaxFloorBPS: tc.cap,
			})
			if err != nil || len(out.Floors) != 6 {
				t.Fatalf("receipt %+v err %v", out, err)
			}
			d := out.Floors[0]
			if d.Symbol != "BTC/USD" || d.Matched != tc.n || d.NewFloorBPS != money.Int(tc.want) ||
				d.CurrentFloorBPS != money.Int(tc.current) || d.Action != tc.action ||
				d.MedianAbsDriftBPS != money.MustParse(tc.drift).Abs() {
				t.Fatalf("decision %+v want %+v", d, tc)
			}
		})
	}
}

func TestRecalibratePerSymbolCounts(t *testing.T) {
	r := syntheticAudit("BTC/USD", 15, "19")
	r.Fills[3].Symbol = "ETH/USD"
	r.SpreadFloorAdjustmentBPS["ETH/USD"] = "19"
	r.UnmatchedShadow = 300
	got, err := RecalibrateSpreadFloors(r, FloorRecalibrateConfig{})
	if err != nil || len(got.Floors) != 6 {
		t.Fatalf("receipt %+v err %v", got, err)
	}
	for i, count := range []int{14, 1, 0, 0, 0, 0} {
		d := got.Floors[i]
		if d.Matched != count || d.Action != "HOLD_INSUFFICIENT_SAMPLES" || d.CurrentFloorBPS != d.NewFloorBPS {
			t.Fatalf("unexpected pooling %+v", d)
		}
	}
}

func TestRecalibrateExactMidpoint(t *testing.T) {
	r := syntheticAudit("BTC/USD", 16, "10")
	for i := range 8 {
		r.Fills[i].FeeBPS, r.Fills[i].AbsFeeBPS = "0.000000000001", "0.000000000001"
		r.Fills[i].SlippageBPS, r.Fills[i].AbsSlippageBPS = "10.000000000001", "10.000000000001"
	}
	// The global rounded median is 10. The actual price adjustment is also
	// 10. Neither captures the exact midpoint of the displayed totals.
	r.Reason, r.RecommendAction = "SLIPPAGE_DRIFT", "DEMOTE_SLIPPAGE_DRIFT"
	r.SpreadFloorAdjustmentBPS = map[string]string{"BTC/USD": "10"}
	got, err := RecalibrateSpreadFloors(r, FloorRecalibrateConfig{})
	if err != nil || got.Floors[0].MedianAbsDriftBPS.String() != "10.0000000000005" ||
		got.Floors[0].NewFloorBPS != money.Int(31) {
		t.Fatalf("midpoint %+v err %v", got, err)
	}
}

func TestRecalibrateRejectsInvalidConfiguration(t *testing.T) {
	for _, config := range []FloorRecalibrateConfig{
		{MaxFloorBPS: -1}, {MaxFloorBPS: 34},
		{CurrentFloorBPS: map[string]int64{"SOL/USD": 34}},
		{CurrentFloorBPS: map[string]int64{"BTC/USD": 19}},
		{CurrentFloorBPS: map[string]int64{"DOGE/USD": 50}},
		{CurrentFloorBPS: map[string]int64{"ETH/USD": 201}},
		{CurrentFloorBPS: map[string]int64{"LTC/USD": 60}, MaxFloorBPS: 59},
	} {
		got, err := RecalibrateSpreadFloors(syntheticAudit("BTC/USD", 15, "11"), config)
		if err == nil || len(got.Floors) != 0 {
			t.Fatalf("accepted %+v: %+v", config, got)
		}
	}
}

func TestRecalibrateRejectsUnreconciledEvidence(t *testing.T) {
	for name, corrupt := range map[string]func(*DriftFloorInput){
		"closed":         func(r *DriftFloorInput) { r.FailClosed = true },
		"negative":       func(r *DriftFloorInput) { r.Matched = -1 },
		"short":          func(r *DriftFloorInput) { r.Matched-- },
		"unmatched":      func(r *DriftFloorInput) { r.UnmatchedShadow = -1 },
		"only unmatched": func(r *DriftFloorInput) { r.Fills, r.Matched, r.UnmatchedShadow = nil, 0, 40 },
		"key":            func(r *DriftFloorInput) { r.Fills[1].Key = r.Fills[0].Key },
		"cross symbol key": func(r *DriftFloorInput) {
			r.Fills[1].Symbol, r.Fills[1].Key = "ETH/USD", r.Fills[0].Key
			r.SpreadFloorAdjustmentBPS["ETH/USD"] = "12"
		},
		"bar": func(r *DriftFloorInput) {
			r.Fills[0].Bar, r.Fills[1].Bar = "2024-01-01T00:00:00Z", "2024-01-01T00:00:00.00Z"
		},
		"anonymous":        func(r *DriftFloorInput) { r.Fills[4].Key = "" },
		"strategy":         func(r *DriftFloorInput) { r.Fills[0].Strategy = " x" },
		"bad bar":          func(r *DriftFloorInput) { r.Fills[0].Bar = "tomorrow" },
		"side":             func(r *DriftFloorInput) { r.Fills[0].Side = "SELL" },
		"symbol":           func(r *DriftFloorInput) { r.Fills[0].Symbol = "DOGE/USD" },
		"wrong group":      func(r *DriftFloorInput) { r.Fills[0].Symbol = "SOL/USD" },
		"wrong adjustment": func(r *DriftFloorInput) { r.SpreadFloorAdjustmentBPS["BTC/USD"] = "11" },
		"extra adjustment": func(r *DriftFloorInput) { r.SpreadFloorAdjustmentBPS["ETH/USD"] = "12" },
		"wrong median":     func(r *DriftFloorInput) { r.MedianAbsDriftBPS = "11" },
		"wrong action":     func(r *DriftFloorInput) { r.RecommendAction = "" },
		"wrong threshold":  func(r *DriftFloorInput) { r.ThresholdBPS = "13" },
		"fraction":         func(r *DriftFloorInput) { r.Fills[0].FeeBPS = "1/3" },
		"exponent":         func(r *DriftFloorInput) { r.Fills[0].FeeBPS, r.Fills[0].AbsFeeBPS = "0e2", "0e2" },
		"absolute":         func(r *DriftFloorInput) { r.Fills[0].AbsFillBPS = "-12" },
		"sum":              func(r *DriftFloorInput) { r.Fills[0].FeeBPS, r.Fills[0].AbsFeeBPS = "2", "2" },
	} {
		t.Run(name, func(t *testing.T) {
			r := syntheticAudit("BTC/USD", 15, "12")
			corrupt(&r)
			got, err := RecalibrateSpreadFloors(r, FloorRecalibrateConfig{})
			if err == nil || len(got.Floors) != 0 {
				t.Fatalf("accepted %+v", got)
			}
		})
	}
}
