package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func washoutFixture(t *testing.T) panel {
	t.Helper()
	_, c := signedFixture()
	for _, rows := range c.Bars {
		for _, r := range rows {
			r[0], r[1] = "100", "100"
		}
	}
	p, err := parse(c, true)
	if err != nil {
		t.Fatal(err)
	}
	p.volCap = true
	return p
}

func TestWashoutStopsCostsAndCausality(t *testing.T) {
	t.Parallel()
	for _, rule := range washoutRules {
		c := washoutFixture(t)
		rows := c.rows[rule.symbol]
		rows[55].close = money.Int(92)
		rows[56+rule.stop].open = money.Int(110)
		for stress := int64(1); stress <= 3; stress++ {
			marks, r, err := washoutPath(c, washoutFlat(c), rule, stress)
			fee := money.Int(stress * 25).Quo(money.Int(10000))
			gross := capUSD.Quo(one.Add(fee))
			sale := gross.Mul(money.MustParse("1.1"))
			final := money.Int(275).Add(sale.Mul(one.Sub(fee)))
			if err != nil || r.Sides != [2]int{0, 2} || r.Halted || r.Final != final || r.Fees[1] != gross.Add(sale).Mul(fee) ||
				marks[55] != money.Int(500) || marks[56] != money.Int(275).Add(gross) ||
				marks[55+rule.stop] != marks[56] || marks[56+rule.stop] != final || marks[len(marks)-1] != final {
				t.Fatal(rule, stress, r, err)
			}
		}
		rows[56].close = money.Int(110)
		marks, r, err := washoutPath(c, washoutFlat(c), rule, 1)
		if err != nil || marks[56] == money.Int(500) || marks[57] != r.Final || r.Sides[1] != 2 || marks[57].Cmp(marks[56]) >= 0 {
			t.Fatal("current close leaked or failed to exit next open", rule, r, err)
		}
		rows[55].close = money.MustParse("92.00000001")
		if exhausted(rows, 56) {
			t.Fatal("subthreshold decline")
		}
		rows[55].close, rows[35].close = money.Int(92), money.Int(92)
		if exhausted(rows, 56) || exhausted(rows, 55) {
			t.Fatal("tie or incomplete history")
		}
	}
}

func TestWashoutSharedUngatedTrend(t *testing.T) {
	t.Parallel()
	c := washoutFixture(t)
	btc, eth := c.rows["BTC/USD"], c.rows["ETH/USD"]
	btc[55].close = money.Int(170)
	eth[56].close = money.Int(90)
	// At 57 there is no fresh breakout, but BTC has not made a new
	// 20-day low. A high-volatility prior entry still excludes ETH.
	if quiet(btc, 56) || !exhausted(eth, 57) || washoutFlat(c)[57] {
		t.Fatal("invalid trend fixture")
	}
	_, r, err := washoutPath(c, washoutFlat(c), washoutRules[2], 1)
	if err != nil || r.Sides[1] != 0 {
		t.Fatal(r, err)
	}
	btc[56].close = money.Int(99)
	if !washoutFlat(c)[57] {
		t.Fatal("trend did not exit")
	}
	_, r, err = washoutPath(c, washoutFlat(c), washoutRules[2], 1)
	if err != nil || r.Sides[1] != 2 {
		t.Fatal(r, err)
	}
}

func TestWashoutBreakerFloorAndSettlement(t *testing.T) {
	t.Parallel()
	c := washoutFixture(t)
	btc := c.rows["BTC/USD"]
	btc[55].close, btc[90].close = money.Int(90), money.Int(85)
	btc[57].open, btc[58].open = money.Int(50), money.Int(80)
	marks, r, err := washoutPath(c, washoutFlat(c), washoutRules[1], 1)
	if err != nil || !r.Halted || len(r.Hard) != 1 || len(r.Peak) != 1 || r.Sides[1] != 2 || marks[57].Cmp(money.Int(425)) >= 0 || marks[58] != r.Final || r.Final.Cmp(money.Int(425)) <= 0 {
		t.Fatal(r, err)
	}
	btc[58].open = one
	if _, _, err := washoutPath(c, washoutFlat(c), washoutRules[1], 1); err == nil {
		t.Fatal("stranded dust")
	}
	// A 33% exit loss leaves the account above $425 but the sleeve
	// cannot afford a second $150 gross ticket including fees.
	btc[57].open, btc[58].open, btc[61].open = money.Int(100), money.Int(100), money.MustParse("67.1")
	_, r, err = washoutPath(c, washoutFlat(c), washoutRules[1], 1)
	if err != nil || r.Halted || r.Sides[1] != 2 || r.Final.Cmp(money.Int(425)) <= 0 {
		t.Fatal(r, err)
	}
	c = washoutFixture(t)
	c.rows["ETH/USD"][len(c.rows["ETH/USD"])-3].close = money.Int(90)
	_, r, err = washoutPath(c, washoutFlat(c), washoutRules[3], 1)
	if err != nil || r.Sides[1] != 2 || r.Final.Cmp(money.Int(500)) >= 0 {
		t.Fatal("terminal sale", r, err)
	}
}

