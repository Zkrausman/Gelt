package barbell500

import (
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func Test120dPlanClock(t *testing.T) {
	t.Parallel()
	etf := synthetic(false)
	i := slices.Index(etf.Sessions, int64(start+day))
	// A larger gain arrives immediately after the scheduled decision.
	// The synthetic next scheduled open has a different winner.
	etf.Bars["SMH"][i][1] = "200"
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	plan := plan120d(e, etf.Sessions)
	if (i-e.anchor)%5 != 0 || !slices.Equal(plan[i-1:i+7], []string{"", "GLD", "GLD", "GLD", "GLD", "GLD", "QQQ", "QQQ"}) {
		t.Fatalf("wrong five-session anchor, lookahead or tie: %v", plan[i-1:i+7])
	}
	if plan[i+10] != "" {
		t.Fatal("flat 120-session returns should exit to cash")
	}
	// A partial first interval cannot inherit the pre-start decision.
	e.anchor++
	e.rows["QQQ"][i-5].close = money.Int(200)
	if shifted := plan120d(e, etf.Sessions); shifted[i] != "" || shifted[i+1] != "SMH" {
		t.Fatal("carried a pre-window winner or shifted the anchor")
	}
}

func Test120dInvVolVariants(t *testing.T) {
	t.Parallel()
	e, c := synthetic(false), synthetic(true)
	// Keep the ETF invested for one five-session interval only.
	i := slices.Index(e.Sessions, int64(start+day))
	e.Bars["GLD"][i+1][0], e.Bars["QQQ"][i+4][1] = "100", "100"
	e.Bars["GLD"][i+5][0] = "110"
	for _, s := range pair {
		for _, row := range c.Bars[s] {
			row[0], row[1] = "100", "100"
		}
	}
	// A single 35% breakout fails the 4% VolCap test.
	btc := c.Bars["BTC/USD"]
	btc[55][1], btc[56][1], btc[57][0] = "135", "90", "110"
	for _, tc := range []struct {
		replay      replayFunc
		cryptoSides int
	}{{ReplayWith120dDonchianInvVol, 2}, {ReplayWith120dVolCapInvVol, 0}} {
		res, err := tc.replay(e, c, EnforceBreaker)
		if err != nil || len(res.Runs) != 3 || !res.Tier3Locked || res.Route != Route || res.Source != "synthetic" {
			t.Fatal(err)
		}
		for _, r := range res.Runs {
			// Before the first eligible resize, the ETF entry budget is $225.
			f := money.Int(5 * r.Stress).Quo(money.Int(10000))
			fees := capUSD.Quo(one.Add(f)).Mul(money.MustParse("2.1")).Mul(f)
			if r.Fees[0] != fees || r.Sides != [2]int{2, tc.cryptoSides} || r.Halted ||
				(r.Fees[1].Sign() > 0) != (tc.cryptoSides > 0) {
				t.Fatalf("wrong execution or filter: %+v", r)
			}
		}
		if _, err := tc.replay(e, c, Mode(2)); err == nil {
			t.Fatal("invalid mode accepted")
		}
		bad := c
		bad.Source = "coinbase"
		if _, err := tc.replay(e, bad, Audit); err == nil {
			t.Fatal("mixed sources accepted")
		}
		bad = c
		bad.Tier3Locked = false
		if _, err := tc.replay(e, bad, Audit); err == nil {
			t.Fatal("unlocked tape accepted")
		}
	}
}

func yearGapFixture() (Tape, Tape) {
	e, c := synthetic(false), synthetic(true)
	for _, tape := range []Tape{e, c} {
		for _, rows := range tape.Bars {
			for _, row := range rows {
				row[0], row[1] = "100", "100"
			}
		}
	}
	jan := slices.Index(c.Sessions, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Unix())
	btc := c.Bars["BTC/USD"]
	btc[jan-2][1], btc[jan-1][1] = "105", "105"
	btc[jan][0], btc[jan+1][0] = "50", "110"
	return e, c
}
