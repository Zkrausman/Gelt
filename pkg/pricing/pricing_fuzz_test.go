package pricing

import (
	"math"
	"testing"
)

func FuzzCalculateGreeksInvariants(f *testing.F) {
	for _, seed := range [][6]float64{
		{100, 100, 0.5, 0.03, 0.01, 0.2},
		{25, 300, 2, -0.02, 0.08, 0.75},
		{400, 75, 0.1, 0.08, 0, 1.5},
		{92, 131.77777777777777, 1960, 64.98, 0.02666666666666667, -2.236111111111111},
	} {
		f.Add(seed[0], seed[1], seed[2], seed[3], seed[4], seed[5])
	}
	f.Fuzz(func(t *testing.T, spotRaw, strikeRaw, yearsRaw, rateRaw, dividendRaw, volatilityRaw float64) {
		spot := 20 + fuzzUnit(spotRaw)*480
		strike := 20 + fuzzUnit(strikeRaw)*480
		years := 0.02 + fuzzUnit(yearsRaw)*4
		rate := -0.05 + fuzzUnit(rateRaw)*0.10
		dividend := fuzzUnit(dividendRaw) * 0.20
		volatility := 0.10 + fuzzUnit(volatilityRaw)*1.90

		call, callErr := Calculate(Inputs{Option: Call, Spot: spot, Strike: strike, Years: years, Rate: rate, DividendYield: dividend, Volatility: volatility})
		put, putErr := Calculate(Inputs{Option: Put, Spot: spot, Strike: strike, Years: years, Rate: rate, DividendYield: dividend, Volatility: volatility})
		for _, outcome := range []struct {
			name   string
			result Result
			err    error
		}{{"call", call, callErr}, {"put", put, putErr}} {
			if outcome.err != nil {
				if outcome.err != ErrModelDomain || outcome.result != (Result{}) {
					t.Fatalf("%s did not fail closed for a numerically unsupported result: %+v, %v", outcome.name, outcome.result, outcome.err)
				}
				continue
			}
			result := outcome.result
			name := outcome.name
			if !result.GreeksAvailable {
				t.Fatalf("%s Greeks unexpectedly unavailable before expiry", name)
			}
			for _, value := range []float64{result.Price, result.Delta, result.Gamma, result.Vega, result.Theta, result.Rho} {
				if !finite(value) {
					t.Fatalf("%s result contains a nonfinite value: %+v", name, result)
				}
			}
			if result.Price < 0 || result.Gamma < 0 || result.Vega < 0 {
				t.Fatalf("%s price or convexity/volatility sensitivity is negative: %+v", name, result)
			}
		}
		if callErr != nil || putErr != nil {
			return
		}

		discountSpot := math.Exp(-dividend * years)
		discountStrike := math.Exp(-rate * years)
		parity := spot*discountSpot - strike*discountStrike
		parityTolerance := 2e-9 * math.Max(1, math.Max(spot, strike))
		if math.Abs((call.Price-put.Price)-parity) > parityTolerance {
			t.Fatalf("put-call parity failed: call=%g put=%g parity=%g tolerance=%g", call.Price, put.Price, parity, parityTolerance)
		}
		if math.Abs(call.Delta-put.Delta-discountSpot) > 1e-10 {
			t.Fatalf("delta parity failed: call=%g put=%g discount=%g", call.Delta, put.Delta, discountSpot)
		}
		if call.Delta < -1e-12 || call.Delta > discountSpot+1e-12 || put.Delta > 1e-12 || put.Delta < -discountSpot-1e-12 {
			t.Fatalf("call/put delta signs or discount bounds failed: call=%g put=%g discount=%g", call.Delta, put.Delta, discountSpot)
		}
		if call.Gamma != put.Gamma || call.Vega != put.Vega {
			t.Fatalf("call/put gamma or vega differs: call=%+v put=%+v", call, put)
		}
		rhoBound := strike * years * discountStrike
		if call.Rho < -1e-12 || call.Rho > rhoBound+1e-10 || put.Rho > 1e-12 || put.Rho < -rhoBound-1e-10 {
			t.Fatalf("rho sign or bound invariant failed: call=%g put=%g bound=%g", call.Rho, put.Rho, rhoBound)
		}
	})
}

func fuzzUnit(value float64) float64 {
	if !finite(value) {
		return 0.5
	}
	unit := math.Mod(math.Abs(value), 1)
	if !finite(unit) {
		return 0.5
	}
	return unit
}
