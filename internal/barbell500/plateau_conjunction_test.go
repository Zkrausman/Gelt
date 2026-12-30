//go:build legacy_batches

package barbell500

import (
	"reflect"
	"testing"

	"gelt/internal/money"
)

func TestConjunctionCenter(t *testing.T) {
	t.Parallel()
	// A quiet ETH winner enters before BTC forces it out. An otherwise
	// identical volatile winner is vetoed without buying second-place BTC.
	for _, jump := range []string{"105", "140"} {
		etf, crypto := signedFixture()
		crypto.Bars["ETH/USD"][55][1] = jump
		e, c, err := skewPanels(etf, crypto, EnforceBreaker)
		if err != nil {
			t.Fatal(err)
		}
		c.volCap = false
		n := neighborhood{120, 5, 20}
		tiers, err := conjunctionTiers(e, c, n.plan(e, etf.Sessions), signedWindowGate(c.rows["BTC/USD"], 28), n.Window)
		if err != nil {
			t.Fatal(err)
		}
		replay := manifestReplays[[3]string{"macro6_120d", "signedvar_volcap_55_20", "invvol"}]
		want, err := replay(etf, crypto, EnforceBreaker)
		if err != nil {
			t.Fatal(err)
		}
		for i, got := range tiers {
			sides := 0
			if jump == "105" {
				sides = 2
			}
			if !reflect.DeepEqual(got.Run, want.Runs[i]) || got.Sides[1] != sides || got.Trips != 0 ||
				len(got.Years) != 3 || got.Years[0].Closing != got.Final || got.Years[2].Closing != got.Final {
				t.Fatalf("jump %s, stress %d: %+v", jump, i+1, got)
			}
		}
	}
}

func TestConjunctionRiskAndDispersion(t *testing.T) {
	t.Parallel()
	r := ConjunctionPlateauReport{Center: signedCenter{28, neighborhood{120, 5, 20}}}
	// Neighbors differ in just one coordinate each. A 3x breach on
	// Alpaca changes only the second rate. One zero 2x net fails both.
	for i, key := range []signedCenter{
		{21, neighborhood{120, 5, 20}}, {28, neighborhood{90, 5, 20}}, r.Center,
		{28, neighborhood{120, 5, 30}}, {35, neighborhood{120, 5, 20}},
	} {
		p := signedPoint{key.SignedWindow, plateauPoint{neighborhood: key.neighborhood, Venues: map[string][3]plateauTier{}}}
		for _, venue := range []string{"coinbase", "alpaca"} {
			tiers := [3]plateauTier{{}, {Net: money.Int(int64(i + 1))}, {}}
			switch {
			case i == 0 && venue == "alpaca":
				tiers[2].MaxDD = money.MustParse("0.15")
			case i == 1 && venue == "coinbase":
				tiers[1].Net = money.Int(0)
			case i == 2 && venue == "coinbase":
				tiers[0].MaxDD = money.MustParse("0.170000000000000001")
			}
			p.Venues[venue] = tiers
		}
		p.score()
		r.Grid = append(r.Grid, p)
	}
	r.summarize()
	cb, ap := r.Dispersion["coinbase"], r.Dispersion["alpaca"]
	if r.Neighbors != 4 || r.Passed != 3 || r.Rate != money.MustParse("0.75") || r.RateAllTiers != money.MustParse("0.5") ||
		r.WorstDD != money.MustParse("0.170000000000000001") || cb.Center != money.Int(3) || !cb.Min.IsZero() ||
		cb.Max != money.Int(5) || cb.MedianAbsDelta != money.Int(2) || ap.Min != one || ap.MedianAbsDelta != money.MustParse("1.5") {
		t.Fatalf("wrong population, tier or center: %+v", r)
	}
}
