//go:build legacy_batches

package barbell500

import (
	"reflect"
	"testing"

	"gelt/internal/money"
)

func TestSignedPlateauCenter(t *testing.T) {
	t.Parallel()
	etf, crypto := signedFixture()
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	c.volCap = false
	n := neighborhood{120, 5, 20}
	plan := n.plan(e, etf.Sessions)
	p := pathPolicy{window: n.Window, gate: signedWindowGate(c.rows["BTC/USD"], 28)}
	tiers, err := p.signedTiers(e, c, plan)
	if err != nil {
		t.Fatal(err)
	}
	want, err := signedReplay(plan120d, "invvol")(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range tiers {
		if !reflect.DeepEqual(got.Run, want.Runs[i]) || got.Sides != [2]int{0, 2} || got.Trips != 0 ||
			len(got.Years) != 3 || got.Years[0].Closing != got.Final || got.Years[2].Closing != got.Final {
			t.Fatalf("center drift tier %d: %+v", i+1, got)
		}
	}
	traces, err := signedDiagnostics(e, c, plan, p.gate)
	if err != nil {
		t.Fatal(err)
	}
	s := traces["signedvar_55_20"]
	if len(s.Events) != 2 || s.Events[0].Symbol != "ETH/USD" || s.Events[0].Reason != "entry" || s.Events[1].Reason != "gate_exit" ||
		s.Account.Closing != tiers[1].Final || s.Closing.Add(money.Int(275)) != s.Account.Closing || s.Fees != tiers[1].Fees[1] ||
		s.Events[1].Mark != s.Closing || s.Allowed == 0 || s.Allowed >= s.Eligible {
		t.Fatal("missing gate attribution", s)
	}
	both := traces["signedvar_volcap_55_20"]
	if both.Allowed != s.Allowed || both.Eligible != s.Eligible || len(both.Events) != 0 || !both.Fees.IsZero() ||
		both.Closing != capUSD || traces["volcap_55_20"].Allowed != s.Eligible {
		t.Fatal("unexpected quiet or combined control", traces)
	}
}

func TestSignedPlateauRates(t *testing.T) {
	t.Parallel()
	r := SignedPlateauReport{Center: signedCenter{28, neighborhood{120, 5, 20}}}
	// Only the signed window differs. One neighbor fails risk at 3x
	// on a single venue and the other fails the primary 2x check.
	for i, days := range []int{21, 28, 35} {
		pt := signedPoint{days, plateauPoint{neighborhood: r.Center.neighborhood, Venues: map[string][3]plateauTier{}}}
		for _, v := range []string{"coinbase", "alpaca"} {
			tiers := [3]plateauTier{{}, {Net: money.Int([]int64{1, 2, 4}[i])}, {}}
			if v == "alpaca" {
				if days == 21 {
					tiers[2].MaxDD = money.MustParse("0.15")
				}
				if days == 35 {
					tiers[1].Net = money.Int(0)
				}
			}
			pt.Venues[v] = tiers
		}
		pt.score()
		r.Grid = append(r.Grid, pt)
	}
	r.summarize()
	d := r.Dispersion["coinbase"]
	if r.Neighbors != 2 || r.Passed != 1 || r.Rate != money.MustParse("0.5") || !r.RateAllTiers.IsZero() ||
		d.Center != money.Int(2) || d.Min != one || d.Max != money.Int(4) || d.MedianAbsDelta != money.MustParse("1.5") {
		t.Fatalf("wrong center exclusion or venue/tier gate: %+v", r)
	}
}
