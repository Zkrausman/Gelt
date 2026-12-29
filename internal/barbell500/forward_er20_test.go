package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

// Trace the historical executor independently of the forward account.
// Both sleeves are flat before settlement. Reconcile the entire path to
// the actual Batch 45 run, including the sum of the unrounded daily marks.
func TestForwardER20Batch45Parity(t *testing.T) {
	t.Parallel()
	for _, shock := range []string{"none", "opening", "fees"} {
		e, c := conjunctionFixture()
		j := slices.Index(e.Sessions, int64(start+day))
		// Monday fails ER, Tuesday clears equality, Wednesday retains
		// GLD below threshold, Thursday rotates to TLT.
		gld := e.Bars["GLD"]
		gld[j-2][1], gld[j-1][1], gld[j][1], gld[j+1][1] = "90", "104", "105", "103"
		e.Bars["TLT"][j+2][1] = "110"
		gld[j+3][0] = map[string]string{"none": "105", "opening": "60", "fees": "66.75"}[shock]
		// After the ETH round trip, the control has nonzero volatility.
		k := slices.Index(e.Sessions, int64(start+65*day))
		e.Bars["QQQ"][k-1][1], e.Bars["SPY"][k-1][1] = "110", "101"
		e.Bars["QQQ"][k+1][0] = "105"
		ep, cp, err := skewPanels(e, c, EnforceBreaker)
		if err != nil {
			t.Fatal(err)
		}
		plan := planDefense(ep, e.Sessions, cappedCore)
		m := overlayMarket{e: ep, c: cp, first: -1, dates: c.Sessions[:105],
			policy: pathPolicy{defense: &plan, window: 20, gate: btcSignedGate(cp.rows["BTC/USD"])}}
		rule := efficiencyRules[1]
		if rule.ID != "er20_020" || rule.Minimum != money.MustParse("0.20") {
			t.Fatal(rule)
		}
		want, err := rule.replay(m, 1)
		if err != nil || want.vetoes != 1 || want.audit.Halted != (shock != "none") {
			t.Fatal(shock, want.vetoes, want.audit, err)
		}
		if shock == "none" && (want.rotations != 1 || want.lead[1].sides != 2 || want.lead[0].sides != 6) {
			t.Fatal("inactive fixture", want.rotations, want.lead[0].sides, want.lead[1].sides)
		}
		if shock == "fees" && want.audit.Final.Cmp(money.Int(425)) <= 0 {
			t.Fatal("expected aborted rotation to finish above the hard boundary")
		}
		macro := forward120dFixture(t, e)
		f, marks, episodes, err := SimulateForwardER20WithEpisodes(macro, prefix120d(c, len(m.dates)), true)
		if err != nil || len(marks) != len(m.dates) || f.Equity != want.audit.Final ||
			f.MaxDDPct != want.audit.MaxDD.Mul(money.Int(100)) || f.Reserve != money.Int(50) ||
			(f.State == "breaker_halted") != want.audit.Halted || (f.BreakerTrips == 1) != want.audit.Halted ||
			f.ETFHeld != "" || f.CryptoHeld != "" {
			t.Fatal(shock, f, want.audit, err)
		}
		history := newOverlay(m, overlayAllocations[0], 1)
		var sum money.Decimal
		for n, ts := range m.dates {
			idx, open := ep.index[ts]
			if !open {
				idx = -1
			} else if !history.audit.Halted && n < len(m.dates)-1 {
				plan.symbols[idx], _ = rule.target(ep, idx, history.lead[0].held, plan.symbols[idx])
			}
			if err := weeklyOpen(history, m, n, idx, n); err != nil || marks[n] != history.audit.Final {
				t.Fatal(shock, n, marks[n], history.audit.Final, err)
			}
			sum = sum.Add(marks[n])
		}
		recomputed, err := ComputeDrawdownEpisodes(m.dates, marks)
		if err != nil || len(episodes) == 0 || !slices.Equal(episodes, recomputed) || sum != want.equitySum {
			t.Fatal(shock, episodes, sum, want.equitySum, err)
		}
	}
}

