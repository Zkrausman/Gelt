//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestCryptoDeadbandBoundaries(t *testing.T) {
	t.Parallel()
	old := &sleeve{held: "BTC/USD", units: money.Int(4)}
	for _, tc := range []struct {
		size        string
		deferResize bool
	}{
		{"3", false}, {"3.0000000000000000001", true}, {"4", false},
		{"4.9999999999999999999", true}, {"5", false},
	} {
		next := &sleeve{held: old.held, units: money.MustParse(tc.size)}
		if quarterBand.deferTrade(0, old, next, old.held) != tc.deferResize {
			t.Fatal(tc)
		}
	}
	other := &sleeve{held: "ETH/USD", units: old.units}
	if quarterBand.deferTrade(0, old, other, other.held) {
		t.Fatal("replacement disposes of the entire incumbent")
	}
	for rule, age := range map[turnoverRule]int64{holdFive: 5 * day, holdTen: 10 * day} {
		if !rule.deferTrade(age-1, old, other, other.held) || rule.deferTrade(age, old, other, other.held) ||
			rule.deferTrade(0, &sleeve{}, old, old.held) || rule.deferTrade(0, old, &sleeve{}, "") {
			t.Fatal(rule)
		}
	}
}

func turnoverFixture() overlayMarket {
	rows := make([]bar, 60)
	dates := make([]int64, len(rows))
	for k := range rows {
		rows[k].open, rows[k].close = money.Int(100), money.Int(100)
		dates[k] = start + int64(k)*day
	}
	return overlayMarket{dates: dates, first: -1, c: panel{spot: true, rows: map[string][]bar{"BTC/USD": rows}},
		policy: pathPolicy{window: 20, defense: &defensePlan{variant: cappedCore, symbols: []string{"", "GLD"}}}}
}

func TestCryptoDeadbandFundedResize(t *testing.T) {
	t.Parallel()
	m := turnoverFixture()
	for _, tc := range []struct {
		rule        turnoverRule
		days, limit int64
		blocked     bool
	}{
		{holdFive, 4, 225, true}, {holdFive, 5, 225, false},
		{holdTen, 9, 225, true}, {holdTen, 10, 225, false},
		{quarterBand, 1, 240, true}, {quarterBand, 1, 225, false},
		{turnoverControl, 1, 240, false},
	} {
		a := newTurnover(m, 1)
		a.acquired = start
		b := a.lead[1]
		b.held, b.units, b.cash = "BTC/USD", money.Int(3), money.Int(0)
		a.limits = invLimits{money.Int(450 - tc.limit), money.Int(tc.limit)}
		books, blocked, err := a.projectSpot(tc.rule, start+tc.days*day, [2]int{-1, int(tc.days)}, [2]string{"", b.held}, true)
		if err != nil || blocked != tc.blocked || b.sides != 0 || books[1].band != money.Int(50) {
			t.Fatal(tc, blocked, err)
		}
		want := tc.limit
		if blocked {
			want = 300
		}
		if books[1].units.Mul(money.Int(100)) != money.Int(want) ||
			books[1].fees != money.Int(300-want).Quo(money.Int(400)) {
			t.Fatal(tc, books[1].fees, books[1].units)
		}
	}
}

func TestCryptoDeadbandExits(t *testing.T) {
	t.Parallel()
	const i = 57
	for _, rule := range []turnoverRule{turnoverControl, holdFive, holdTen, quarterBand} {
		for _, reason := range []string{"hard", "peak", "gate", "breakout", "terminal", "hold"} {
			m := turnoverFixture()
			a := newTurnover(m, 1)
			a.acquired = m.dates[i-1]
			b := a.lead[1]
			b.held, b.units, b.cash, b.entered = "BTC/USD", money.Int(2), money.Int(0), i-1
			switch reason {
			case "hard":
				b.units = money.MustParse("1.5")
			case "peak":
				a.audit.high = money.Int(560)
			case "gate":
				m.policy.gate = make([]bool, len(m.dates))
			case "breakout":
				m.c.rows[b.held][i-1].close = money.Int(99)
			case "terminal":
				m.dates = m.dates[:i+1]
			}
			gross := b.units.Mul(money.Int(100))
			err := a.spotOpen(m, i, rule)
			b = a.lead[1]
			if err != nil || a.blocked != 0 || a.audit.Halted != (reason == "hard" || reason == "peak") ||
				(b.held != "") != (reason == "hold") || reason != "hold" && (b.sides != 1 || b.fees != gross.Quo(money.Int(400))) {
				t.Fatal(rule, reason, err, a.audit.Halted, b.held, b.fees)
			}
		}
		// The proposed ETF entry alone would push $425.10 below the
		// threshold. Discard it and keep the latch even after recovery.
		m := turnoverFixture()
		m.e = panel{index: map[int64]int{m.dates[i]: 1, m.dates[i+1]: 2}, rows: map[string][]bar{"GLD": m.c.rows["BTC/USD"]}}
		a := newTurnover(m, 1)
		a.lead[1].cash = money.MustParse("150.10")
		if err := a.spotOpen(m, i, rule); err != nil || !a.audit.Halted || a.lead[0].sides != 0 || a.audit.Final != money.MustParse("425.10") {
			t.Fatal(rule, err, a.audit.Final)
		}
		if err := a.spotOpen(m, i+1, rule); err != nil || !a.audit.Halted || a.lead[0].sides != 0 {
			t.Fatal("reentry", rule, err)
		}
	}
}

