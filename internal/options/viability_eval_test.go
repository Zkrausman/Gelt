package options

import (
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
)

const viabilityWing = "SPY250221C00100500"

func viabilityDay(t *testing.T, day, bid, ask string) Snapshot {
	t.Helper()
	return observed(t, day, 15,
		chainQuote{Symbol: callShort, Bid: bid, Ask: ask},
		chainQuote{Symbol: viabilityWing, Bid: "0.99", Ask: "1.01"})
}

func viabilityConfig() ViabilityConfig {
	return ViabilityConfig{CloseDTE: 7, FeePerContractUSD: money.MustParse("0.50")}
}

func TestViabilityFullDrag(t *testing.T) {
	terms := creditTerms(t, callShort, viabilityWing)
	tape := []Snapshot{viabilityDay(t, "2025-02-07", "1.19", "1.21"), viabilityDay(t, "2025-02-14", "1.39", "1.41")}
	got, err := EvaluateSmallAccountViability(terms, tape, viabilityConfig())
	if err != nil || !got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" || got.Qualification != "NOT_QUALIFIED" ||
		got.OptionsLiveUnlockUSD != "2500.00" || got.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" ||
		got.MaxCollateralUSD != money.Int(75) || len(got.Roots) != 3 || got.Roots["SPY"].SmallAccountVerdict != viabilityBench {
		t.Fatal(got, err)
	}
	again, err := EvaluateSmallAccountViability(terms, tape, viabilityConfig())
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatal("nondeterministic report", err)
	}
	for _, root := range []string{"IBIT", "QQQ"} {
		r := got.Roots[root]
		if r.SmallAccountVerdict != viabilityLocked || r.FeeStress[0].Debit.Status != "UNAVAILABLE" ||
			r.FeeStress[1].Credit.MedianDragPctMaxProfit != nil {
			t.Fatal(root, r)
		}
	}
	// $20 -> $40 mid. Four widths of $2 each plus four fees.
	a, b := got.Roots["SPY"].FeeStress[0], got.Roots["SPY"].FeeStress[1]
	if a.Multiplier != 1 || b.Multiplier != 2 || b.Fee != money.Int(1) ||
		a.Debit.Pairs != 1 || a.Debit.Status != "AVAILABLE" || *a.Debit.BreakevenWinRatePct != money.Int(60) ||
		a.Debit.MedianDragPctMaxProfit.String() != "100/3" || *a.Debit.MeanNetChangeUSD != money.Int(10) ||
		*b.Debit.BreakevenWinRatePct != money.Int(64) || *b.Debit.MedianDragPctMaxProfit != money.Int(40) ||
		*b.Debit.MeanNetChangeUSD != money.Int(8) || *a.Credit.BreakevenWinRatePct != money.Int(80) ||
		*a.Credit.MedianDragPctMaxProfit != money.Int(50) || *b.Credit.MeanNetChangeUSD != money.Int(-32) {
		t.Fatal(a, b)
	}
	// Exactly zero stress-adjusted change at 2x cannot clear.
	tape[1] = viabilityDay(t, "2025-02-14", "1.31", "1.33")
	got, err = EvaluateSmallAccountViability(terms, tape, viabilityConfig())
	if err != nil || got.Roots["SPY"].SmallAccountVerdict != viabilityLocked || !got.Roots["SPY"].FeeStress[1].Debit.MeanNetChangeUSD.IsZero() {
		t.Fatal(got, err)
	}
}

