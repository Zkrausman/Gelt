package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

// Invented weekday calendar. Omit June 30 so each sleeve has its own
// terminal open and the first strict session is off the rotation phase.
func qualificationFixture(spot bool) Tape {
	t := Tape{Tier3Locked: true, Route: Route, Source: "synthetic", Bars: map[string][][]string{}}
	first, last, symbols := time.Date(2020, 12, 28, 0, 0, 0, 0, time.UTC).Unix(), decemberFirst, funds
	if spot {
		first, last, symbols = overlapStart-56*day, last+3*day, pair
	}
	for ts := first; ts <= last; ts += day {
		wd := time.Unix(ts, 0).UTC().Weekday()
		if !spot && (wd == time.Saturday || wd == time.Sunday || ts == strictStart-day) {
			continue
		}
		t.Sessions = append(t.Sessions, ts)
		for _, s := range symbols {
			t.Bars[s] = append(t.Bars[s], []string{"100", "100"})
		}
	}
	return t
}

func TestQualificationFreshBooksAndPhase(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	i := slices.Index(e.Sessions, strictStart)
	j := slices.Index(c.Sessions, strictStart)
	// A prior breakout stays long through June 30. No July breakout.
	c.Bars["BTC/USD"][j-6][1] = "110"
	c.Bars["BTC/USD"][j-1][0] = "125"
	// 2021 starts on Friday. After the omitted Tuesday the signal
	// dates shift to Mondays. Only the July 6 entry sees this spike.
	k := slices.Index(e.Sessions, strictStart+5*day)
	e.Bars["GLD"][k-1][1] = "110"
	e.Bars["GLD"][k+5][0] = "110"
	// Enter Friday June 26, then exit at the last overlap open on Monday.
	e.Bars["QQQ"][i-3][1] = "110"
	e.Bars["QQQ"][i-1][0] = "120"
	q, err := Qualify(e, c)
	if err != nil {
		t.Fatal(err)
	}
	a, b := q.Windows[0], q.Windows[1]
	if a.Label != "RETROSPECTIVE_OVERLAP" || a.Independent || a.Start.Unix() != overlapStart || a.End.Unix() != strictStart ||
		b.Label != "STRICT_UNSEEN_HOLDOUT" || !b.Independent || b.Start.Unix() != strictStart || b.End.Unix() != decemberFirst+day ||
		b.ETFSessions != len(e.Sessions)-i || b.CalendarDays != 154 || !q.Gates.Passed {
		t.Fatalf("window bounds or gates %+v", q)
	}
	for n, r := range b.Runs {
		x := int64(n + 1)
		net := func(price, buy, sell int64) money.Decimal {
			return money.Int(225).Mul(money.Int(price)).Quo(money.Int(100)).Mul(money.Int(10000 - sell*x)).Quo(money.Int(10000 + buy*x))
		}
		if a.Runs[n].Final != money.Int(50).Add(net(120, 5, 5)).Add(net(125, 15, 25)) || a.Runs[n].Sides != [2]int{2, 2} ||
			r.Sides != [2]int{2, 0} || r.Switches != r.Sides || r.Final != money.Int(275).Add(net(110, 5, 5)) ||
			r.Net != r.Final.Sub(money.Int(500)).Quo(money.Int(500)) || r.MaxDD != money.Int(225).Mul(money.Int(5*x)).Quo(money.Int(10000+5*x)).Quo(money.Int(500)) {
			t.Fatalf("wrong terminal values, capital, or phase %+v / %+v", a.Runs[n], r)
		}
	}
	// An overlap breaker must not latch the strict books or enter the gates.
	c.Bars["BTC/USD"][j-4][0] = "50"
	c.Bars["ETH/USD"][j-1][1] = "120"
	c.Bars["ETH/USD"][j+153][0] = "110"
	c.Bars["ETH/USD"][j+153][1] = "999"
	q, err = Qualify(e, c)
	if err != nil || !q.Windows[0].Runs[1].Halted || !q.Gates.Passed || q.Windows[1].Runs[1].Sides != [2]int{2, 2} ||
		q.Windows[1].Runs[1].Final != b.Runs[1].Final.Sub(money.Int(225)).Add(money.Int(225).Mul(money.Int(110)).Mul(money.Int(9950)).Quo(money.Int(100*10030))) {
		t.Fatalf("window isolation, prior signal or last open: %+v %v", q, err)
	}
}

