//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestShyFrozenParity(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	until, _ := slices.BinarySearch(etf.Sessions, int64(bearEnd))
	j := slices.Index(etf.Sessions, int64(start+day))
	for _, k := range []int{first, j} {
		etf.Bars["GLD"][k-1][1], etf.Bars["GLD"][k+1][0] = "110", "103"
	}
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, etf.Sessions, cappedCore)
	p := pathPolicy{defense: &plan, window: 20, gate: btcSignedGate(c.rows["BTC/USD"])}
	for tier := int64(1); tier <= 3; tier++ {
		marks, run, err := p.path(e, c, plan.symbols, nil, "invvol", EnforceBreaker, tier)
		if err != nil || run.Sides != [2]int{2, 2} {
			t.Fatal(err, run)
		}
		bear, err := crisisBear(coreStudy{e: e, sessions: etf.Sessions}, plan, first, until, tier)
		if err != nil || bear.account.Sides != 2 {
			t.Fatal(err, bear.account)
		}
		for _, m := range []overlayMarket{
			{e: e, c: c, first: -1, dates: crypto.Sessions, policy: p},
			{e: e, first: first, dates: etf.Sessions[first:until], policy: p},
		} {
			want, dd, fees := marks, run.MaxDD, run.Fees[0].Add(run.Fees[1])
			if m.first >= 0 {
				want, dd, fees = bear.marks, bear.account.MaxDD, bear.account.Fees
			}
			a := newShyAccount(m, tier)
			for i := range m.dates {
				if err := a.advance(m, i, 0); err != nil || a.audit.Final != want[i] {
					t.Fatal(i, tier, err, a.audit.Final, want[i])
				}
			}
			if a.audit.MaxDD != dd || a.books[0].fees.Add(a.books[1].fees) != fees || a.trips != 0 || !a.fees.IsZero() {
				t.Fatal("idle parity", tier, a.audit)
			}
		}
	}
}

func shyFixture(targets []string) overlayMarket {
	m := overlayMarket{e: panel{rows: map[string][]bar{}, index: map[int64]int{}}, policy: pathPolicy{defense: &defensePlan{variant: cappedCore, symbols: targets}, window: 20}}
	for i := range targets {
		m.dates = append(m.dates, bearStart+int64(i)*day)
		for _, s := range []string{"SHY", "GLD"} {
			m.e.rows[s] = append(m.e.rows[s], bar{money.Int(100), one})
		}
	}
	return m
}

func TestShySessionTiming(t *testing.T) {
	t.Parallel()
	m := shyFixture([]string{"", "", "GLD", "", "", "", "", "", "GLD", "", ""})
	m.first = -1
	m.dates = nil
	m.c = panel{spot: true, index: map[int64]int{}}
	for n := 0; n < 14; n++ {
		ts := int64(start + n*day)
		m.dates = append(m.dates, ts)
		m.c.index[ts] = n
		if n != 0 && n != 6 && n != 7 {
			m.e.index[ts] = len(m.e.index)
		}
	}
	for _, tc := range []struct {
		confirm int
		held    []int
	}{
		{0, nil}, {1, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 12}}, {3, []int{8, 9, 10}}, {5, []int{10}},
	} {
		a := newShyAccount(m, 1)
		for n := range m.dates {
			if err := a.advance(m, n, tc.confirm); err != nil {
				t.Fatal(err)
			}
			want := ""
			if n == 3 || n == 11 {
				want = "GLD"
			} else if slices.Contains(tc.held, n) {
				want = "SHY"
			}
			if a.books[0].held != want || a.ctrl.books[0].held == "SHY" {
				t.Fatal(n, tc.confirm, want, a.books[0].held)
			}
		}
		if a.trips != map[int]int{0: 0, 1: 3, 3: 1, 5: 1}[tc.confirm] {
			t.Fatal(tc, a.trips)
		}
	}
}

