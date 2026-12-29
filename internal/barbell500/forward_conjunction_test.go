package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

// ETH first wins quietly, then becomes too volatile to enter. Its price
// never triggers the 20-day exit. BTC alone vetoes the hold at open 58.
func conjunctionFixture() (Tape, Tape) {
	e, c := signedFixture()
	btc, eth := c.Bars["BTC/USD"], c.Bars["ETH/USD"]
	btc[56][1] = "102"
	eth[55][1], eth[57][0], eth[57][1], eth[58][0] = "105", "100", "141", "110"
	return e, c
}

func TestForwardConjunctionParity(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	// Follow the gate exit with a one-close ETF signal on the 120d
	// clock. The two plans exit on different sessions at different prices.
	j := slices.Index(e.Sessions, int64(start+65*day))
	for j%5 != 0 {
		j++
	}
	e.Bars["GLD"][j-1][1], e.Bars["GLD"][j+1][0] = "110", "105"
	macro := forward120dFixture(t, e)
	for _, strategy := range []string{"macro6_120d", "macro6_lowvol_60"} {
		for _, allocator := range []string{"invvol", "fixed_25bp"} {
			use120d, inverse := strategy == "macro6_120d", allocator == "invvol"
			replay := manifestReplays[[3]string{strategy, "signedvar_volcap_55_20", allocator}]
			history, err := replay(e, c, EnforceBreaker)
			if err != nil || len(history.Runs) != 3 {
				t.Fatal(err)
			}
			want := history.Runs[0]
			prefix := prefix120d(c, 105)
			f, marks, episodes, err := SimulateForwardConjunctionWithEpisodes(macro, prefix, use120d, inverse)
			if err != nil || want.Stress != 1 || want.Sides != [2]int{2, 2} || want.Halted ||
				f.State != "active" || f.BreakerTrips != 0 || f.Equity != want.Final || f.MaxDDPct != want.MaxDD.Mul(money.Int(100)) ||
				f.ETFHeld != "" || f.CryptoHeld != "" || f.Reserve != money.Int(50) || len(marks) != 105 || marks[104] != f.Equity {
				t.Fatal(strategy, allocator, f, want, err)
			}
			gross := capUSD.Quo(money.MustParse("1.0025"))
			sale := gross.Mul(money.MustParse("1.10"))
			entry := money.Int(275).Add(gross)
			exit := money.Int(275).Add(sale.Mul(money.MustParse("0.9975")))
			recomputed, err := ComputeDrawdownEpisodes(prefix.Sessions, marks)
			if err != nil || !slices.Equal(episodes, recomputed) || len(episodes) < 2 || !episodes[0].Recovered ||
				episodes[0].TroughEquity != entry || marks[55] != money.Int(500) || marks[56] != entry || marks[57] != entry ||
				marks[58] != exit || want.Fees[1] != gross.Add(sale).Mul(money.MustParse("0.0025")) {
				t.Fatal("entry, exit, fees or exact episodes", episodes, err)
			}
			for _, i := range []int{56, 57, 58, 59, int((e.Sessions[j+1] - start) / day), 104} {
				got, err := SimulateForwardConjunction(macro, prefix120d(c, i+1), use120d, inverse)
				if err != nil || got.Equity != marks[i] || (got.CryptoHeld == "ETH/USD") != (i < 58) ||
					i == 58 && got.CryptoHeld != "" || i == 59 && (got.CryptoCap == money.Int(150)) != inverse ||
					i > 59 && i < 104 && (got.ETFHeld == "GLD") != use120d || i == 104 && got != f {
					t.Fatal(strategy, allocator, i, got, err)
				}
			}
		}
	}
}

func TestForwardConjunctionGateAndVolCap(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	b := newConjunction(ep, cp, 1, true)
	if quiet(cp.rows["ETH/USD"], 57) || cp.choose(58, "ETH/USD") != "ETH/USD" || b.policy.gate[58] {
		t.Fatal("invalid hold and gate control")
	}
	for i, held := range []string{"ETH/USD", "ETH/USD", ""} {
		k := 56 + i
		if err := b.advance(c.Sessions[k], [2]int{-1, k}, "", true, false); err != nil {
			t.Fatal(err)
		}
		for _, books := range []invBooks{b.books, b.control.books} {
			if books[1].held != held || books[1].sides != []int{1, 1, 2}[i] {
				t.Fatal(k, books[1].held, books[1].sides)
			}
		}
	}
	macro := forward120dFixture(t, e)
	open, err := SimulateForwardConjunction(macro, prefix120d(c, 58), true, true)
	if err != nil || open.CryptoHeld != "ETH/USD" {
		t.Fatal(open, err)
	}
	c.Bars["BTC/USD"][57][1] = "103"
	same, err := SimulateForwardConjunction(macro, prefix120d(c, 58), true, true)
	if err != nil || same != open {
		t.Fatal("current close changed an open", same, err)
	}
	held, err := SimulateForwardConjunction(macro, prefix120d(c, 59), true, true)
	if err != nil || held.CryptoHeld != "ETH/USD" {
		t.Fatal("next open ignored revised gate", held, err)
	}
	c.Bars["ETH/USD"][55][1] = "140"
	rejected, err := SimulateForwardConjunction(macro, prefix120d(c, 57), false, true)
	if err != nil || rejected.Equity != money.Int(500) || rejected.CryptoHeld != "" {
		t.Fatal("volatile winner or runner-up entered", rejected, err)
	}
}

func TestForwardConjunctionBlockedExit(t *testing.T) {
	t.Parallel()
	e, c := forwardFixture734(t, time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC), 93)
	btc := c.Bars["BTC/USD"]
	for i := 89; i <= 91; i++ {
		btc[i][0] = "101"
	}
	btc[91][1], btc[92][0] = "1", "1"
	e.Bars["GLD"][130].Open = money.Int(200)
	for _, use120d := range []bool{false, true} {
		f, err := SimulateForwardConjunction(e, c, use120d, true)
		etf := capUSD.Quo(money.MustParse("1.0005")).Mul(money.Int(2))
		crypto := capUSD.Quo(money.MustParse("1.0025")).Quo(money.Int(100))
		if err != nil || f.State != "active" || f.CryptoHeld != "BTC/USD" || f.ETFHeld != "GLD" ||
			f.ETFCap != capUSD || f.CryptoCap != capUSD || f.Equity != money.Int(50).Add(etf).Add(crypto) {
			t.Fatal("blocked exit changed allocation at high", f, err)
		}
	}
	e.Bars["GLD"][130].Open = money.Int(100)
	halted, err := SimulateForwardConjunction(e, c, true, true)
	if err != nil || halted.State != "breaker_halted" || halted.BreakerTrips != 1 || halted.CryptoHeld != "BTC/USD" {
		t.Fatal(halted, err)
	}
	c.Tier3Locked = false
	if f, marks, episodes, err := SimulateForwardConjunctionWithEpisodes(e, c, true, true); err == nil ||
		f != (Forward{}) || marks != nil || episodes != nil {
		t.Fatal("unlocked tape produced evidence")
	}
}
