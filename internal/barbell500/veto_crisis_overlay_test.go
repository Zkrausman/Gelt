//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestVetoCrisisTargets(t *testing.T) {
	t.Parallel()
	plan := corePlan([]string{"", "GLD", "QQQ"}, nil, 200, true)
	g, u := compressionBars(64), compressionBars(64)
	d := panel{rows: map[string][]bar{"GLD": g, "UUP": u}}
	for i, rule := range vetoRules {
		for j, want := range []string{"", "GLD", []string{"", "GLD", "UUP", ""}[i]} {
			if got, err := vetoTarget(rule, &plan, j, d, 61); err != nil || got != want {
				t.Fatal(rule, j, got, want, err)
			}
		}
	}
	if _, err := vetoTarget(vetoMomentum, &plan, 2, d, 60); err == nil {
		t.Fatal("short warmup")
	}
	for _, tc := range []struct{ gold, dollar, want string }{
		{"90", "100", ""}, {"110", "110", "GLD"}, {"101", "110", "UUP"}, {"120", "110", "GLD"},
	} {
		g[60].close, u[60].close = money.MustParse(tc.gold), money.MustParse(tc.dollar)
		g[61].close, u[61].close = money.Int(1), money.Int(900)
		if got, err := vetoTarget(vetoMomentum, &plan, 2, d, 61); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	g[0].close = money.Int(200)
	if got, err := vetoTarget(vetoMomentum, &plan, 2, d, 61); err != nil || got != "UUP" {
		t.Fatal("incorrect denominator", got, err)
	}
}

func vetoFixture() overlayMarket {
	m := shyFixture([]string{"GLD", "", "", "GLD", ""})
	m.policy.defense.days = make([]defenseDay, len(m.dates))
	m.policy.defense.days[1].veto = true
	m.policy.defense.days[2].veto = true
	m.e.rows["UUP"] = compressionBars(len(m.dates))
	m.d.index = map[int64]int{}
	for i, ts := range m.dates {
		m.d.index[ts] = i + 61
	}
	return m
}

func TestVetoCrisisSwitchAccounting(t *testing.T) {
	t.Parallel()
	for tier := int64(1); tier <= 3; tier++ {
		row := vetoRow{Stress: tier, ID: vetoDollar}
		path, fees, err := row.replay(vetoFixture())
		if err != nil || row.Vetoes != 2 || row.Dollar != 2 || row.Switches != 2 || row.Sides != [2]int{6, 0} {
			t.Fatal(row, err)
		}
		// Three round trips at constant prices, each funded from remaining ETF cash.
		rate := money.Int(5 * tier).Quo(money.Int(10000))
		cash := capUSD
		var total, switches money.Decimal
		for i := range 3 {
			gross := cash.Quo(one.Add(rate))
			fee := gross.Mul(rate)
			if i > 0 {
				switches = switches.Add(fee)
			}
			total = total.Add(fee)
			cash = gross.Sub(fee)
		}
		if fees.entry != total || fees.exit != total || fees.switchEntry != switches ||
			fees.switchExit != total.Sub(cash.Quo(one.Sub(rate)).Mul(rate)) ||
			path.account.Final != cash.Add(money.Int(275)) || path.account.Fees != total.Add(total) {
			t.Fatal("unreconciled switch", tier, fees)
		}
		row = vetoRow{Stress: tier, ID: vetoGold}
		_, fees, err = row.replay(vetoFixture())
		if err != nil || row.Gold != 2 || row.Switches != 0 || row.Sides[0] != 2 || !fees.switchEntry.IsZero() || !fees.switchExit.IsZero() {
			t.Fatal("same GLD holding traded twice", row, err)
		}
	}
}

func TestVetoCrisisBreakerAndClock(t *testing.T) {
	t.Parallel()
	m := vetoFixture()
	m.e.rows["GLD"][1].open = money.Int(60)
	r := vetoRow{ID: vetoDollar, Stress: 1}
	s, _, err := r.replay(m)
	if err != nil || r.Trips != 1 || r.Dollar != 0 || r.Sides != [2]int{2, 0} ||
		s.account.Final.Cmp(money.Int(425)) > 0 || s.marks[1] != s.account.Final {
		t.Fatal("gap must liquidate before switch and latch", r, err)
	}
	m = vetoFixture()
	m.dates[2] = end
	if _, _, err := r.replay(m); err == nil {
		t.Fatal("accepted cutoff")
	}
	m = vetoFixture()
	delete(m.d.index, m.dates[1])
	if _, _, err := r.replay(m); err == nil {
		t.Fatal("missing aligned fund session")
	}
}

func TestVetoCrisisFixedParity(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	until, _ := slices.BinarySearch(etf.Sessions, int64(bearEnd))
	for _, j := range []int{first, slices.Index(etf.Sessions, int64(start+day))} {
		etf.Bars["GLD"][j-1][1], etf.Bars["GLD"][j+1][0] = "110", "103"
	}
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	d := panel{index: map[int64]int{}}
	for i, ts := range etf.Sessions {
		d.index[ts] = i
	}
	plan := planDefense(e, etf.Sessions, cappedCore)
	p := pathPolicy{defense: &plan, gate: btcSignedGate(c.rows["BTC/USD"]), window: 20}
	for tier := int64(1); tier <= 3; tier++ {
		want, run, err := p.path(e, c, plan.symbols, nil, "fixed_25bp", EnforceBreaker, tier)
		if err != nil || run.Sides[1] == 0 {
			t.Fatal("expected crypto control trades", err)
		}
		m := overlayMarket{e: e, c: c, d: d, policy: p, dates: crypto.Sessions, first: -1}
		r := vetoRow{ID: vetoCash, Stress: tier}
		got, fees, err := r.replay(m)
		if err != nil || !slices.Equal(want, got.marks) || got.account.MaxDD != run.MaxDD || r.Sides != run.Sides ||
			fees.entry.Add(fees.exit) != run.Fees[0] || got.account.Fees != run.Fees[0].Add(run.Fees[1]) {
			t.Fatal("fixed trainval control drift", tier, err)
		}
		bear, err := crisisBear(coreStudy{e: e, sessions: etf.Sessions}, plan, first, until, tier)
		if err != nil {
			t.Fatal(err)
		}
		m = overlayMarket{e: e, d: d, first: first, dates: etf.Sessions[first:until], policy: p}
		r = vetoRow{ID: vetoCash, Stress: tier}
		got, _, err = r.replay(m)
		if err != nil || !slices.Equal(bear.marks, got.marks) || got.account != bear.account {
			t.Fatal("bear control drift", tier, err)
		}
	}
}