func TestForwardER20EntryRotationAndHold(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	j := slices.Index(e.Sessions, int64(start+day))
	gld, tlt := e.Bars["GLD"], e.Bars["TLT"]
	gld[j-2][1], gld[j-1][1], gld[j][1], gld[j+1][1] = "90", "104.999999999999999999", "105", "103"
	// At Thursday's open both gains are positive. TLT wins but its ER
	// misses. The old GLD must exit and the new candidate must wait.
	gld[j+2][1] = "101"
	tlt[j+1][1], tlt[j+2][1], tlt[j+3][1] = "90", "104", "105"
	macro := forward120dFixture(t, e)
	for _, inverse := range []bool{false, true} {
		for i, held := range []string{"", "", "GLD", "GLD", "", "TLT", "TLT", "TLT", ""} {
			f, err := SimulateForwardER20(macro, prefix120d(c, i+1), inverse)
			if err != nil || f.ETFHeld != held || f.State != "active" || f.BarsProcessed != i+1 ||
				f.AsOf != time.Unix(c.Sessions[i]+day, 0).UTC() || f.ETFCap != capUSD || f.CryptoCap != capUSD ||
				f.ETFBarsProcessed != j+min(i, 5)+max(0, i-7) {
				t.Fatal(inverse, i, held, f, err)
			}
			if i == 1 && f.Equity != money.Int(500) {
				t.Fatal("veto charged fees", f)
			}
		}
	}
	control, err := SimulateForwardCappedCore(macro, prefix120d(c, 2), true)
	if err != nil || control.ETFHeld != "GLD" {
		t.Fatal("fixture must distinguish the existing book", control, err)
	}
}

func TestForwardER20DefenseAndTiming(t *testing.T) {
	t.Parallel()
	for _, symbol := range []string{"QQQ", "SMH", "XLE", "GLD", "TLT"} {
		e, c := signedFixture()
		j := slices.Index(e.Sessions, int64(start+day))
		e.Bars[symbol][j-1][1], e.Bars[symbol][j][1] = "110", "111"
		e.Bars["SPY"][j-1][1] = "101"
		macro := forward120dFixture(t, e)
		entry, err := SimulateForwardER20(macro, prefix120d(c, 2), true)
		if err != nil || entry.ETFHeld != symbol {
			t.Fatal(symbol, entry, err)
		}
		next, err := SimulateForwardER20(macro, prefix120d(c, 3), true)
		exempt := symbol == "GLD" || symbol == "TLT"
		if err != nil || (next.ETFHeld == symbol) != exempt {
			t.Fatal("immediate defense", symbol, next, err)
		}
		macro.Bars[symbol][j].Close, macro.Bars["SPY"][j].Close = one, money.Int(200)
		if same, err := SimulateForwardER20(macro, prefix120d(c, 2), true); err != nil || same != entry {
			t.Fatal("current close changed entry", symbol, same, err)
		}
		macro.Bars["SPY"][j-1].Close = money.Int(100)
		if same, err := SimulateForwardER20(macro, prefix120d(c, 2), true); err != nil || (same.ETFHeld == symbol) != exempt {
			t.Fatal("SPY equality", symbol, same, err)
		}
	}
}

func TestForwardER20Latch(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		high, equity int64
		halt         bool
	}{
		{500, 426, false}, {500, 425, true}, {600, 511, false}, {600, 510, true},
	} {
		b := newConjunction(ep, cp, 1, false)
		b.audit.high = money.Int(tc.high)
		b.books[1].cash = money.Int(tc.equity - 275)
		if err := b.advanceER20(c.Sessions[1], [2]int{-1, 1}, false); err != nil || b.audit.Halted != tc.halt || b.audit.Final != money.Int(tc.equity) {
			t.Fatal(tc, b.audit, err)
		}
	}
	c.Bars["ETH/USD"][58][0] = "1"
	macro := forward120dFixture(t, e)
	for _, inverse := range []bool{false, true} {
		blocked, err := SimulateForwardER20(macro, prefix120d(c, 59), inverse)
		if err != nil || blocked.CryptoHeld != "ETH/USD" || blocked.BreakerTrips != 1 || blocked.State != "breaker_halted" {
			t.Fatal(blocked, err)
		}
		flat, err := SimulateForwardER20(macro, prefix120d(c, 61), inverse)
		if err != nil || flat.CryptoHeld != "" || flat.BreakerTrips != 1 || flat.State != "breaker_halted" || flat.Equity.Cmp(money.Int(425)) <= 0 {
			t.Fatal(flat, err)
		}
	}
}

