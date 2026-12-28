package barbell500

import (
	"maps"
	"slices"
	"testing"

	"gelt/internal/money"
)

// Replay an invented, fully settled path through all three implementations.
// No exported market files or saved replay results participate in this test.
func TestQualifyCappedCoreParity(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	j := slices.Index(e.Sessions, int64(start+65*day))
	// One equity signal at SPY equality, then a valid trade. The prior
	// profitable ETH round trip would make the unclamped ETF budget $300.
	e.Bars["QQQ"][j-1][1] = "110"
	e.Bars["QQQ"][j+1][1], e.Bars["SPY"][j+1][1] = "111", "101"
	e.Bars["QQQ"][j+3][0] = "105"
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := slices.BinarySearch(e.Sessions, int64(start))
	w, err := qualifyCappedCoreWindow("synthetic", false, ep, cp, start, end, e.Sessions[first:])
	if err != nil {
		t.Fatal(err)
	}

	winners := make([]string, len(e.Sessions))
	for i := first; i < len(winners); i++ {
		winners[i] = coreWinner(ep, i, 120)
	}
	plan := corePlan(winners, ep.rows["SPY"], 200, true)
	study := coreStudy{
		e: ep, sessions: e.Sessions, venues: map[string]panel{"synthetic": cp},
		gates: map[string]map[int][]bool{"synthetic": {28: signedWindowGate(cp.rows["BTC/USD"], 28)}},
	}
	center, err := study.compare(plan, bearStress{}, 28, cappedCore)
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range w.Runs {
		want := center.Venues["synthetic"].Tiers[i]
		diff := got.Final.Sub(want.Final)
		if !diff.IsZero() || got.Stress != int64(i+1) || got.Net != want.Net || got.MaxDD != want.MaxDD ||
			got.Fees != want.Fees || got.Sides != want.Sides || got.Sides != [2]int{2, 2} || got.Switches != want.Switches ||
			got.Dust != want.Dust || got.Halted || want.Halted || !slices.Equal(got.Hard, want.Hard) ||
			!slices.Equal(got.Peak, want.Peak) || !maps.Equal(got.Flattened, want.Flattened) {
			t.Fatal("ablation center mismatch", got, want)
		}
		// Independent fee calculation proves the $225 clamp binds even
		// after a profitable exit has made extra cash available.
		bps := money.Int(5 * got.Stress)
		fee := money.Int(225).Mul(money.MustParse("2.05")).Mul(bps).Quo(money.Int(10000).Add(bps))
		if got.Fees[0] != fee {
			t.Fatal("uncapped or incorrect ETF trade", got.Fees[0], fee)
		}
		t.Logf("ablation %dx final delta %s, fees and drawdown exact", got.Stress, diff.Fixed(6))
	}
	f, err := SimulateForwardCappedCore(forward120dFixture(t, e), c, true)
	r := w.Runs[0]
	if err != nil || f.ETFHeld != "" || f.CryptoHeld != "" || f.Reserve != money.Int(50) ||
		f.Equity != r.Final || f.MaxDDPct != r.MaxDD.Mul(money.Int(100)) || f.BreakerTrips != 0 {
		t.Fatal("forward mismatch", f, r, err)
	}
	t.Logf("forward 1x final delta %s", r.Final.Sub(f.Equity).Fixed(6))
}