func TestViabilityCollateral(t *testing.T) {
	terms := creditTerms(t, callShort, callWing)
	for _, tc := range []struct {
		cap      int64
		ask      string
		one, two int
	}{
		{50, "1.48", 1, 0}, {50, "1.4800000000000001", 0, 0}, {75, "1.73", 1, 0}, {75, "1.71", 1, 1}, {100, "1.98", 1, 0},
	} {
		cfg := viabilityConfig()
		cfg.MaxCollateralUSD = money.Int(tc.cap)
		snapshot := func(day, ask string) Snapshot {
			return observed(t, day, 15, chainQuote{Symbol: callShort, Bid: "1.4", Ask: ask}, chainQuote{Symbol: callWing, Bid: "1", Ask: "1.01"})
		}
		got, err := EvaluateSmallAccountViability(terms, []Snapshot{snapshot("2025-02-06", tc.ask), snapshot("2025-02-14", "1.42")}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		tiers := got.Roots["SPY"].FeeStress
		if tiers[0].Debit.Pairs != tc.one || tiers[1].Debit.Pairs != tc.two ||
			tiers[0].Credit.Pairs != 0 || tiers[1].Credit.Pairs != 0 || got.Roots["SPY"].SmallAccountVerdict != viabilityLocked {
			t.Fatal(tc, tiers)
		}
	}
}

func TestViabilityPutAndEvenMedian(t *testing.T) {
	const wing, near = "IBIT250221P00099500", "IBIT250221P00100000"
	terms := creditTerms(t, wing, near)
	day := func(date, bid, ask string) Snapshot {
		return observed(t, date, 15, chainQuote{Symbol: wing, Bid: "1", Ask: "1"}, chainQuote{Symbol: near, Bid: bid, Ask: ask})
	}
	tape := []Snapshot{day("2025-02-06", "1.29", "1.31"), day("2025-02-07", "1.27", "1.33"), day("2025-02-14", "1.09", "1.11")}
	got, err := EvaluateSmallAccountViability(terms, tape, viabilityConfig())
	if err != nil {
		t.Fatal(err)
	}
	root := got.Roots["IBIT"]
	c := root.FeeStress[0].Credit
	// $30 -> $10 credit, drag $6 and $10. Median of 20% and 100/3%.
	if c.Pairs != 2 || c.MedianDragPctMaxProfit.String() != "80/3" || *c.MeanNetChangeUSD != money.Int(12) ||
		*c.BreakevenWinRatePct != money.Int(56) || root.SmallAccountVerdict != viabilityBench {
		t.Fatal(root)
	}
}

func TestViabilityMissingAndStaleExits(t *testing.T) {
	terms := creditTerms(t, callShort, viabilityWing, callWing)
	entry := viabilityDay(t, "2025-02-07", "1.19", "1.21")
	valid := viabilityDay(t, "2025-02-14", "1.39", "1.41")
	cfg := viabilityConfig()
	late := viabilityDay(t, "2025-02-18", "1.39", "1.41")
	for _, tc := range []struct {
		wing, bid, ask, stringTime string
		matched                    bool
	}{
		{viabilityWing, "0.99", "1.01", "2025-02-14T14:45:00Z", true},
		{viabilityWing, "0.99", "1.01", "2025-02-14T14:44:59.999999999Z", false},
		{viabilityWing, "0.99", "1.01", "2025-02-13T15:00:00Z", false},
		{viabilityWing, "0", "1.01", "", false}, {viabilityWing, "1.02", "1.01", "", false},
		{callWing, "0.99", "1.01", "", false}, {viabilityWing, "0.01", "0.02", "", false},
	} {
		exit := observed(t, "2025-02-14", 15, chainQuote{Symbol: callShort, Bid: "1.39", Ask: "1.41"},
			chainQuote{Symbol: tc.wing, Bid: tc.bid, Ask: tc.ask, Timestamp: tc.stringTime})
		got, err := EvaluateSmallAccountViability(terms, []Snapshot{entry, exit, late}, cfg)
		if err != nil {
			t.Fatal(tc, err)
		}
		r := got.Roots["SPY"]
		d := r.FeeStress[0].Debit
		if (d.Pairs == 1) != tc.matched || !tc.matched && (d.MissingExits != 1 || d.Status != "UNAVAILABLE" ||
			d.BreakevenWinRatePct != nil || d.MeanNetChangeUSD != nil || r.SmallAccountVerdict != viabilityLocked) {
			t.Fatal(tc, r)
		}
	}
	evening := valid
	evening.At = evening.At.Add(4*time.Hour + 45*time.Minute)
	for _, tape := range [][]Snapshot{{entry}, {entry, late}, {entry, evening}} {
		r, err := EvaluateSmallAccountViability(terms, tape, cfg)
		if err != nil {
			t.Fatal(err)
		}
		d := r.Roots["SPY"].FeeStress[0].Debit
		if d.Pairs != 0 || d.Pending+d.MissingExits != 1 || (d.Pending == 1) != (len(tape) == 1) {
			t.Fatal(tape, d)
		}
	}
}

func TestViabilityRefusals(t *testing.T) {
	terms := creditTerms(t, callShort, viabilityWing)
	a := viabilityDay(t, "2025-02-06", "1.19", "1.21")
	b := viabilityDay(t, "2025-02-07", "1.19", "1.21")
	cfg := viabilityConfig()
	reject := func(terms ContractTerms, cfg ViabilityConfig, tape ...Snapshot) {
		t.Helper()
		if r, err := EvaluateSmallAccountViability(terms, tape, cfg); err == nil || !reflect.DeepEqual(r, ViabilityReport{}) {
			t.Fatal(r, err)
		}
	}
	reject(ContractTerms{}, cfg, a)
	reject(creditTerms(t, callShort), cfg, a)
	reject(terms, cfg, b, a)
	reject(terms, cfg, a, a)
	reject(terms, cfg, viabilityDay(t, "2025-02-08", "1.19", "1.21"))
	for _, n := range []int{0, 4, 15} {
		bad := cfg
		bad.CloseDTE = n
		reject(terms, bad, a)
	}
	for _, n := range []int{5, 14} {
		pass := cfg
		pass.CloseDTE = n
		if _, err := EvaluateSmallAccountViability(terms, []Snapshot{a}, pass); err != nil {
			t.Fatal(n, err)
		}
	}
	for _, v := range []string{"-1", "0", "50.01", "74.999", "100.01"} {
		bad := cfg
		if v == "-1" || v == "0" {
			bad.FeePerContractUSD = money.MustParse(v)
		} else {
			bad.MaxCollateralUSD = money.MustParse(v)
		}
		reject(terms, bad, a)
	}
	bad := a
	bad.Name = b.Name
	reject(terms, cfg, bad)
	bad = a
	bad.At = bad.At.Add(time.Minute)
	reject(terms, cfg, bad)
	bad = viabilityDay(t, "2025-02-06", "1.2", "1.21")
	bad.At = bad.At.Add(time.Second)
	reject(terms, cfg, a, bad)
	reject(terms, cfg, observed(t, "2025-02-06", 15, chainQuote{Symbol: callShort, Bid: "1", Ask: "2", Timestamp: "2025-02-06T15:00:00.000000001Z"},
		chainQuote{Symbol: viabilityWing, Bid: "1", Ask: "2"}))
}

func TestViabilityIncompleteSlots(t *testing.T) {
	terms := creditTerms(t, callShort, viabilityWing)
	day := func(date, bid, ask string) Snapshot {
		stamp := date + "T19:45:00Z"
		record := observed(t, date, 19, chainQuote{Symbol: callShort, Bid: bid, Ask: ask, Timestamp: stamp},
			chainQuote{Symbol: viabilityWing, Bid: "0.99", Ask: "1.01", Timestamp: stamp})
		record.At = record.At.Add(45 * time.Minute)
		return record
	}
	tape := []Snapshot{
		viabilityDay(t, "2025-02-07", "1.19", "1.21"),
		day("2025-02-07", "1.19", "1.21"),
		day("2025-02-14", "1.39", "1.41"),
	}
	got, err := EvaluateSmallAccountViability(terms, tape, viabilityConfig())
	if err != nil {
		t.Fatal(err)
	}
	r := got.Roots["SPY"]
	d := r.FeeStress[0].Debit
	if d.Pairs != 1 || d.MissingExits != 1 || d.Status != "INCOMPLETE" || *d.MeanNetChangeUSD != money.Int(10) || r.SmallAccountVerdict != viabilityLocked {
		t.Fatal(r)
	}
}