func TestForwardER20RefusesInvalidEvidence(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	macro := forward120dFixture(t, e)
	for _, change := range []func(*ForwardETF, *Tape){
		func(e *ForwardETF, _ *Tape) { e.Tier3Locked = false },
		func(e *ForwardETF, _ *Tape) { e.Route = "other" },
		func(e *ForwardETF, _ *Tape) { e.Sessions = e.Sessions[1:] },
		func(_ *ForwardETF, c *Tape) { c.Sessions = nil },
		func(_ *ForwardETF, c *Tape) { c.Source = "other" },
		func(_ *ForwardETF, c *Tape) { c.Tier3Locked = false },
		func(_ *ForwardETF, c *Tape) { c.Sessions = slices.Clone(c.Sessions); c.Sessions[2] += day },
	} {
		input, crypto := macro, prefix120d(c, 4)
		change(&input, &crypto)
		if f, m, d, err := SimulateForwardER20WithEpisodes(input, crypto, true); err == nil || f != (Forward{}) || m != nil || d != nil {
			t.Fatal(f, m, d, err)
		}
	}
}

// Start on the first ETF session instead of the preceding Sunday. A
// complete pre-roll makes that first open eligible even with no crypto past.
func TestForwardER20FirstOpen(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	j := slices.Index(e.Sessions, int64(start+day))
	for i := 0; i <= 120; i++ {
		e.Bars["GLD"][j-121+i][1] = money.Int(int64(100 + i)).String()
	}
	e.Bars["GLD"][j][0], e.Bars["GLD"][j+1][0] = "220", "242"
	c.Sessions = c.Sessions[1:4]
	for symbol, rows := range c.Bars {
		c.Bars[symbol] = rows[1:4]
	}
	ep, err := parse(e, false)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := parseRows(c, true)
	if err != nil {
		t.Fatal(err)
	}
	cp.volCap = true
	plan := planDefense(ep, e.Sessions, cappedCore)
	m := overlayMarket{e: ep, c: cp, first: -1, dates: c.Sessions, policy: pathPolicy{defense: &plan, window: 20, gate: btcSignedGate(cp.rows["BTC/USD"])}}
	want, err := efficiencyRules[1].replay(m, 1)
	if err != nil || want.lead[0].sides != 2 || want.audit.Final.Cmp(money.Int(520)) <= 0 {
		t.Fatal(want.audit, err)
	}
	macro := forward120dFixture(t, e)
	for _, inverse := range []bool{false, true} {
		f, marks, episodes, err := SimulateForwardER20WithEpisodes(macro, c, inverse)
		if err != nil || f.Equity != want.audit.Final || f.MaxDDPct != want.audit.MaxDD.Mul(money.Int(100)) ||
			len(marks) != 3 || marks[0].Add(marks[1]).Add(marks[2]) != want.equitySum {
			t.Fatal("missed first open", f, marks, want.audit, err)
		}
		first, err := SimulateForwardER20(macro, prefix120d(c, 1), inverse)
		if err != nil || first.ETFHeld != "GLD" || first.Equity != marks[0] || len(episodes) != 1 || !episodes[0].Recovered ||
			episodes[0].PeakEquity != money.Int(500) || episodes[0].TroughEquity != first.Equity ||
			episodes[0].PeakDate != episodes[0].TroughDate || episodes[0].PeakToTroughSessions != 0 || episodes[0].DurationSessions != 1 {
			t.Fatal(first, episodes, err)
		}
	}
}