func TestCryptoDeadbandScreen(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	tapes := [3]Tape{etf, crypto, crypto}
	for k, tape := range tapes {
		for _, ts := range []int64{end, end + day} {
			bad := tapes
			bad[k].Sessions = slices.Clone(tape.Sessions)
			bad[k].Sessions[len(tape.Sessions)-1] = ts
			if out, err := turnoverScreen(bad, nil); err != errCutoff || len(out.Rows) != 0 {
				t.Fatal(k, err)
			}
		}
		bad := tapes
		bad[k].Tier3Locked = false
		if _, err := turnoverScreen(bad, nil); err == nil {
			t.Fatal("unlocked tape", k)
		}
	}
	r, err := turnoverScreen(tapes, nil)
	if err != nil || !r.Synthetic || !r.Locked || !r.EnforceBreaker || r.Holdout || r.Route != Route ||
		r.Status != "NOT_QUALIFIED" || r.Width != 4 || len(r.Rows) != 24 || len(r.Concordance) != 9 || len(r.Bear) != 3 || r.BearCrypto != "UNAVAILABLE" {
		t.Fatal("incomplete or unsafe report", err)
	}
	for k, row := range r.Bear {
		if row.Stress != int64(k+1) || row.Venue != "etf_only" || row.ID != turnoverControl || row.Metrics.Sides != 0 || row.Metrics.Fees != "0" {
			t.Fatal(k, row)
		}
	}
	for k, row := range r.Rows {
		if row.ID != []turnoverRule{turnoverControl, holdFive, holdTen, quarterBand}[k%4] || row.Stress != int64(k/4%3+1) ||
			row.Venue != []string{"coinbase", "alpaca"}[k/12] || row.Delta.Net != "0" || row.Delta.TotalFees != "0" ||
			row.Metrics.Sides < 2 || row.Metrics.Fees == "0" || row.Delta.Sides != 0 {
			t.Fatal(k, row)
		}
	}
	for _, p := range r.Concordance {
		if !p.Net || !p.DD || p.ID == string(turnoverControl) {
			t.Fatal(p)
		}
	}
}

func TestCryptoDeadbandWeekendLiquidationParity(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	// The gate exits ETH on Saturday at a loss that trips the breaker.
	// GLD cannot flatten until Monday. Both controls execute the same
	// trades on the same dates, including the post-latch liquidation.
	for i := 56; i <= 60; i++ {
		c.Bars["BTC/USD"][i][1] = "102"
	}
	c.Bars["ETH/USD"][58][0] = "100"
	c.Bars["ETH/USD"][62][0] = "50"
	friday := slices.Index(e.Sessions, int64(start+61*day))
	e.Bars["GLD"][friday-1][1] = "110"
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(ep, e.Sessions, cappedCore)
	base, err := plan.combined(ep, cp, "invvol")
	if err != nil || base.Tiers[0].Flattened["GLD"] != "2023-05-08" {
		t.Fatal("fixture did not force Monday exit", err, base.Tiers[0].Flattened)
	}
	r, err := turnoverScreen([3]Tape{e, c, c}, nil)
	if err != nil || len(r.Rows) != 24 {
		t.Fatal("matching breaker path refused", err)
	}
	for _, row := range r.Rows {
		if row.Metrics.Trips != 1 || row.Metrics.Switches != 2 || row.Delta.Net != "0" {
			t.Fatal("missed latch or reentry", row)
		}
	}
}
