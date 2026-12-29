package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

// Convert the historical synthetic weekday calendar without changing its
// five-session phase. The Sunday start has a full ETF pre-roll.
func forward120dFixture(t *testing.T, tape Tape) ForwardETF {
	t.Helper()
	e := ForwardETF{Route: Route, Tier3Locked: true, Bars: map[string][]ForwardBar{}}
	for i, ts := range tape.Sessions {
		at := time.Unix(ts, 0).UTC()
		e.Sessions = append(e.Sessions, at)
		for s, rows := range tape.Bars {
			e.Bars[s] = append(e.Bars[s], ForwardBar{at, money.MustParse(rows[i][0]), money.MustParse(rows[i][1])})
		}
	}
	e.AsOf = e.Sessions[len(e.Sessions)-1]
	return e
}

func prefix120d(c Tape, n int) Tape {
	c.Sessions = c.Sessions[:n]
	c.Bars = map[string][][]string{pair[0]: c.Bars[pair[0]][:n], pair[1]: c.Bars[pair[1]][:n]}
	return c
}

func TestForward120dReplayParity(t *testing.T) {
	t.Parallel()
	e, c := synthetic(false), synthetic(true)
	// A profitable first rotation, then a second one just before the
	// breakout. The crypto crash latches both accounts, so the historical
	// terminal sale cannot affect the comparison with an open-ended prefix.
	i := slices.Index(e.Sessions, int64(start+day))
	e.Bars["QQQ"][i+4][1] = "100"
	for j := 1; j <= 5; j++ {
		e.Bars["GLD"][i+j][0] = "110"
	}
	e.Bars["GLD"][i+34][1] = "115"
	for j := 36; j <= 40; j++ {
		e.Bars["GLD"][i+j][0] = "105"
	}
	c.Bars[pair[0]][57][0] = "50"
	macro := forward120dFixture(t, e)
	for _, inverse := range []bool{false, true} {
		replay := ReplayWithVolCap
		if inverse {
			replay = ReplayWith120dVolCapInvVol
		}
		result, err := replay(e, c, EnforceBreaker)
		if err != nil || len(result.Runs) != 3 {
			t.Fatal(err)
		}
		want := result.Runs[0]
		if want.Stress != 1 || !want.Halted || want.Sides[0] < 4 || want.Sides[1] != 2 {
			t.Fatal("missing rotation or breaker", want)
		}
		for _, n := range []int{59, 73} {
			prefix := prefix120d(c, n)
			f, err := SimulateForward120d(macro, prefix, inverse)
			if err != nil || f.Equity != want.Final || f.MaxDDPct != want.MaxDD.Mul(money.Int(100)) ||
				f.Reserve != money.Int(50) || f.BreakerTrips != 1 || f.State != "breaker_halted" ||
				f.ETFHeld != "" || f.CryptoHeld != "" || f.BarsProcessed != n {
				t.Fatalf("inverse=%t n=%d: %+v %v want %+v", inverse, n, f, err, want)
			}
			got, marks, episodes, err := SimulateForward120dWithEpisodes(macro, prefix, inverse)
			if err != nil || got != f || len(marks) != n || marks[0] != money.Int(500) || marks[n-1] != f.Equity {
				t.Fatal(got, err)
			}
			recomputed, err := ComputeDrawdownEpisodes(prefix.Sessions, marks)
			if err != nil || !slices.Equal(episodes, recomputed) || len(episodes) < 2 ||
				!episodes[0].Recovered || episodes[len(episodes)-1].Recovered || episodes[len(episodes)-1].DrawdownPct != want.MaxDD {
				t.Fatal(episodes, err)
			}
			for _, j := range []int{1, 2, 8, 50, 56, 57} {
				p, err := SimulateForward120d(macro, prefix120d(c, j+1), inverse)
				if err != nil || p.Equity != marks[j] || j == 1 && p.ETFHeld != "GLD" || j == 56 && p.CryptoHeld != pair[0] {
					t.Fatal(j, p, err)
				}
				if j == 56 && (p.ETFCap.Add(p.CryptoCap) != money.Int(450) || (p.ETFCap == money.Int(150)) != inverse) {
					t.Fatal("wrong inverse allocation", p)
				}
			}
		}
	}
}

