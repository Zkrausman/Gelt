package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestForwardCappedCoreParity(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	// No signals during warmup or after the two round trips. The first
	// equity breakout is vetoed at equality, the second follows a SPY rise.
	j := slices.Index(e.Sessions, int64(start+65*day))
	if j < 200 || c.Sessions[len(c.Sessions)-1] >= 1757548800 {
		t.Fatal("invalid synthetic calendar")
	}
	e.Bars["QQQ"][j-1][1] = "110"
	e.Bars["QQQ"][j+1][1], e.Bars["SPY"][j+1][1] = "111", "101"
	e.Bars["QQQ"][j+3][0] = "105"
	macro := forward120dFixture(t, e)
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(ep, e.Sessions, cappedCore)
	p := pathPolicy{window: 20, gate: btcSignedGate(cp.rows["BTC/USD"]), defense: &plan}
	for _, allocator := range []string{"invvol", "fixed_25bp"} {
		inverse := allocator == "invvol"
		history, err := defenseReplay(cappedCore, allocator)(e, c, EnforceBreaker)
		if err != nil || len(history.Runs) != 3 {
			t.Fatal(err)
		}
		want := history.Runs[0]
		// Extract the frozen path's intermediate marks too. Terminal
		// settlement is inert because both sleeves have already exited.
		path, run, err := p.path(ep, cp, plan.symbols, nil, allocator, EnforceBreaker, 1)
		if err != nil || run.Final != want.Final || want.Stress != 1 || want.Halted || want.Sides != [2]int{2, 2} {
			t.Fatal(allocator, want, err)
		}
		prefix := prefix120d(c, 105)
		f, marks, episodes, err := SimulateForwardCappedCoreWithEpisodes(macro, prefix, inverse)
		if err != nil || !slices.Equal(marks, path[:105]) || f.Equity != want.Final ||
			f.MaxDDPct != want.MaxDD.Mul(money.Int(100)) || f.State != "active" || f.BreakerTrips != 0 ||
			f.ETFHeld != "" || f.CryptoHeld != "" || f.Reserve != money.Int(50) {
			t.Fatal(allocator, f, want, err)
		}
		gross := capUSD.Quo(money.MustParse("1.0025"))
		recomputed, err := ComputeDrawdownEpisodes(prefix.Sessions, marks)
		if err != nil || !slices.Equal(episodes, recomputed) || len(episodes) != 2 ||
			episodes[0].TroughEquity != money.Int(275).Add(gross) ||
			want.Fees[1] != gross.Mul(money.MustParse("2.10")).Mul(money.MustParse("0.0025")) {
			t.Fatal(episodes, err)
		}
		for _, i := range []int{54, 56, 57, 58, 59, 65, 67, 104} {
			got, err := SimulateForwardCappedCore(macro, prefix120d(c, i+1), inverse)
			if err != nil || got.Equity != marks[i] || got.ETFCap.Cmp(capUSD) > 0 ||
				(got.CryptoHeld == "ETH/USD") != (i == 56 || i == 57) ||
				(got.ETFHeld == "QQQ") != (i == 67) || i == 104 && got != f ||
				i == 59 && (got.ETFCap != capUSD || (got.CryptoCap == money.Int(150)) != inverse) {
				t.Fatal(allocator, i, got, err)
			}
		}
	}
}

func TestForwardCappedCoreVeto(t *testing.T) {
	t.Parallel()
	for _, symbol := range []string{"QQQ", "SMH", "XLE", "GLD", "TLT"} {
		e, c := signedFixture()
		j := slices.Index(e.Sessions, int64(start+65*day))
		e.Bars[symbol][j-1][1] = "110"
		e.Bars["SPY"][j][1] = "150"
		macro := forward120dFixture(t, e)
		prefix := prefix120d(c, 66)
		exempt := symbol == "GLD" || symbol == "TLT"
		before, err := SimulateForwardCappedCore(macro, prefix, true)
		if err != nil || (before.ETFHeld == symbol) != exempt || (before.Equity == money.Int(500)) == exempt {
			t.Fatal(symbol, before, err)
		}
		macro.Bars["SPY"][j].Close = one
		macro.Bars[symbol][j].Close = one
		prefix.Bars["BTC/USD"][65][1] = "500"
		if same, err := SimulateForwardCappedCore(macro, prefix, true); err != nil || same != before {
			t.Fatal("current close changed open", symbol, same, err)
		}
		macro.Bars["SPY"][j-1].Close = money.Int(101)
		if got, err := SimulateForwardCappedCore(macro, prefix, true); err != nil || got.ETFHeld != symbol {
			t.Fatal("prior close ignored", symbol, got, err)
		}
	}
}

func TestForwardCappedCoreBlockedExit(t *testing.T) {
	t.Parallel()
	e, c := forwardFixture734(t, time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC), 93)
	btc := c.Bars["BTC/USD"]
	for i := 89; i <= 91; i++ {
		btc[i][0] = "101"
	}
	btc[91][1], btc[92][0] = "1", "1"
	e.Bars["GLD"][130].Open = money.Int(200)
	f, err := SimulateForwardCappedCore(e, c, true)
	etf := capUSD.Quo(money.MustParse("1.0005")).Mul(money.Int(2))
	crypto := capUSD.Quo(money.MustParse("1.0025")).Quo(money.Int(100))
	if err != nil || f.State != "active" || f.CryptoHeld != "BTC/USD" || f.ETFHeld != "GLD" ||
		f.ETFCap != capUSD || f.CryptoCap != capUSD || f.Equity != money.Int(50).Add(etf).Add(crypto) {
		t.Fatal("blocked sale at high", f, err)
	}
	e.Bars["GLD"][130].Open = money.Int(100)
	for _, inverse := range []bool{false, true} {
		halted, err := SimulateForwardCappedCore(e, c, inverse)
		if err != nil || halted.State != "breaker_halted" || halted.BreakerTrips != 1 || halted.CryptoHeld != "BTC/USD" {
			t.Fatal(halted, err)
		}
	}
	c.Tier3Locked = false
	if f, m, d, err := SimulateForwardCappedCoreWithEpisodes(e, c, true); err == nil || f != (Forward{}) || m != nil || d != nil {
		t.Fatal("unlocked evidence")
	}
}

