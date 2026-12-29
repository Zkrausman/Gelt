package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestFixed25bpSizingAndFees(t *testing.T) {
	t.Parallel()
	e, c := yearGapFixture()
	i := slices.Index(e.Sessions, int64(start+day))
	// GLD is sold at the next open for daily rotation, five sessions
	// later for 120d. Only the quiet BTC breakout may trade.
	e.Bars["GLD"][i-1][1] = "110"
	e.Bars["GLD"][i+1][0], e.Bars["GLD"][i+5][0] = "110", "120"
	for _, row := range c.Bars["BTC/USD"] {
		row[0], row[1] = "100", "100"
	}
	eth, btc := c.Bars["ETH/USD"], c.Bars["BTC/USD"]
	eth[55][1], eth[56][1], eth[57][0] = "135", "99", "140"
	btc[100][1], btc[101][1], btc[102][0] = "105", "99", "110"
	for _, tc := range []struct {
		replay replayFunc
		exit   string
	}{
		{ReplayWith120dVolCapFixed25bp, "1.2"}, {ReplayWithLowVolFixed25bp, "1.1"},
	} {
		got, err := tc.replay(e, c, EnforceBreaker)
		if err != nil || !got.Tier3Locked || got.Route != Route || len(got.Runs) != 3 {
			t.Fatal(err)
		}
		for i, r := range got.Runs {
			f := money.Int(int64(i + 1)).Quo(money.Int(10000))
			final := money.Int(50)
			for j, price := range []string{tc.exit, "1.1"} {
				rate := f.Mul(money.Int([]int64{5, 25}[j]))
				entry := money.Int(225).Quo(one.Add(rate))
				sale := entry.Mul(money.MustParse(price))
				final = final.Add(sale.Mul(one.Sub(rate)))
				if r.Sides[j] != 2 || r.Fees[j] != entry.Add(sale).Mul(rate) {
					t.Fatalf("tier %d sleeve %d: %+v", i+1, j, r)
				}
			}
			if r.Final != final || r.Halted || r.Stress != int64(i+1) {
				t.Fatal(r)
			}
		}
	}
}

func TestBatch30ReplayGuards(t *testing.T) {
	t.Parallel()
	e, c := yearGapFixture()
	for _, replay := range []replayFunc{ReplayWith120dVolCapFixed25bp, ReplayWithLowVolFixed25bp, ReplayWithMonthMinFixed, ReplayWithMonthMinInvVol} {
		if _, err := replay(e, c, Mode(99)); err == nil {
			t.Fatal("invalid mode")
		}
		bad := c
		bad.Source = "alpaca"
		if _, err := replay(e, bad, Audit); err == nil {
			t.Fatal("mixed sources")
		}
		bad = c
		bad.Tier3Locked = false
		if _, err := replay(e, bad, Audit); err == nil {
			t.Fatal("unlocked")
		}
		bad = c
		bad.Sessions = slices.Clone(c.Sessions)
		bad.Sessions[len(bad.Sessions)-1] = end
		if _, err := replay(e, bad, EnforceBreaker); err == nil {
			t.Fatal("cutoff")
		}
	}
}
