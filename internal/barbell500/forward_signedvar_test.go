package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestForwardSignedVarReplayParity(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	// A one-close ETF signal on the five-session clock, after the ETH
	// exit. Lowvol exits the next session, 120d four sessions later.
	j := slices.Index(e.Sessions, int64(start+65*day))
	for j%5 != 0 {
		j++
	}
	e.Bars["GLD"][j-1][1] = "110"
	e.Bars["GLD"][j+1][0] = "105"
	macro := forward120dFixture(t, e)
	for _, use120d := range []bool{false, true} {
		plan := dailyLowVolPlan
		if use120d {
			plan = plan120d
		}
		for _, inverse := range []bool{false, true} {
			allocator := "fixed_25bp"
			if inverse {
				allocator = "invvol"
			}
			historical, err := signedReplay(plan, allocator)(e, c, EnforceBreaker)
			if err != nil || len(historical.Runs) != 3 {
				t.Fatal(err)
			}
			want := historical.Runs[0]
			// Both sleeves are flat well before historical settlement.
			prefix := prefix120d(c, 105)
			got, marks, episodes, err := SimulateForwardSignedVarWithEpisodes(macro, prefix, use120d, inverse)
			if err != nil || want.Stress != 1 || want.Halted || want.Sides != [2]int{2, 2} ||
				got.State != "active" || got.CryptoHeld != "" || got.ETFHeld != "" || got.Reserve != money.Int(50) ||
				got.Equity != want.Final || got.MaxDDPct != want.MaxDD.Mul(money.Int(100)) || len(marks) != 105 ||
				marks[0] != money.Int(500) || marks[104] != got.Equity {
				t.Fatalf("120d=%t inverse=%t: %+v %v want %+v", use120d, inverse, got, err, want)
			}
			recomputed, err := ComputeDrawdownEpisodes(prefix.Sessions, marks)
			if err != nil || !slices.Equal(episodes, recomputed) || len(episodes) < 2 || !episodes[0].Recovered {
				t.Fatal(episodes, err)
			}
			// Gross * 1.0025 = $225. ETH's 40% breakout would be
			// rejected by VolCap. BTC vetoes the continuing hold at 57.
			gross := capUSD.Quo(money.MustParse("1.0025"))
			entry := money.Int(275).Add(gross)
			exit := money.Int(275).Add(gross.Mul(money.MustParse("1.10")).Mul(money.MustParse("0.9975")))
			if marks[55] != money.Int(500) || marks[56] != entry || marks[57] != exit || episodes[0].TroughEquity != entry {
				t.Fatal("entry, exit or lossless trough", marks[55:58], episodes[0])
			}
			for _, n := range []int{57, 58, 59, int((e.Sessions[j+1]-start)/day) + 1, 105} {
				f, err := SimulateForwardSignedVar(macro, prefix120d(c, n), use120d, inverse)
				if err != nil || f.Equity != marks[n-1] || (n == 57) != (f.CryptoHeld == "ETH/USD") ||
					n == 58 && f.CryptoHeld != "" || n == 59 && (f.CryptoCap == money.Int(150)) != inverse ||
					n > 59 && n < 105 && (f.ETFHeld == "GLD") != use120d || n == 105 && f != got {
					t.Fatal(n, use120d, inverse, f, err)
				}
			}
		}
	}
}

func TestForwardSignedVarControlAndLag(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	cp.volCap = false
	p := pathPolicy{window: 20, gate: btcSignedGate(cp.rows["BTC/USD"])}
	ctrl := manifestControl{books: invPair(ep, cp, 1)}
	if cp.choose(57, "ETH/USD") != "ETH/USD" || !p.gate[56] || p.gate[57] {
		t.Fatal("fixture needs a gate-only exit")
	}
	for i, want := range []string{"ETH/USD", ""} {
		_, err := ctrl.stepSignedForward([2]int{-1, 56 + i}, "", true, false, p)
		if err != nil || ctrl.signal != want || ctrl.books[1].held != want || ctrl.books[1].sides != i+1 {
			t.Fatal("equal-budget gate", i, ctrl.signal, ctrl.books[1], err)
		}
	}
	macro := forward120dFixture(t, e)
	before, err := SimulateForwardSignedVar(macro, prefix120d(c, 57), false, true)
	if err != nil || before.CryptoHeld != "ETH/USD" {
		t.Fatal(before, err)
	}
	c.Bars["BTC/USD"][56][1] = "102"
	same, err := SimulateForwardSignedVar(macro, prefix120d(c, 57), false, true)
	if err != nil || same != before {
		t.Fatal("current close affected entry", same, err)
	}
	next, err := SimulateForwardSignedVar(macro, prefix120d(c, 58), false, true)
	if err != nil || next.CryptoHeld != "ETH/USD" {
		t.Fatal("revised gate failed to preserve holding", next, err)
	}
}

func TestForwardSignedVarBlockedExit(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	macro := forward120dFixture(t, e)
	c.Bars["ETH/USD"][57][0] = "1"
	for _, use120d := range []bool{true, false} {
		for _, inverse := range []bool{true, false} {
			blocked, err := SimulateForwardSignedVar(macro, prefix120d(c, 58), use120d, inverse)
			if err != nil || blocked.CryptoHeld != "ETH/USD" || blocked.BreakerTrips != 1 ||
				blocked.State != "breaker_halted" || blocked.CryptoCap != capUSD || blocked.Equity.Cmp(money.Int(425)) >= 0 {
				t.Fatal(blocked, err)
			}
			released, err := SimulateForwardSignedVar(macro, prefix120d(c, 59), use120d, inverse)
			if err != nil || released.CryptoHeld != "" || released.BreakerTrips != 1 || released.State != "breaker_halted" ||
				released.Equity.Cmp(blocked.Equity) <= 0 || released.MaxDDPct != blocked.MaxDDPct {
				t.Fatal(released, err)
			}
		}
	}
	c.Tier3Locked = false
	if f, marks, episodes, err := SimulateForwardSignedVarWithEpisodes(macro, c, true, true); err == nil ||
		f != (Forward{}) || marks != nil || episodes != nil {
		t.Fatal("unlocked evidence")
	}
}

func TestForwardSignedVarFreezeAtHigh(t *testing.T) {
	t.Parallel()
	e, c := forwardFixture734(t, time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC), 93)
	btc := c.Bars["BTC/USD"]
	for i := 89; i <= 91; i++ {
		btc[i][0] = "101"
	}
	btc[91][1], btc[92][0] = "1", "1"
	e.Bars["GLD"][130].Open = money.Int(200)
	for _, use120d := range []bool{false, true} {
		f, err := SimulateForwardSignedVar(e, c, use120d, true)
		if err != nil || f.Equity.Cmp(money.Int(500)) <= 0 || f.State != "active" || f.CryptoHeld != "BTC/USD" ||
			f.ETFHeld != "GLD" || f.ETFCap != capUSD || f.CryptoCap != capUSD {
			t.Fatal("blocked exit resized the account at a high", f, err)
		}
	}
}
