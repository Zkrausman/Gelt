package options

import (
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
)

func frontierFixture() FrontierConfig {
	return FrontierConfig{EquityUSD: money.Int(500), FeePerContractUSD: money.MustParse("0.50")}
}

func mustFrontier(t *testing.T, cfg FrontierConfig) FrontierReport {
	t.Helper()
	r, err := EvaluateWidthFrontier(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Qualification != "NOT_QUALIFIED" || r.OptionsLiveUnlockUSD != "2500.00" {
		t.Fatal("changed locks", r)
	}
	return r
}

func TestWidthFrontierFloor(t *testing.T) {
	cfg := frontierFixture()
	cfg.FeePerContractUSD = money.Int(0)
	r := mustFrontier(t, cfg)
	if r.GateStatus != "LOCKED_BELOW_2500_USD" || r.ObservedStatus != "UNAVAILABLE" || len(r.Comparisons) != 0 ||
		r.SleeveUSD != money.Int(75) || r.LossBasis != "GROSS_WIDTH_CEILING" || len(r.Scenarios) != 12 {
		t.Fatal(r)
	}
	a := r.Scenarios[0]
	// Even one $2 crossing on $75 is 800/3 bps before fees.
	if a.OneSpreadBPSOfSleeve.String() != "800/3" || a.OneSpreadBPSOfSleeve.Cmp(money.MustParse("266.66")) < 0 ||
		a.OneSpreadBPSOfSleeve.Cmp(money.Int(150)) <= 0 || a.RoundTripDragUSD != money.Int(4) ||
		a.MinWidthUSD.String() != "8/3" || a.MinEquityAtGateUSD.String() != "16000/9" ||
		*a.MinTestedWidthUSD != money.Int(3) || *a.MinTestedEquityUSD != money.Int(2000) {
		t.Fatal(a)
	}
	p := money.Int(75)
	cfg.PremiumPct = &p
	d := mustFrontier(t, cfg).Scenarios[0].Widths[0]
	if *d.MaxLossUSD != p || !d.Fits15PctCap || d.Clears150BPSGate || d.DragBPSOfMaxLoss.String() != "1600/3" {
		t.Fatal(d)
	}
}

func TestWidthFrontierGrid(t *testing.T) {
	cfg := frontierFixture()
	r := mustFrontier(t, cfg)
	if !reflect.DeepEqual(r, mustFrontier(t, cfg)) || len(r.Scenarios) != 12 {
		t.Fatal("unstable grid")
	}
	for i, s := range r.Scenarios {
		tick := money.MustParse([]string{"0.02", "0.04", "0.05"}[i/4])
		tier := i/2%2 + 1
		fees := money.Int(int64(2 * tier))
		if s.Kind != []string{"debit", "credit"}[i%2] || s.ComboSpreadUSD != tick ||
			s.FeeMultiplier != tier || s.FeesUSD != fees || s.RoundTripDragUSD != tick.Mul(money.Int(200)).Add(fees) ||
			len(s.Widths) != 4 {
			t.Fatal(i, s)
		}
		if i >= 4 && (s.MinWidthUSD.Cmp(r.Scenarios[i-4].MinWidthUSD) <= 0 || s.MinEquityAtGateUSD.Cmp(r.Scenarios[i-4].MinEquityAtGateUSD) <= 0) {
			t.Fatal("larger tick lowered threshold", s)
		}
		if tier == 2 && (s.MinWidthUSD.Cmp(r.Scenarios[i-2].MinWidthUSD) <= 0 || s.MinEquityAtGateUSD.Cmp(r.Scenarios[i-2].MinEquityAtGateUSD) <= 0) {
			t.Fatal("larger fee lowered threshold", s)
		}
		for j, v := range s.Widths {
			width := money.Int([]int64{1, 2, 3, 5}[j])
			if v.WidthUSD != width || v.LossCeilingUSD != width.Mul(money.Int(100)) || v.ReservedUSD != v.LossCeilingUSD.Add(fees) ||
				v.DragBPSFloor.Mul(v.LossCeilingUSD) != s.RoundTripDragUSD.Mul(money.Int(10000)) ||
				v.MinAccountUSDFor15PctCap.Mul(money.MustParse("0.15")) != v.ReservedUSD || v.Fits15PctCap ||
				v.Meets150BPSBound != (width.Cmp(s.MinWidthUSD) >= 0) || v.MaxLossUSD != nil || v.DragBPSOfMaxLoss != nil || v.Clears150BPSGate {
				t.Fatal(i, j, v)
			}
			if j > 0 && (v.DragBPSFloor.Cmp(s.Widths[j-1].DragBPSFloor) >= 0 ||
				v.MinAccountUSDFor15PctCap.Cmp(s.Widths[j-1].MinAccountUSDFor15PctCap) <= 0) {
				t.Fatal("width monotonicity", s)
			}
		}
		if i < 2 {
			if s.MinWidthUSD != money.Int(4) || s.MinEquityAtGateUSD != money.Int(2680) ||
				*s.MinTestedWidthUSD != money.Int(5) || s.MinTestedEquityUSD.String() != "10040/3" {
				t.Fatal(s)
			}
		} else if s.MinTestedWidthUSD != nil || s.MinTestedEquityUSD != nil {
			t.Fatal("invented clearing width", s)
		}
	}
}

func TestWidthFrontierPairedBoundaries(t *testing.T) {
	cfg := frontierFixture()
	// $5 debit at 60% premium, $4 spread stress + $0.50 fees = 150 bps.
	p := money.Int(60)
	cfg.PremiumPct = &p
	fees := []string{"0.1249999999999999", "0.125", "0.1250000000000001"}
	equities := []string{"2003.33", "2003.34", "2499.99", "2500.00", "2500.01"}
	for range 2 {
		for _, f := range fees {
			cfg.FeePerContractUSD = money.MustParse(f)
			a := mustFrontier(t, cfg).Scenarios[0]
			if a.Widths[3].Clears150BPSGate != (f != "0.1250000000000001") ||
				a.MinWidthUSD.Cmp(money.Int(5)) != cfg.FeePerContractUSD.Cmp(money.MustParse("0.125")) {
				t.Fatal(f, a)
			}
		}
		cfg.FeePerContractUSD = money.MustParse("0.125")
		for _, eq := range equities {
			cfg.EquityUSD = money.MustParse(eq)
			r := mustFrontier(t, cfg)
			if (r.GateStatus == viabilityLocked) != (cfg.EquityUSD.Cmp(money.Int(2500)) < 0) ||
				r.Scenarios[0].Widths[3].Fits15PctCap != (eq != "2003.33") || !r.Scenarios[0].Widths[3].Clears150BPSGate {
				t.Fatal(eq, r.GateStatus)
			}
		}
		slices.Reverse(fees)
		slices.Reverse(equities)
	}
}

func TestWidthFrontierPremium(t *testing.T) {
	cfg := frontierFixture()
	p := money.Int(25)
	cfg.PremiumPct = &p
	cfg.ComboSpreadsUSD = []money.Decimal{money.MustParse("0.05"), money.MustParse("0.02")}
	r := mustFrontier(t, cfg)
	p = money.Int(50)
	if len(r.Scenarios) != 8 || *r.PremiumPct != money.Int(25) || r.LossBasis != "SYNTHETIC_PREMIUM_PCT" ||
		r.Scenarios[0].ComboSpreadUSD != cfg.ComboSpreadsUSD[1] || cfg.ComboSpreadsUSD[0] != money.MustParse("0.05") {
		t.Fatal(r)
	}
	d, c := r.Scenarios[0], r.Scenarios[1]
	if d.MinWidthUSD != money.Int(16) || c.MinWidthUSD.String() != "16/3" ||
		*d.Widths[0].MaxLossUSD != money.Int(25) || d.Widths[0].ReservedUSD != money.Int(27) || !d.Widths[0].Fits15PctCap ||
		*c.Widths[0].MaxLossUSD != money.Int(75) || c.Widths[0].ReservedUSD != money.Int(102) || c.Widths[0].Fits15PctCap ||
		c.Widths[0].MinAccountUSDFor15PctCap != money.Int(680) {
		t.Fatal(d, c)
	}
}

func TestWidthFrontierSummaries(t *testing.T) {
	cfg := frontierFixture()
	base := mustFrontier(t, cfg)
	v := FrontierSummary{Evidence: "SYNTHETIC", Feed: "indicative", ContractTermsStatus: "VERIFIED_STANDARD_CONTRACTS",
		Root: "IBIT", WidthUSD: money.Int(2), Pairs: 3, MedianNaturalComboUSD: money.MustParse("0.035")}
	cfg.Summaries = []FrontierSummary{v}
	r := mustFrontier(t, cfg)
	if r.ObservedStatus != "UNAVAILABLE" || len(r.Comparisons) != 3 || !reflect.DeepEqual(r.Scenarios, base.Scenarios) ||
		r.Comparisons[0].MedianMinusFloorUSD != money.MustParse("0.015") || r.Comparisons[2].MedianMinusFloorUSD != money.MustParse("-0.015") {
		t.Fatal(r.Comparisons)
	}
	// Exercise the other input label with invented data only.
	cfg.Summaries[0].Evidence = "RECORDED_INDICATIVE"
	if supplied := mustFrontier(t, cfg); supplied.ObservedStatus != "SUPPLIED_SUMMARY_ONLY" || !reflect.DeepEqual(supplied.Scenarios, base.Scenarios) {
		t.Fatal(supplied)
	}
	for _, mutate := range []func(*FrontierSummary){
		func(x *FrontierSummary) { x.Evidence = "" }, func(x *FrontierSummary) { x.Feed = "other" },
		func(x *FrontierSummary) { x.ContractTermsStatus = "UNVERIFIED_CONTRACT_TERMS" },
		func(x *FrontierSummary) { x.Root = "XYZ" }, func(x *FrontierSummary) { x.WidthUSD = money.Int(4) },
		func(x *FrontierSummary) { x.Pairs = 0 }, func(x *FrontierSummary) { x.MedianNaturalComboUSD = money.Int(-1) },
	} {
		bad := v
		mutate(&bad)
		cfg.Summaries = []FrontierSummary{bad}
		rejectFrontier(t, cfg)
	}
	cfg.Summaries = []FrontierSummary{v, v}
	rejectFrontier(t, cfg)
}

func rejectFrontier(t *testing.T, cfg FrontierConfig) {
	t.Helper()
	if r, err := EvaluateWidthFrontier(cfg); err == nil || !reflect.DeepEqual(r, FrontierReport{}) {
		t.Fatal(cfg, r, err)
	}
}

func TestWidthFrontierRefusals(t *testing.T) {
	d := money.MustParse
	for _, ticks := range [][]money.Decimal{{}, {d("0.02"), d("0.02")}, {d("0.03")}, {d("0.0200000000000001")}, {money.Int(0)}} {
		cfg := frontierFixture()
		cfg.ComboSpreadsUSD = ticks
		rejectFrontier(t, cfg)
	}
	for _, eq := range []string{"0", "-1", "500.001", "1e99"} {
		cfg := frontierFixture()
		cfg.EquityUSD = d(eq)
		rejectFrontier(t, cfg)
	}
	for _, pct := range []string{"0", "-1", "100", "100.01", "0.001"} {
		cfg := frontierFixture()
		p := d(pct)
		cfg.PremiumPct = &p
		rejectFrontier(t, cfg)
	}
	for _, fee := range []string{"-0.01", "1e99", "1e-17"} {
		cfg := frontierFixture()
		cfg.FeePerContractUSD = d(fee)
		rejectFrontier(t, cfg)
	}
}

func TestWidthFrontierUnknownPremiumCannotClear(t *testing.T) {
	cfg := frontierFixture()
	cfg.EquityUSD = money.Int(5000)
	bound := mustFrontier(t, cfg)
	p := money.Int(50)
	cfg.PremiumPct = &p
	half := mustFrontier(t, cfg)
	p = money.Int(80)
	high := mustFrontier(t, cfg)
	for i := range 2 {
		b, h := bound.Scenarios[i].Widths[3], half.Scenarios[i].Widths[3]
		if bound.ThresholdBasis != "BOUND_ONLY" || half.ThresholdBasis != "SYNTHETIC_PREMIUM" ||
			!b.Meets150BPSBound || b.DragBPSFloor != money.Int(120) || b.MaxLossUSD != nil || b.DragBPSOfMaxLoss != nil ||
			b.Clears150BPSGate || h.Clears150BPSGate || h.DragBPSOfMaxLoss.String() != "240" ||
			h.MaxLossUSD.String() != "250" || !b.Fits15PctCap || !h.Fits15PctCap {
			t.Fatal("unknown premium cannot prove clearance", b, h)
		}
	}
	if !high.Scenarios[0].Widths[3].Clears150BPSGate || high.Scenarios[1].Widths[3].Clears150BPSGate {
		t.Fatal("80% debit should clear at exactly 150 bps, credit should fail")
	}
}
