package pricing

import (
	"math"
	"testing"
)

func FuzzVerticalSpreadPayoffBounds(f *testing.F) {
	for _, seed := range [][5]float64{
		{100, 10, 4, 1, 125},
		{50, 0.5, 0, 2, 0},
		{200, 75, 40, 3, 300},
	} {
		f.Add(seed[0], seed[1], seed[2], seed[3], seed[4])
	}
	f.Fuzz(func(t *testing.T, lowRaw, widthRaw, longPremiumRaw, shortPremiumRaw, terminalRaw float64) {
		low := 1 + fuzzUnit(lowRaw)*999
		width := 0.1 + fuzzUnit(widthRaw)*100
		high := low + width
		longPremium := fuzzUnit(longPremiumRaw) * 200
		shortPremium := fuzzUnit(shortPremiumRaw) * 200
		terminal := fuzzUnit(terminalRaw) * (high * 2)

		for _, option := range []OptionType{Call, Put} {
			structure := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: option, Strike: low, Quantity: 1, Multiplier: 100, Premium: longPremium},
				{Option: option, Strike: high, Quantity: -1, Multiplier: 100, Premium: shortPremium},
			}}
			profile, err := AnalyzeExpirationPayoff(structure)
			if err != nil {
				t.Fatalf("valid %s vertical rejected: %+v: %v", option, structure, err)
			}
			if profile.MaxProfit.Unbounded || profile.MaxLoss.Unbounded || !finite(profile.MaxProfit.Value) || !finite(profile.MaxLoss.Value) {
				t.Fatalf("equal-size vertical must have finite bounds: %+v", profile)
			}
			if profile.MaxProfit.Value < profile.MaxLoss.Value {
				t.Fatalf("maximum payoff is below minimum: %+v", profile)
			}

			spots := []float64{0, low, (low + high) / 2, high, high * 2, terminal}
			assertPayoffBounds(t, structure, profile, spots)
		}
	})
}

func FuzzIronCondorPayoffBounds(f *testing.F) {
	for _, seed := range [][7]float64{
		{80, 5, 1, 3, 3, 1, 100},
		{10, 0.1, 0, 2, 2, 0, 0},
		{250, 40, 25, 10, 8, 30, 600},
	} {
		f.Add(seed[0], seed[1], seed[2], seed[3], seed[4], seed[5], seed[6])
	}
	f.Fuzz(func(t *testing.T, lowerRaw, spacingRaw, lowPutPremiumRaw, innerPutPremiumRaw, innerCallPremiumRaw, highCallPremiumRaw, terminalRaw float64) {
		lower := 5 + fuzzUnit(lowerRaw)*395
		spacing := 0.1 + fuzzUnit(spacingRaw)*50
		strikes := [4]float64{lower, lower + spacing, lower + 2*spacing, lower + 3*spacing}
		premiums := [4]float64{
			fuzzUnit(lowPutPremiumRaw) * 100,
			fuzzUnit(innerPutPremiumRaw) * 100,
			fuzzUnit(innerCallPremiumRaw) * 100,
			fuzzUnit(highCallPremiumRaw) * 100,
		}
		structure := OptionStructure{Kind: IronCondor, Legs: []StructureLeg{
			{Option: Put, Strike: strikes[0], Quantity: 1, Multiplier: 100, Premium: premiums[0]},
			{Option: Put, Strike: strikes[1], Quantity: -1, Multiplier: 100, Premium: premiums[1]},
			{Option: Call, Strike: strikes[2], Quantity: -1, Multiplier: 100, Premium: premiums[2]},
			{Option: Call, Strike: strikes[3], Quantity: 1, Multiplier: 100, Premium: premiums[3]},
		}}
		profile, err := AnalyzeExpirationPayoff(structure)
		if err != nil {
			t.Fatalf("valid short iron condor rejected: %+v: %v", structure, err)
		}
		terminal := fuzzUnit(terminalRaw) * (strikes[3] * 2)
		spots := []float64{0, strikes[0], strikes[1], strikes[2], strikes[3], strikes[3] * 2, terminal}
		assertPayoffBounds(t, structure, profile, spots)
	})
}

func assertPayoffBounds(t *testing.T, structure OptionStructure, profile ExpirationPayoff, spots []float64) {
	t.Helper()
	if profile.MaxProfit.Unbounded || profile.MaxLoss.Unbounded || !finite(profile.MaxProfit.Value) || !finite(profile.MaxLoss.Value) {
		t.Fatalf("bounded structure must have finite payoff limits: %+v", profile)
	}
	if profile.MaxProfit.Value < profile.MaxLoss.Value {
		t.Fatalf("maximum payoff is below minimum: %+v", profile)
	}
	minimum, maximum := math.Inf(1), math.Inf(-1)
	for _, spot := range spots {
		payoff, err := PayoffAtExpiration(structure, spot)
		if err != nil || !finite(payoff) {
			t.Fatalf("payoff at %g = %g, %v", spot, payoff, err)
		}
		minimum = math.Min(minimum, payoff)
		maximum = math.Max(maximum, payoff)
		tolerance := 1e-9 * math.Max(1, math.Max(math.Abs(profile.MaxProfit.Value), math.Abs(profile.MaxLoss.Value)))
		if payoff < profile.MaxLoss.Value-tolerance || payoff > profile.MaxProfit.Value+tolerance {
			t.Fatalf("payoff %g at %g falls outside reported limits %+v", payoff, spot, profile)
		}
	}
	if math.Abs(minimum-profile.MaxLoss.Value) > 1e-9 || math.Abs(maximum-profile.MaxProfit.Value) > 1e-9 {
		t.Fatalf("sampled strike/tail extrema %g..%g disagree with reported bounds %+v", minimum, maximum, profile)
	}
}