func TestForward120dClockAndFreeze(t *testing.T) {
	t.Parallel()
	end := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC)
	for _, inverse := range []bool{false, true} {
		e, c := forwardFixture734(t, end, 90)
		// The latest scheduled decision is session 125. A later close
		// cannot replace GLD until session 130, even with a short suffix.
		for s, rows := range e.Bars {
			e.Bars[s] = rows[1:]
		}
		e.Bars["SMH"][124].Close = money.Int(900)
		f, err := SimulateForward120d(e, c, inverse)
		if err != nil || f.ETFHeld != "GLD" || f.CryptoHeld != pair[0] || f.BreakerTrips != 0 {
			t.Fatal(f, err)
		}
		c.Bars[pair[0]][89][1] = "1"
		e.Bars["GLD"][len(e.Bars["GLD"])-1].Close = one
		if got, err := SimulateForward120d(e, c, inverse); err != nil || got != f {
			t.Fatal("last close leaked into open", got, err)
		}
		e, c = forwardFixture734(t, end.AddDate(0, 0, 4), 94)
		for j := 90; j <= 92; j++ {
			c.Bars[pair[0]][j] = []string{"1", "1"}
		}
		blocked, err := SimulateForward120d(e, prefix120d(c, 93), inverse)
		if err != nil || blocked.BreakerTrips != 1 || blocked.CryptoHeld != pair[0] || blocked.ETFHeld != "" ||
			blocked.ETFCap != f.ETFCap || blocked.CryptoCap != f.CryptoCap {
			t.Fatal("blocked crypto sale or independent ETF exit", blocked, err)
		}
		released, err := SimulateForward120d(e, c, inverse)
		if err != nil || released.CryptoHeld != "" || released.State != "breaker_halted" || released.Equity.Cmp(blocked.Equity) <= 0 {
			t.Fatal(released, err)
		}
		c.Tier3Locked = false
		if got, marks, episodes, err := SimulateForward120dWithEpisodes(e, c, inverse); err == nil || got != (Forward{}) || marks != nil || episodes != nil {
			t.Fatal("unlocked tape produced evidence")
		}
	}
}

func TestForward120dVolCap(t *testing.T) {
	t.Parallel()
	e, c := forwardFixture734(t, time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC), 57)
	for _, row := range c.Bars[pair[0]] {
		row[1] = "100"
	}
	for _, inverse := range []bool{false, true} {
		// The same 55-day high qualifies at a 5% jump but the 35% jump
		// fails the independent trailing volatility ceiling.
		for _, tc := range []struct{ close, held string }{{"105", pair[0]}, {"135", ""}} {
			c.Bars[pair[0]][55][1] = tc.close
			f, err := SimulateForward120d(e, c, inverse)
			if err != nil || f.CryptoHeld != tc.held {
				t.Fatal(tc, f, err)
			}
		}
	}
}

func TestForward120dBlockedExitFreezesCapsAtHigh(t *testing.T) {
	t.Parallel()
	e, c := forwardFixture734(t, time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC), 93)
	btc := c.Bars[pair[0]]
	for i := 89; i <= 91; i++ {
		btc[i][0] = "101"
	}
	btc[91][1], btc[92][0] = "1", "1"
	e.Bars["QQQ"][129].Close = money.Int(300)
	e.Bars["GLD"][130].Open = money.Int(200)
	before, err := SimulateForward120d(e, prefix120d(c, 92), true)
	if err != nil || before.ETFHeld != "GLD" || before.CryptoHeld != pair[0] ||
		before.ETFCap != capUSD || before.CryptoCap != capUSD {
		t.Fatal("invalid Sunday control", before, err)
	}
	// GLD doubles, covering the BTC gap. The account can rotate into
	// QQQ, but the blocked BTC exit must freeze both caps before sizing.
	got, err := SimulateForward120d(e, c, true)
	rate := money.MustParse("1.0005")
	proceeds := capUSD.Quo(rate).Mul(money.Int(2)).Mul(money.MustParse("0.9995"))
	want := money.Int(50).Add(proceeds.Sub(capUSD)).Add(capUSD.Quo(rate)).
		Add(capUSD.Quo(money.MustParse("1.0025")).Quo(money.Int(100)))
	if err != nil || got.ETFHeld != "QQQ" || got.CryptoHeld != pair[0] || got.State != "active" ||
		got.ETFCap != before.ETFCap || got.CryptoCap != before.CryptoCap || got.Equity != want {
		t.Fatalf("blocked sale changed allocation or purchase: %+v %v want equity %s", got, err, want)
	}
}