func TestWashoutExactCorrelation(t *testing.T) {
	t.Parallel()
	var x, y []money.Decimal
	for i, k := range []int64{7, 18, 5, 1, 1} {
		a := money.Int(0)
		if i == 0 {
			a = one
		}
		b := money.Int(k).Quo(money.Int(3))
		x = append(x, a, money.Int(0).Sub(a))
		y = append(y, b, money.Int(0).Sub(b))
	}
	// 7/sqrt(49+324+25+1+1) is exactly 0.35.
	if d, pass := washoutPearson(x, y); pass || d == nil || *d != "0.350000000" {
		t.Fatal(d, pass)
	}
	y[0] = y[0].Sub(money.MustParse("0.0000000000000000000001"))
	if _, pass := washoutPearson(x, y); !pass {
		t.Fatal("threshold rounded before comparison")
	}
	x[0], x[1] = x[1], x[0]
	if d, pass := washoutPearson(x, y); !pass || d == nil || (*d)[0] != '-' {
		t.Fatal("negative correlation")
	}
	if w := washoutCorrelation(x, x); w.Pass || *w.Pearson != "1.000000000" || *w.Spearman != "1.000000000" {
		t.Fatal(w)
	}
	if w := washoutCorrelation(x[2:], y[2:]); w.Pass || w.Pearson != nil || w.Spearman != nil {
		t.Fatal(w)
	}
	if w := washoutCorrelation(nil, nil); w.Pass || w.Pearson != nil || w.Spearman != nil {
		t.Fatal(w)
	}
	marks := []money.Decimal{money.Int(490), money.Int(495), money.Int(500), money.Int(520), money.Int(519)}
	if !slices.Equal(belowPeak(marks), []int{0, 1, 4}) {
		t.Fatal("recovery or initial loss")
	}
	if !slices.Equal(washoutRanks([]money.Decimal{one, one, money.Int(0)}), []money.Decimal{money.Int(5), money.Int(5), money.Int(2)}) {
		t.Fatal("midranks")
	}
}

func TestWashoutMatchedLead(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	j := slices.Index(e.Sessions, int64(start+day))
	e.Bars["QQQ"][j-1][1] = "115"
	e.Bars["GLD"][j+1][1] = "110"
	e.Bars["GLD"][j+3][0] = "107"
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	frozen := planDefense(ep, e.Sessions, cappedCore)
	if !frozen.days[j].veto {
		t.Fatal("veto control")
	}
	policy := pathPolicy{window: 20, gate: btcSignedGate(cp.rows["BTC/USD"]), defense: &frozen}
	winners := make([]string, len(e.Sessions))
	for _, k := range ep.index {
		winners[k] = lowVolWinner(ep, k)
	}
	report := WashoutReport{Dispositions: map[string]string{}}
	if err := report.compareWashout(ep, cp, corePlan(winners, ep.rows["SPY"], 200, true), "synthetic"); err != nil {
		t.Fatal(err)
	}
	if len(report.Comparisons) != 3 {
		t.Fatal("stress count")
	}
	for i, row := range report.Comparisons {
		marks, r, err := policy.path(ep, cp, frozen.symbols, nil, "invvol", EnforceBreaker, int64(i+1))
		if err != nil || r.Sides != [2]int{2, 2} || row.Lead.MaxDD != r.MaxDD || row.Lead.Final != r.Final ||
			!slices.Equal(row.Lead.Returns, washoutSummary(marks, r).Returns) {
			t.Fatal(i, r, err)
		}
	}
}