func TestQualifyCappedCoreVeto(t *testing.T) {
	t.Parallel()
	for _, symbol := range []string{"QQQ", "SMH", "XLE", "GLD", "TLT"} {
		e, c := qualificationFixture(false), qualificationFixture(true)
		j := slices.Index(e.Sessions, strictStart)
		e.Bars[symbol][j-1][1] = "110"
		// The current close cannot rescue an equity veto. A lower-ranked
		// metal cannot substitute when the selected equity fails either.
		e.Bars["SPY"][j][1] = "200"
		exempt := symbol == "GLD" || symbol == "TLT"
		if !exempt {
			e.Bars["GLD"][j-2][1], e.Bars["GLD"][j-1][1] = "80", "101"
		}
		ep, err := parseRows(e, false)
		if err != nil || lowVolWinner(ep, j) != symbol {
			t.Fatal("fixture ranking", symbol, err)
		}
		cp, err := parseRows(c, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, closePrice := range []int64{99, 100, 101} {
			ep.rows["SPY"][j-1].close = money.Int(closePrice)
			w, err := qualifyCappedCoreWindow("synthetic", false, ep, cp, strictStart, strictStart+2*day, e.Sessions[j:j+2])
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range w.Runs {
				traded := exempt || closePrice > 100
				if (r.Sides[0] == 2) != traded || (r.Final.Cmp(money.Int(500)) < 0) != traded {
					t.Fatal("SPY gate", symbol, closePrice, r)
				}
			}
		}
	}
}

func TestQualifyCappedCoreSettlement(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	i := slices.Index(e.Sessions, strictStart)
	j := slices.Index(c.Sessions, strictStart)
	// The final overlap ETF open must sell even though the signal stays
	// positive. Crypto can still enter there and sell the following day.
	e.Bars["GLD"][i-3][1], e.Bars["GLD"][i-2][1], e.Bars["GLD"][i-1][0] = "110", "111", "120"
	c.Bars["BTC/USD"][j-3][1], c.Bars["BTC/USD"][j-2][1] = "101", "102"
	c.Bars["ETH/USD"][j-3][1], c.Bars["ETH/USD"][j-2][1], c.Bars["ETH/USD"][j-1][0] = "105", "140", "110"
	// Strict starts afresh. A volatile winning breakout fails VolCap,
	// with no substitution for a quiet BTC runner-up.
	c.Bars["BTC/USD"][j-1][1], c.Bars["ETH/USD"][j-1][1] = "103", "160"
	q, err := QualifyCappedCore(e, c)
	if err != nil || q.Windows[0].Independent || !q.Windows[1].Independent ||
		q.Windows[0].Start.Unix() != overlapStart || q.Windows[0].End.Unix() != strictStart ||
		q.Windows[1].Start.Unix() != strictStart || q.Windows[1].End.Unix() != decemberFirst+day ||
		q.Gates.Passed || q.Gates.PositiveNet2x {
		t.Fatal(q, err)
	}
	for tier, r := range q.Windows[0].Runs {
		proceeds := func(price, bps int64) money.Decimal {
			cost := bps * int64(tier+1)
			return money.Int(225 * price * (10000 - cost)).Quo(money.Int(100 * (10000 + cost)))
		}
		want := money.Int(50).Add(proceeds(120, 5)).Add(proceeds(110, 25))
		strict := q.Windows[1].Runs[tier]
		if r.Final != want || r.Sides != [2]int{2, 2} || strict.Final != money.Int(500) ||
			strict.Sides != [2]int{} || strict.Halted || !strict.MaxDD.IsZero() {
			t.Fatal("terminal opens or carried positions", r, strict)
		}
	}
	e.Bars["GLD"][i-1][0] = "1"
	if _, err := QualifyCappedCore(e, c); err == nil {
		t.Fatal("unsettled terminal ETF holding")
	}
}

func TestQualifyCappedCoreBreaker(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	i := slices.Index(e.Sessions, strictStart)
	j := slices.Index(c.Sessions, strictStart)
	// Enter both sleeves on Friday. Saturday's combined breach latches
	// both books. Recovery can only liquidate at the next available open.
	e.Bars["TLT"][i+1][1], e.Bars["TLT"][i+2][1] = "105", "106"
	c.Bars["BTC/USD"][j+1][1], c.Bars["BTC/USD"][j+2][1] = "101", "102"
	c.Bars["BTC/USD"][j+3][0], c.Bars["BTC/USD"][j+4][0] = "50", "130"
	e.Bars["GLD"][i+8][1] = "120"
	q, err := QualifyCappedCore(e, c)
	if err != nil || q.Gates.Passed || q.Gates.NoTrips || q.Gates.DrawdownOK {
		t.Fatal(q, err)
	}
	for _, r := range q.Windows[1].Runs {
		if !r.Halted || !slices.Equal(r.Hard, []string{"2026-07-04"}) || !slices.Equal(r.Peak, r.Hard) ||
			r.Flattened["BTC/USD"] != "2026-07-05" || r.Flattened["TLT"] != "2026-07-06" ||
			r.Sides != [2]int{2, 2} || r.Final.Cmp(money.Int(500)) <= 0 {
			t.Fatal("halt, liquidation or re-entry", r)
		}
	}
}

func TestQualifyCappedCoreRefusals(t *testing.T) {
	t.Parallel()
	for _, corrupt := range []func(*Tape, *Tape){
		func(e, c *Tape) { e.Tier3Locked = false },
		func(e, c *Tape) { c.Route = "ROUTE_PAPER" },
		func(e, c *Tape) { c.Source = "coinbase" },
		func(e, c *Tape) { trimFixture(c, 1, len(c.Sessions)) },
		func(e, c *Tape) { removeSessions(c, 80, 81) },
		func(e, c *Tape) { delete(e.Bars, "SPY") },
		func(e, c *Tape) { c.Bars["BTC/USD"][12][0] = "0" },
	} {
		e, c := qualificationFixture(false), qualificationFixture(true)
		corrupt(&e, &c)
		if _, err := QualifyCappedCore(e, c); err == nil {
			t.Fatal("invalid evidence accepted")
		}
	}
}

func TestQualifyCappedCoreTerminalCrypto(t *testing.T) {
	t.Parallel()
	e, c := qualificationFixture(false), qualificationFixture(true)
	j := slices.Index(c.Sessions, decemberFirst)
	c.Bars["BTC/USD"][j-2][1], c.Bars["BTC/USD"][j-1][1] = "101", "102"
	c.Bars["ETH/USD"][j-2][1], c.Bars["ETH/USD"][j-1][1] = "105", "106"
	c.Bars["ETH/USD"][j][0] = "110"
	q, err := QualifyCappedCore(e, c)
	if err != nil || !q.Gates.Passed || q.Windows[1].Runs[0].Sides != [2]int{0, 2} {
		t.Fatal(q, err)
	}
	c.Bars["ETH/USD"][j][0] = "1"
	if _, err := QualifyCappedCore(e, c); err == nil {
		t.Fatal("unsettled terminal crypto holding")
	}
}

func TestQualifyCappedCoreBlockedExit(t *testing.T) {
	t.Parallel()
	// D+1 closes the signed gate. ETH is worth less than $10 at that
	// open, but GLD masks the loss and ETH would recover on D+2.
	setPrices := func(e, c Tape, d int64) {
		i, j := slices.Index(e.Sessions, d), slices.Index(c.Sessions, d)
		gld, btc, eth := e.Bars["GLD"], c.Bars["BTC/USD"], c.Bars["ETH/USD"]
		gld[i-1][1], gld[i][1], gld[i+1][0], gld[i+2][0] = "110", "111", "200", "200"
		btc[j-2][1], btc[j-1][1], btc[j][1] = "101", "102", "90"
		eth[j-2][1], eth[j-1][1], eth[j+1][0] = "105", "107", "1"
	}
	e, c := synthetic(false), synthetic(true)
	for _, tape := range []Tape{e, c} {
		for _, series := range tape.Bars {
			for _, row := range series {
				row[0], row[1] = "100", "100"
			}
		}
	}
	setPrices(e, c, start+65*day)
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	winners := make([]string, len(e.Sessions))
	for i, ts := range e.Sessions {
		if ts >= start {
			winners[i] = coreWinner(ep, i, 120)
		}
	}
	study := coreStudy{
		e: ep, sessions: e.Sessions, venues: map[string]panel{"synthetic": cp},
		gates: map[string]map[int][]bool{"synthetic": {28: signedWindowGate(cp.rows["BTC/USD"], 28)}},
	}
	if _, err := study.compare(corePlan(winners, ep.rows["SPY"], 200, true), bearStress{}, 28, cappedCore); err != errInvalid {
		t.Fatal("expected the frozen ablation to reject the blocked exit", err)
	}
	first, _ := slices.BinarySearch(e.Sessions, int64(start))
	if w, err := qualifyCappedCoreWindow("synthetic", true, ep, cp, start, end, e.Sessions[first:]); err != errInvalid {
		t.Errorf("blocked exit differed from ablation: gates=%+v err=%v", strictGates(w.Runs), err)
	}
	e, c = qualificationFixture(false), qualificationFixture(true)
	setPrices(e, c, strictStart)
	if q, err := QualifyCappedCore(e, c); err != errInvalid {
		t.Fatalf("blocked strict exit: gates=%+v err=%v", q.Gates, err)
	}
}