func TestShyFeesSwitchFloorAndCap(t *testing.T) {
	t.Parallel()
	m := shyFixture([]string{"", "GLD", ""})
	m.e.rows["SHY"][1].open = money.Int(110)
	for tier := int64(1); tier <= 3; tier++ {
		rate := money.Int(tier * 5).Quo(money.Int(10000))
		gross := capUSD.Quo(one.Add(rate))
		exit := gross.Mul(money.MustParse("1.1"))
		a := newShyAccount(m, tier)
		for n := range m.dates {
			if err := a.advance(m, n, 1); err != nil {
				t.Fatal(err)
			}
			if n == 0 && (a.books[0].mark != gross || a.cashSum != money.Int(275)) {
				t.Fatal("budget or reserve", a.books[0].mark, a.cashSum)
			}
		}
		want := gross.Add(exit).Mul(rate)
		if a.trips != 1 || a.fees != want || a.books[0].fees != want.Add(gross.Mul(rate).Mul(money.Int(2))) {
			t.Fatal(tier, a.trips, a.fees, a.books[0].fees, want)
		}
		for _, size := range []money.Decimal{money.MustParse("99.999999"), money.Int(100)} {
			a := newShyAccount(m, tier)
			a.ctrl.limits[0] = size.Mul(one.Add(rate))
			if err := a.advance(m, 0, 1); err != nil || (a.books[0].held == "SHY") != (size == money.Int(100)) {
				t.Fatal(size, err, a.books[0].held)
			}
		}
	}
}

func TestShyBreakerAtOpen(t *testing.T) {
	t.Parallel()
	m := shyFixture([]string{"", "GLD", "", ""})
	// Exactly $150 before exit fee plus $275 cash. The recovery cannot
	// reward a late exit or allow a new entry.
	m.e.rows["SHY"][1].open = money.Int(150).Mul(money.MustParse("1.0005")).Mul(money.Int(100)).Quo(capUSD)
	m.e.rows["SHY"][2].open = money.Int(200)
	a := newShyAccount(m, 1)
	for n := range m.dates {
		if err := a.advance(m, n, 1); err != nil || a.audit.Halted != (n >= 1) {
			t.Fatal(n, err, a.audit)
		}
		if n >= 1 && (a.audit.Final != money.MustParse("424.925") || a.books[0].held != "" || a.trips != 1) {
			t.Fatal(n, a.audit.Final, a.trips)
		}
	}
	m.dates[0] = end
	if a.advance(m, 0, 1) != errCutoff {
		t.Fatal("accepted cutoff")
	}
}

func TestShyVetoAndReentry(t *testing.T) {
	t.Parallel()
	etf, crypto := signedFixture()
	j := slices.Index(etf.Sessions, int64(start+day))
	etf.Bars["QQQ"][j-1][1], etf.Bars["QQQ"][j][1] = "110", "111"
	etf.Bars["SPY"][j][1] = "101"
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, etf.Sessions, cappedCore)
	if !plan.days[j].veto || plan.symbols[j] != "" || plan.symbols[j+1] != "QQQ" {
		t.Fatal("SPY equality or next-open signal")
	}
	e.rows["SHY"] = e.rows["GLD"]
	m := overlayMarket{e: e, c: c, dates: crypto.Sessions[:4], first: -1, policy: pathPolicy{defense: &plan, window: 20}}
	a := newShyAccount(m, 1)
	for n, want := range []string{"", "SHY", "QQQ", ""} {
		if err := a.advance(m, n, 1); err != nil || a.books[0].held != want {
			t.Fatal(n, err, want, a.books[0].held)
		}
	}
}

func TestShyPostCostLatch(t *testing.T) {
	t.Parallel()
	m := shyFixture([]string{"", ""})
	a := newShyAccount(m, 1)
	a.books[1].cash = money.MustParse("150.10")
	a.books[1].mark = a.books[1].cash
	if err := a.advance(m, 0, 1); err != nil || !a.audit.Halted || a.books[0].held != "" || !a.fees.IsZero() {
		t.Fatal("projected entry cost would cross the breaker", err, a.audit)
	}
}

func TestShyCoreGapPreemptsHold(t *testing.T) {
	t.Parallel()
	m := shyFixture([]string{"GLD", "GLD", "GLD", ""})
	m.e.rows["GLD"][1].open = money.Int(60)
	for _, rule := range shyRules {
		a := newShyAccount(m, 1)
		for n := range m.dates {
			if err := a.advance(m, n, rule.confirm); err != nil {
				t.Fatal(err)
			}
			// The frozen idle comparator applies yesterday's post-cost
			// latch. Carry accounts must flatten on the gap itself.
			hold := n == 0 || n == 1 && rule.confirm == 0
			if (a.books[0].held == "GLD") != hold || a.audit.Halted != (n >= 1) || a.trips != 0 {
				t.Fatal(rule.id, n, a.books[0].held, a.audit.Final, a.audit.Halted)
			}
		}
	}
}
