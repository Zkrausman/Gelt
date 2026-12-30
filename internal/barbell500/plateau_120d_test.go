//go:build legacy_batches

package barbell500

import (
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestPlateauCenter(t *testing.T) {
	t.Parallel()
	etf, crypto := synthetic(false), synthetic(true)
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	center := neighborhood{120, 5, 20}
	plan := center.plan(e, etf.Sessions)
	if !slices.Equal(plan, plan120d(e, etf.Sessions)) {
		t.Fatal("changed center decisions")
	}
	tiers, err := center.tiers(e, c, plan)
	if err != nil {
		t.Fatal(err)
	}
	want, err := ReplayWith120dVolCapInvVol(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range tiers {
		if !reflect.DeepEqual(got.Run, want.Runs[i]) || !got.Halted || got.Trips != 1 ||
			len(got.Years) != 3 || got.Years[0].Trips != 1 || got.Years[2].Closing != got.Final {
			t.Fatalf("center drift or double-counted simultaneous breach: %+v", got)
		}
	}
}

func TestPlateauNeighborhood(t *testing.T) {
	t.Parallel()
	etf, _ := signedFixture()
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.Index(etf.Sessions, int64(start+day))
	for (i-e.anchor)%30 != 0 {
		i++
	}
	for k, s := range []string{"GLD", "QQQ", "SMH"} {
		e.rows[s][i-1-[]int{90, 120, 150}[k]].close = money.Int(80)
	}
	e.rows["SPY"][i-1].close = money.Int(900)
	for j := 0; j < 10; j++ {
		e.rows["XLE"][i+j].close = money.Int(200)
	}
	for k, s := range []string{"GLD", "QQQ", "SMH"} {
		for _, cadence := range []int{3, 5, 10} {
			n := neighborhood{Lookback: []int{90, 120, 150}[k], Cadence: cadence}
			plan := n.plan(e, etf.Sessions)
			for _, winner := range plan[i : i+cadence] {
				if winner != s {
					t.Fatalf("wrong lookback, cadence or lookahead: %v %q", n, winner)
				}
			}
			if plan[i+cadence] != "XLE" {
				t.Fatalf("missed first scheduled switch for %v", n)
			}
		}
	}
	for _, window := range []int{15, 20, 30} {
		p := pathPolicy{window: window}
		marks := make([]money.Decimal, 32)
		for j := range marks {
			marks[j] = money.Int(200)
		}
		marks[31-window] = money.Int(100)
		// One +100% return in the window, with the preceding loss excluded.
		if got := p.variance(marks); got != money.Int(int64(window-1)) {
			t.Fatalf("window %d: %s", window, got)
		}
	}
}

func TestPlateauPassAndDispersion(t *testing.T) {
	t.Parallel()
	makePoint := func(length int, net money.Decimal) plateauPoint {
		pt := plateauPoint{neighborhood: neighborhood{length, 5, 20}, Venues: map[string][3]plateauTier{}}
		for _, v := range []string{"coinbase", "alpaca"} {
			pt.Venues[v] = [3]plateauTier{{}, {Net: net}, {}}
		}
		pt.score()
		return pt
	}
	center := makePoint(120, money.Int(2))
	a, b := makePoint(90, money.Int(1)), makePoint(150, money.Int(4))
	tiers := a.Venues["alpaca"]
	tiers[2].MaxDD = money.MustParse("0.15")
	a.Venues["alpaca"] = tiers
	a.score()
	r := PlateauReport{Center: center.neighborhood, Grid: []plateauPoint{a, center, b}}
	r.summarize()
	if r.Neighbors != 2 || r.Passed != 2 || r.Rate != one || r.RateAllTiers != money.MustParse("0.5") ||
		r.Dispersion["coinbase"].MedianAbsDelta != money.MustParse("1.5") || r.Dispersion["alpaca"].Max != money.Int(4) {
		t.Fatal("incorrect neighbor denominator, strict risk gate or median")
	}
	// A 3x breach only fails the all-tier diagnostic. A 2x breach fails both.
	if !a.Passed || a.PassedAllTiers {
		t.Fatal("3x breach changed 2x verdict")
	}
	tiers[1].MaxDD = money.MustParse("0.15")
	a.Venues["alpaca"] = tiers
	a.score()
	if a.Passed || a.PassedAllTiers {
		t.Fatal("accepted 2x drawdown at threshold")
	}
	tiers[1].MaxDD = money.Decimal{}
	tiers[1].Net = money.Decimal{}
	b.Venues["coinbase"] = tiers
	b.score()
	if b.PassedAllTiers || b.Passed {
		t.Fatal("accepted zero 2x return on one venue")
	}
}