func TestQualificationGates(t *testing.T) {
	t.Parallel()
	var runs [3]QualificationRun
	if strictGates(runs).Passed {
		t.Fatal("zero return")
	}
	runs[1].Net = money.MustParse("0.000000000000001")
	runs[0].Net = money.Int(-1)
	runs[2].MaxDD = money.MustParse("0.149999999999999")
	if !strictGates(runs).Passed {
		t.Fatal("only tier two needs positive net")
	}
	for i := range runs {
		bad := runs
		bad[i].MaxDD = money.MustParse("0.15")
		if g := strictGates(bad); g.Passed || g.DrawdownOK {
			t.Fatal("inclusive drawdown", i)
		}
		bad = runs
		bad[i].Hard = []string{"trip"}
		if g := strictGates(bad); g.Passed || g.NoTrips {
			t.Fatal("floor", i)
		}
		bad = runs
		bad[i].Peak = []string{"trip"}
		if g := strictGates(bad); g.Passed || g.NoTrips {
			t.Fatal("peak", i)
		}
		bad = runs
		bad[i].Dust = 1
		if g := strictGates(bad); g.Passed || g.NoDust {
			t.Fatal("dust", i)
		}
	}
}

func trimFixture(p *Tape, lo, hi int) {
	p.Sessions = p.Sessions[lo:hi]
	for s, rows := range p.Bars {
		p.Bars[s] = rows[lo:hi]
	}
}

func removeSessions(p *Tape, lo, hi int) {
	p.Sessions = slices.Delete(p.Sessions, lo, hi)
	for s, rows := range p.Bars {
		p.Bars[s] = slices.Delete(rows, lo, hi)
	}
}

func TestQualificationMinimumCoverage(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	trimFixture(&e, 0, slices.Index(e.Sessions, strictStart)+100)
	trimFixture(&c, 0, slices.Index(c.Sessions, strictStart)+150)
	first, _ := slices.BinarySearch(e.Sessions, overlapStart)
	removeSessions(&e, 121, first)
	q, err := Qualify(e, c)
	if err != nil || q.Windows[1].ETFSessions != 100 || q.Windows[1].End.Unix() != e.Sessions[len(e.Sessions)-1]+day || q.Gates.Passed {
		t.Fatal("alternative coverage or zero return", err, q)
	}
}

func TestQualificationValidation(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(e, c *Tape){
		"ETF source":    func(e, c *Tape) { e.Source = "unknown" },
		"crypto source": func(e, c *Tape) { c.Source = "unknown" },
		"lock":          func(e, c *Tape) { c.Tier3Locked = false },
		"route":         func(e, c *Tape) { e.Route = "" },
		"universe":      func(e, c *Tape) { delete(e.Bars, "SPY") },
		"invalid price": func(e, c *Tape) { c.Bars["BTC/USD"][0][0] = "NaN" },
		"duplicate":     func(e, c *Tape) { e.Sessions[2] = e.Sessions[1] },
		"midnight":      func(e, c *Tape) { e.Sessions[5]++ },
		"2020":          func(e, c *Tape) { trimFixture(e, 4, len(e.Sessions)) },
		"anchor": func(e, c *Tape) {
			next, _ := slices.BinarySearch(e.Sessions, time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC).Unix())
			removeSessions(e, 4, next)
		},
		"120 prior": func(e, c *Tape) {
			first, _ := slices.BinarySearch(e.Sessions, overlapStart)
			removeSessions(e, 120, first)
		},
		"ETF short":     func(e, c *Tape) { trimFixture(e, 0, slices.Index(e.Sessions, strictStart)+99) },
		"gap":           func(e, c *Tape) { c.Sessions[1] += day },
		"short history": func(e, c *Tape) { trimFixture(c, 1, len(c.Sessions)) },
		"tail":          func(e, c *Tape) { trimFixture(c, 0, len(c.Sessions)-4) },
		"149 days": func(e, c *Tape) {
			trimFixture(e, 0, slices.Index(e.Sessions, strictStart)+100)
			trimFixture(c, 0, slices.Index(c.Sessions, strictStart)+149)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, c := qualificationFixture(false), qualificationFixture(true)
			change(&e, &c)
			if _, err := Qualify(e, c); err == nil {
				t.Fatal("accepted invalid tape")
			}
		})
	}
}

