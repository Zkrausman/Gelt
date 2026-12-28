package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestOverlayFrozenParity(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	j := slices.Index(etf.Sessions, int64(start+day))
	etf.Bars["GLD"][j+1][1], etf.Bars["GLD"][j+3][0] = "110", "107"
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	until, _ := slices.BinarySearch(etf.Sessions, int64(bearEnd))
	etf.Bars["GLD"][first-1][1], etf.Bars["GLD"][first+1][0] = "110", "103"
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, etf.Sessions, cappedCore)
	policy := pathPolicy{window: 20, defense: &plan, gate: btcSignedGate(c.rows["BTC/USD"])}
	for tier := int64(1); tier <= 3; tier++ {
		marks, run, err := policy.path(e, c, plan.symbols, nil, "invvol", EnforceBreaker, tier)
		if err != nil || run.Sides != [2]int{2, 2} {
			t.Fatal(tier, err, run)
		}
		bear, err := crisisBear(coreStudy{e: e, sessions: etf.Sessions}, plan, first, until, tier)
		if err != nil || bear.account.Sides != 2 {
			t.Fatal(tier, err, bear.account)
		}
		for _, m := range []overlayMarket{
			{e: e, c: c, dates: crypto.Sessions, first: -1, policy: policy},
			{e: e, dates: etf.Sessions[first:until], first: first, policy: policy},
		} {
			want, fees, dd := marks, run.Fees[0].Add(run.Fees[1]), run.MaxDD
			if m.first >= 0 {
				want, fees, dd = bear.marks, bear.account.Fees, bear.account.MaxDD
			}
			a := newOverlay(m, overlayAllocations[0], tier)
			for i := range m.dates {
				if err := a.advance(m, i); err != nil || a.audit.Final != want[i] {
					t.Fatal(tier, i, err, a.audit.Final, want[i])
				}
			}
			if a.audit.MaxDD != dd || a.lead[0].fees.Add(a.lead[1].fees) != fees {
				t.Fatal(tier, a.audit)
			}
		}
	}
}

func TestOverlayAllocationsAndFloors(t *testing.T) {
	t.Parallel()
	want := [5]overlayAllocation{
		{"lead_100", 450, 0, 0}, {"lead_67_glduup_33", 300, 150, 0}, {"lead_67_btc5_33", 300, 0, 150},
		{"lead_50_glduup_50", 225, 225, 0}, {"equal_three", 300, 150, 0},
	}
	if overlayAllocations != want {
		t.Fatal(overlayAllocations)
	}
	c := washoutFixture(t)
	c.rows["BTC/USD"][55].close = money.Int(90)
	m := overlayMarket{c: c, idle: washoutFlat(c), d: panel{rows: map[string][]bar{"GLD": {{one, one}}, "UUP": {{one, one}}}}}
	for _, r := range want {
		a := newOverlay(m, r, 3)
		_, cash, _ := a.totals([5]int{-1, -1, -1, -1, -1})
		if cash != money.Int(500) {
			t.Fatal(r, cash)
		}
		if err := a.benches(m, 0, 56, false); err != nil {
			t.Fatal(err)
		}
		if r.Defense == 150 && (a.deferred[2] != 1 || a.deferred[3] != 1 || a.defense[0].held != "" || a.defense[1].held != "") {
			t.Fatal(r, a.deferred)
		}
		if r.Defense == 225 && (a.defense[0].held != "GLD" || a.defense[1].held != "UUP") {
			t.Fatal("missing legs")
		}
		if r.Washout == 150 && (a.deferred[4] != 1 || a.wash.sides != 0 || a.wash.cash != money.Int(150)) {
			t.Fatal("gross below floor", a.deferred)
		}
	}
	// Exercise the time stop independently of the unfundable fixed slot.
	// This is a unit fixture only. The CLI cannot request another allocation.
	a := newOverlay(m, want[2], 1)
	a.washBudget, a.wash.cash = capUSD, capUSD
	for i := 56; i <= 61; i++ {
		if err := a.benches(m, -1, i, false); err != nil || (a.wash.held != "") != (i < 61) {
			t.Fatal(i, err, a.wash.held)
		}
	}
	if a.wash.sides != 2 || a.wash.cash.Add(a.wash.fees) != capUSD {
		t.Fatal(a.wash.cash, a.wash.fees)
	}
}

func TestOverlaySharedBreaker(t *testing.T) {
	t.Parallel()
	// Neither loss alone reaches $75. Both components must exit on the
	// next open. A subsequent rally cannot release the shared latch.
	dates := []int64{bearStart, bearStart + day, bearStart + 2*day, bearStart + 3*day}
	p := panel{rows: map[string][]bar{}, index: map[int64]int{}}
	for i, v := range []int64{100, 75, 70, 200} {
		p.index[dates[i]] = i
		for _, s := range []string{"GLD", "UUP", "TLT"} {
			p.rows[s] = append(p.rows[s], bar{money.Int(v), one})
		}
	}
	plan := defensePlan{symbols: []string{"TLT", "TLT", "TLT", "TLT"}}
	m := overlayMarket{e: p, d: p, dates: dates, first: 0, policy: pathPolicy{defense: &plan}}
	for tier := int64(1); tier <= 3; tier++ {
		a := newOverlay(m, overlayAllocations[3], tier)
		rate := money.Int(tier * 5).Quo(money.Int(10000))
		gross := money.MustParse("337.5").Quo(one.Add(rate))
		sale := gross.Mul(money.MustParse("0.7"))
		fees := gross.Add(sale).Mul(rate)
		final := money.MustParse("162.5").Add(sale.Mul(one.Sub(rate)))
		for i := range dates {
			if err := a.advance(m, i); err != nil || a.audit.Halted != (i >= 1) {
				t.Fatal(i, err, a.audit)
			}
			if i == 1 && (a.lead[0].held != "TLT" || a.defense[0].held != "GLD") {
				t.Fatal("early exit")
			}
			if i >= 2 && a.audit.Final != final {
				t.Fatal("settlement", a.audit.Final, final)
			}
		}
		var row overlayRow
		v, err := a.result(&row, 365)
		if err != nil || v["fees_usd"] != fees || row.Trips != 1 || row.Hard != 1 || row.Peak != 1 || row.Sides != [5]int{2, 0, 2, 2, 0} {
			t.Fatal(err, row, v)
		}
	}
	m.dates = []int64{end}
	if newOverlay(m, overlayAllocations[0], 1).advance(m, 0) != errCutoff {
		t.Fatal("accepted boundary")
	}
}

func TestOverlayCalmar(t *testing.T) {
	t.Parallel()
	if _, ok := overlayCalmar(money.Int(500), money.Decimal{}, 365); ok {
		t.Fatal("undefined ratio")
	}
	for _, tc := range []struct {
		final, days int64
		want        string
	}{{550, 365, "1"}, {605, 730, "1"}, {405, 730, "-1"}} {
		got, ok := overlayCalmar(money.Int(tc.final), money.MustParse("0.1"), tc.days)
		if !ok || got.String() != tc.want {
			t.Fatal(tc, got)
		}
	}
}
