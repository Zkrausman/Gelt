package barbell500

import (
	"testing"

	"gelt/internal/money"
)

func TestCoreAxesUseCompletedCloses(t *testing.T) {
	t.Parallel()
	e := panel{rows: map[string][]bar{}}
	for _, s := range funds {
		rows := make([]bar, 252)
		for i := range rows {
			rows[i].close = money.Int(100)
		}
		e.rows[s] = rows
	}
	q := e.rows["QQQ"]
	q[249].close = money.Int(101)
	q[159].close = money.Int(102)
	q[250].close = money.Int(1)
	if coreWinner(e, 250, 90) != "" || coreWinner(e, 250, 120) != "QQQ" || coreWinner(e, 250, 150) != "QQQ" {
		t.Fatal("wrong horizon")
	}
	q[249].close = money.Int(103)
	if coreWinner(e, 250, 90) != "QQQ" || coreWinner(e, 251, 90) != "" {
		t.Fatal("wrong decision timestamp")
	}
	spy := e.rows["SPY"]
	spy[0].close = one
	spy[250].close = money.Int(500)
	winners := make([]string, 252)
	// GLD is an eligible runner-up. A failed equity winner must leave cash.
	e.rows["GLD"][249].close = money.Int(102)
	e.rows["GLD"][248].close = money.Int(80)
	winners[250] = coreWinner(e, 250, 120)
	for _, n := range []int{0, 150, 200, 250} {
		for _, clamp := range []bool{false, true} {
			p := corePlan(winners, spy, n, clamp)
			veto := n == 150 || n == 200
			if (p.variant == cappedCore) != clamp || p.days[250].veto != veto || (p.symbols[250] == "") != veto || winners[250] != "QQQ" || coreVeto("GLD", spy, 250, n) {
				t.Fatal(n, clamp)
			}
		}
	}
}

func TestCoreBlendSharedCash(t *testing.T) {
	t.Parallel()
	books := invFixture()
	b := books[0]
	rows := make([]bar, 12)
	for i := range rows {
		rows[i] = bar{one, money.Int(int64(100 - i))}
	}
	b.rows["GLD"] = rows
	var x blendStats
	d := dipPlan{symbol: "GLD", budget: capUSD}
	step := func(i int, core string, flat bool) {
		t.Helper()
		ix := [2]int{i, -1}
		old, fees := books.equity(ix), b.fees
		if err := x.execute(books, ix, [2]string{core, ""}, invLimits{capUSD, capUSD}, false, flat, d); err != nil {
			t.Fatal(i, err)
		}
		if books.equity(ix).Add(b.fees.Sub(fees)) != old || b.cash.Sign() < 0 || books[1].cash != capUSD || b.mark.Sub(b.cash).Cmp(capUSD) > 0 {
			t.Fatal("cash or exposure", i)
		}
	}
	step(3, "", false)
	if !b.cash.IsZero() || !x.inDip || x.Entries != 1 {
		t.Fatal("missing dip")
	}
	rows[4].open = money.MustParse("1.01")
	step(4, "", false)
	if x.Trims != 1 || x.Fees != b.fees || !x.inDip {
		t.Fatal("drift not trimmed")
	}
	step(5, "GLD", false)
	if x.inDip || b.held != "GLD" || b.sides != 4 || x.Fees.Cmp(b.fees) >= 0 {
		t.Fatal("core did not preempt and pay both sides")
	}
	step(6, "", false)
	step(7, "", true)
	if b.held != "" || x.inDip || x.Entries != 2 || x.Sessions != 3 || b.sides != 7 {
		t.Fatal("failed liquidation", x, b.sides)
	}
}

func TestCoreBlendIdleLimitAndNoReentry(t *testing.T) {
	t.Parallel()
	books := invFixture()
	b := books[0]
	b.rows["GLD"] = []bar{{one, one}, {one, one}, {one, one}, {one, one}, {one, one}, {one, one}}
	var x blendStats
	d := dipPlan{symbol: "GLD", budget: capUSD}
	limits := invLimits{money.Int(150), money.Int(300)}
	for i := 3; i <= 5; i++ {
		if i == 4 {
			b.rows["GLD"][3].close = money.MustParse("0.9")
			limits = invLimits{capUSD, capUSD}
		}
		if err := x.execute(books, [2]int{i, 1}, [2]string{}, limits, true, false, d); err != nil {
			t.Fatal(err)
		}
		if i < 5 && (b.units != money.Int(150).Quo(one.Add(b.buy)) || b.sides != 1) {
			t.Fatal("resized idle dip", i)
		}
		if books.equity([2]int{i, 1}).Add(x.Fees) != money.Int(500) {
			t.Fatal("transfer broke reserve")
		}
	}
	if x.inDip || x.Entries != 1 || b.sides != 2 || b.held != "" {
		t.Fatal("same-open reentry")
	}
}

func TestCoreStrictTierScreen(t *testing.T) {
	t.Parallel()
	var tiers [3]defenseTier
	tiers[1].Net = one
	if !coreGates(tiers).Passed {
		t.Fatal("only double cost requires positive net")
	}
	for i := range tiers {
		bad := tiers
		bad[i].MaxDD = money.MustParse("0.15")
		if coreGates(bad).Passed {
			t.Fatal("drawdown equality")
		}
		bad = tiers
		bad[i].Dust = 1
		if coreGates(bad).Passed {
			t.Fatal("dust")
		}
		bad = tiers
		bad[i].Hard = []string{"2024-01-01"}
		if coreGates(bad).Passed {
			t.Fatal("trip")
		}
	}
}