func TestQualificationConjunctionWindows(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	i := slices.Index(e.Sessions, strictStart)
	j := slices.Index(c.Sessions, strictStart)
	// The overlap's ETF terminal open precedes its crypto terminal open.
	// A new strict book must start with $225 per sleeve, no inherited
	// exposure and the same 2021 rotation phase.
	e.Bars["QQQ"][i-3][1], e.Bars["QQQ"][i-1][0] = "110", "120"
	k := slices.Index(e.Sessions, strictStart+5*day)
	e.Bars["GLD"][k-1][1], e.Bars["GLD"][k+5][0] = "110", "110"
	btc, eth := c.Bars["BTC/USD"], c.Bars["ETH/USD"]
	btc[j-1][1], btc[j][1], btc[j+1][1] = "101", "102", "90"
	eth[j-1][1], eth[j][1], eth[j+1][1] = "105", "145", "145"
	eth[j+2][0] = "110"
	q, err := QualifyConjunction(e, c)
	if err != nil || !q.Gates.Passed || q.Windows[0].Independent || !q.Windows[1].Independent {
		t.Fatal(q, err)
	}
	for n, r := range q.Windows[1].Runs {
		x := int64(n + 1)
		overlap := q.Windows[0].Runs[n]
		want := capUSD.Mul(money.Int(120)).Mul(money.Int(10000 - 5*x)).Quo(money.Int(100 * (10000 + 5*x)))
		if overlap.Final != money.Int(275).Add(want) || overlap.Sides != [2]int{2, 0} {
			t.Fatal("separate last ETF open", overlap)
		}
		gross := capUSD.Mul(money.Int(10000)).Quo(money.Int(10000 + 25*x))
		fees := gross.Mul(money.MustParse("2.10")).Mul(money.Int(25 * x)).Quo(money.Int(10000))
		if r.Stress != x || r.Halted || r.Sides != [2]int{2, 2} || r.Fees[1] != fees || r.Fees[0].Sign() <= 0 ||
			r.Final.Cmp(money.Int(500)) <= 0 || r.Net != r.Final.Quo(money.Int(500)).Sub(one) {
			t.Fatal("strict phase, matched costs or gate exit", r)
		}
	}
	// A strict-window crash must not alter any earlier mark or trade.
	eth[j+1][0], eth[j+2][0] = "50", "100"
	crash, err := QualifyConjunction(e, c)
	if err != nil || crash.Gates.Passed || crash.Gates.NoTrips || crash.Gates.DrawdownOK ||
		crash.Windows[0].Runs[0].Final != q.Windows[0].Runs[0].Final {
		t.Fatal(crash, err)
	}
	for _, r := range crash.Windows[1].Runs {
		if !r.Halted || r.Sides != [2]int{0, 2} || r.Flattened["ETH/USD"] != "2026-07-03" {
			t.Fatal("breaker failed to latch", r)
		}
	}
	c.Route = "ROUTE_PAPER"
	if _, err := QualifyConjunction(e, c); err == nil {
		t.Fatal("unlocked qualification")
	}
}

func TestQualificationConjunctionTerminal(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	j := slices.Index(c.Sessions, decemberFirst)
	c.Bars["BTC/USD"][j-2][1], c.Bars["BTC/USD"][j-1][1] = "101", "102"
	c.Bars["ETH/USD"][j-2][1], c.Bars["ETH/USD"][j-1][1] = "105", "106"
	c.Bars["ETH/USD"][j][0] = "110"
	q, err := QualifyConjunction(e, c)
	if err != nil || !q.Gates.Passed || q.Windows[1].Runs[0].Sides != [2]int{0, 2} {
		t.Fatal(q, err)
	}
	c.Bars["ETH/USD"][j][0] = "1"
	if _, err := QualifyConjunction(e, c); err == nil {
		t.Fatal("terminal dust cannot settle")
	}
}

func TestQualificationConjunctionSizesFromControl(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	// A profitable crypto round trip in the completed risk window moves
	// the ETF cap to $300. The next rotation must use transferred cash.
	j := slices.Index(c.Sessions, strictStart+21*day)
	btc, eth := c.Bars["BTC/USD"], c.Bars["ETH/USD"]
	btc[j-1][1], btc[j][1] = "101", "90"
	eth[j-1][1], eth[j][1], eth[j+1][0] = "105", "140", "110"
	k := slices.Index(e.Sessions, strictStart+26*day)
	e.Bars["GLD"][k-1][1] = "110"
	q, err := QualifyConjunction(e, c)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range q.Windows[1].Runs {
		stress := int64(i + 1)
		fee := 5 * stress
		proceeds := capUSD.Mul(money.Int(110 * (10000 - 25*stress))).Quo(money.Int(100 * (10000 + 25*stress)))
		budget := capUSD.Add(proceeds.Sub(money.Int(150)))
		if budget.Cmp(money.Int(300)) > 0 {
			budget = money.Int(300)
		}
		want := budget.Mul(money.Int(2 * fee)).Quo(money.Int(10000 + fee))
		if r.Fees[0] != want || r.Sides != [2]int{2, 2} || r.Halted {
			t.Fatal("expected a resized ETF trade", r, want)
		}
	}
}
