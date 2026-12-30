package options

import (
	"testing"

	"gelt/internal/money"
)

func rollExample(root string, put bool) ([]TrendCapture, RollLimits) {
	l := RollLimits{CloseDTE: 2, Fee: money.MustParse("0.655"), MaxMove: money.MustParse("0.6572"),
		Width: money.MustParse("0.50"), Percent: money.Int(25)}
	pair := func(dte int, bid string) TrendChain {
		a, b := calibrationLeg(100, bid, "2.05"), calibrationLeg(105, "1", "1.05")
		if put {
			a.Bid, b.Bid = b.Bid, a.Bid
			a.Ask, b.Ask = b.Ask, a.Ask
		}
		return TrendChain{root, dte, put, []CalibrationQuote{a, b}}
	}
	return []TrendCapture{
		trendDay(7, pair(14, "2")), trendDay(18, pair(3, "2")),
		trendDay(19, pair(2, "1.90"), pair(45, "2")), trendDay(20, pair(44, "2")),
	}, l
}

func rollOne(t *testing.T, days []TrendCapture, l RollLimits) RollResult {
	t.Helper()
	got, err := RollViability(days, l)
	if err != nil || len(got) != 1 {
		t.Fatal(err, got)
	}
	return got[0]
}

func TestRollViabilityNaturals(t *testing.T) {
	for _, root := range []string{"SPY", "QQQ", "IBIT"} {
		for _, put := range []bool{false, true} {
			days, l := rollExample(root, put)
			r := rollOne(t, days, l)
			if !r.Viable || r.Root != root || len(r.Cycles) != 2 || r.Friction != money.MustParse("0.5") {
				t.Fatal(r)
			}
			x, y := r.Cycles[0], r.Cycles[1]
			if x.Entry != "2025-02-07" || x.Exit != "2025-02-19" || x.DTE != 2 || y.Entry != x.Exit || y.DTE != 44 ||
				(x.Right == Put) != put || (x.Long.Cmp(x.Short) > 0) != put || x.Debit.String() != "1.05" || x.Credit.String() != "0.85" ||
				x.Spread.String() != "0.1" || x.Slippage.String() != "0.2" || x.RollDebit.String() != "0.2" || !y.RollDebit.IsZero() {
				t.Fatal(x, y)
			}
			for i, s := range r.Stress {
				if !s.Viable || s.Multiplier != i+1 || s.Fees.String() != [3]string{"5.24", "10.48", "15.72"}[i] ||
					s.Move.String() != [3]string{"0.5524", "0.6048", "0.6572"}[i] {
					t.Fatal(s)
				}
			}
			l.MaxMove = money.MustParse("0.6571999999999999")
			r = rollOne(t, days, l)
			if r.Viable || !r.Stress[1].Viable || r.Stress[2].Viable {
				t.Fatal(r)
			}
			l.MaxMove = money.MustParse("0.49")
			if rollOne(t, days, l).Stress[0].Viable {
				t.Fatal("roll friction escaped move bound")
			}
		}
	}
}

func TestRollViabilityLiquidity(t *testing.T) {
	days, l := rollExample("QQQ", false)
	c := &days[1].Chains[0]
	c.Quotes = append(c.Quotes, calibrationLeg(110, "0", "1"), calibrationLeg(115, "0.74", "1"))
	l.MaxZero = money.Int(1).Quo(money.Int(12))
	l.MaxWide = l.MaxZero
	r := rollOne(t, days, l)
	if !r.Viable || r.Quotes != 12 || r.ZeroBids != 1 || r.Wide != 1 || r.ZeroRatio != "0.083333333333333333" {
		t.Fatal(r)
	}
	for _, limit := range []*money.Decimal{&l.MaxZero, &l.MaxWide} {
		old := *limit
		*limit = money.MustParse("0.083333333333333333")
		r = rollOne(t, days, l)
		if r.Viable || r.Refusal != "liquidity_limits" || r.Stress[0].Viable {
			t.Fatal(r)
		}
		*limit = old
	}
}

func TestRollViabilityRefusals(t *testing.T) {
	for name, change := range map[string]func([]TrendCapture){
		"no_entry":           func(d []TrendCapture) { d[0].Chains[0].DTE = 13 },
		"missing_held_quote": func(d []TrendCapture) { d[1].Chains[0].Quotes[1].Strike = money.Int(110) },
		"no_replacement":     func(d []TrendCapture) { d[2].Chains[1].Put = true },
		"unusable_exit":      func(d []TrendCapture) { d[2].Chains[0].Quotes[0].Bid = money.Int(0) },
		"late_exit": func(d []TrendCapture) {
			d[2].At = d[2].At.AddDate(0, 0, 1)
			d[2].Chains[0].DTE = 1
			d[3].At = d[3].At.AddDate(0, 0, 1)
		},
	} {
		days, l := rollExample("SPY", false)
		change(days)
		r := rollOne(t, days, l)
		if r.Viable || r.Refusal != name || r.Stress[0].Viable {
			t.Fatal(name, r)
		}
	}
	days, l := rollExample("SPY", false)
	if r := rollOne(t, days[:3], l); r.Viable || r.Refusal != "no_roll" {
		t.Fatal(r)
	}
	// A credit roll cannot erase the crossing costs or the fee reserve.
	days[2].Chains[0].Quotes[0] = calibrationLeg(100, "3", "3.05")
	r := rollOne(t, days, l)
	if !r.Cycles[0].RollDebit.IsZero() || r.Friction.String() != "0.2" {
		t.Fatal(r)
	}
}

func TestRollViabilityBoundedPayoff(t *testing.T) {
	days, l := rollExample("SPY", false)
	l.MaxMove = money.Int(10)
	l.Fee = money.MustParse("98.75")
	r := rollOne(t, days, l)
	if r.Stress[0].Viable {
		t.Fatal("fee reserve consumes the entire $5 wing", r)
	}
	l.Fee = money.MustParse("98.7499")
	if !rollOne(t, days, l).Stress[0].Viable {
		t.Fatal("lost sub-cent payoff")
	}
}

func TestRollViabilityInvalid(t *testing.T) {
	for _, change := range []func([]TrendCapture, *RollLimits){
		func(_ []TrendCapture, l *RollLimits) { l.CloseDTE = 1 },
		func(_ []TrendCapture, l *RollLimits) { l.CloseDTE = 45 },
		func(_ []TrendCapture, l *RollLimits) { l.MaxWide = money.Int(2) },
		func(_ []TrendCapture, l *RollLimits) { l.Fee = money.Int(-1) },
		func(d []TrendCapture, _ *RollLimits) { d[0], d[1] = d[1], d[0] },
		func(d []TrendCapture, _ *RollLimits) { d[0].Chains[0].DTE = 46 },
		func(d []TrendCapture, _ *RollLimits) { d[1].Chains[0].Root = "XYZ" },
		func(d []TrendCapture, _ *RollLimits) { d[2].Chains[0], d[2].Chains[1] = d[2].Chains[1], d[2].Chains[0] },
		func(d []TrendCapture, _ *RollLimits) { d[3].Chains[0].Quotes[0].Ask = money.Int(1) },
		func(d []TrendCapture, _ *RollLimits) { d[3].Chains[0].Quotes[1].Strike = money.Int(100) },
	} {
		days, l := rollExample("IBIT", false)
		change(days, &l)
		if r, err := RollViability(days, l); err == nil || r != nil {
			t.Fatal(r)
		}
	}
}