// The hard boundary is inclusive. A peak loss can also halt above $425.
// A recovery allows a blocked exit, never reactivation.
func TestForwardCappedCoreBreakerBoundaries(t *testing.T) {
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
		{500, 426, false}, {500, 425, true},
		{600, 511, false}, {600, 510, true},
	} {
		b := newConjunction(ep, cp, 1, false)
		b.audit.high = money.Int(tc.high)
		b.books[1].cash = money.Int(tc.equity - 275)
		if err := b.advanceCappedCore(c.Sessions[1], [2]int{-1, 1}, false); err != nil ||
			b.audit.Halted != tc.halt || b.audit.Final != money.Int(tc.equity) {
			t.Fatal(tc, b.audit, err)
		}
	}
	for _, inverse := range []bool{false, true} {
		c.Bars["ETH/USD"][58][0] = "1"
		blocked, err := SimulateForwardCappedCore(forward120dFixture(t, e), prefix120d(c, 59), inverse)
		if err != nil || blocked.CryptoHeld != "ETH/USD" || blocked.BreakerTrips != 1 {
			t.Fatal(blocked, err)
		}
		f, err := SimulateForwardCappedCore(forward120dFixture(t, e), prefix120d(c, 61), inverse)
		if err != nil || f.State != "breaker_halted" || f.BreakerTrips != 1 || f.CryptoHeld != "" ||
			f.Equity.Cmp(money.Int(425)) <= 0 {
			t.Fatal("failed to exit or lost latch", f, err)
		}
	}
}

// At a high the control would move to $150/$300. An independent ETF
// switch must still execute at the old budget if the crypto exit blocks.
func TestForwardCappedCoreGrossExitThreshold(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	const i = 65
	j := slices.Index(e.Sessions, c.Sessions[i])
	e.Bars["TLT"][j-1][1] = "110"
	e.Bars["GLD"][j][0] = "450"
	for _, tc := range []struct {
		gross  string
		limits invLimits
		held   string
		fee    money.Decimal
	}{
		{"9.99", invLimits{capUSD, capUSD}, "ETH/USD", money.Decimal{}},
		{"10", invLimits{money.Int(150), money.Int(300)}, "", money.MustParse("0.025")},
	} {
		c.Bars["ETH/USD"][i][0] = tc.gross
		ep, cp, err := skewPanels(e, c, EnforceBreaker)
		if err != nil {
			t.Fatal(err)
		}
		b := newConjunction(ep, cp, 1, true)
		b.audit.Final = b.audit.high
		left, right := b.books[0], b.books[1]
		left.held, left.units, left.cash = "GLD", one, money.Decimal{}
		right.held, right.units, right.cash = "ETH/USD", one, money.Decimal{}
		for range 21 {
			for k := range b.control.marks {
				b.control.marks[k] = append(b.control.marks[k], capUSD)
			}
		}
		b.control.marks[0][0] = money.Int(224)
		if err := b.advanceCappedCore(c.Sessions[i], [2]int{j, i}, true); err != nil {
			t.Fatal(err)
		}
		wantUnits := tc.limits[0].Quo(money.MustParse("1.0005")).Quo(money.Int(100))
		if b.control.limits != tc.limits || left.held != "TLT" || left.units != wantUnits ||
			right.held != tc.held || right.fees != tc.fee || b.audit.Halted {
			t.Fatal(tc.gross, b.control.limits, left.held, left.units, right.held, right.fees)
		}
	}
}

// The frozen replay starts on a Sunday with ETF pre-roll. Monday's
// LowVol trade must not wait for 55 daily crypto bars.
func TestForwardCappedCorePreRoll(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	for _, rows := range c.Bars {
		for _, row := range rows {
			row[0], row[1] = "100", "100"
		}
	}
	j := slices.Index(e.Sessions, int64(start+day))
	e.Bars["GLD"][j-1][1], e.Bars["GLD"][j+1][0] = "110", "105"
	history, err := defenseReplay(cappedCore, "invvol")(e, c, EnforceBreaker)
	if err != nil || len(history.Runs) != 3 {
		t.Fatal(err)
	}
	want := history.Runs[0]
	if want.Sides != [2]int{2, 0} || want.Final.Fixed(2) != "511.01" {
		t.Fatal(want)
	}
	macro := forward120dFixture(t, e)
	for _, inverse := range []bool{false, true} {
		entry, err := SimulateForwardCappedCore(macro, prefix120d(c, 2), inverse)
		if err != nil || entry.ETFHeld != "GLD" || entry.CryptoHeld != "" || entry.State != "active" {
			t.Fatal(entry, err)
		}
		f, marks, episodes, err := SimulateForwardCappedCoreWithEpisodes(macro, prefix120d(c, 3), inverse)
		if err != nil || f.Equity != want.Final || f.ETFHeld != "" || f.MaxDDPct != want.MaxDD.Mul(money.Int(100)) ||
			len(marks) != 3 || marks[0] != money.Int(500) || marks[1] != entry.Equity || marks[2] != want.Final ||
			len(episodes) != 1 || !episodes[0].Recovered || episodes[0].TroughEquity != entry.Equity {
			t.Fatal(f, marks, episodes, err)
		}
	}
}
