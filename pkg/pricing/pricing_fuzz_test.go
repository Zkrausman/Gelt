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
	} {
		f.Add(seed[0], seed[1], seed[2], seed[3], seed[4], seed[5])
	}
	f.Fuzz(func(t *testing.T, spotRaw, strikeRaw, yearsRaw, rateRaw, dividendRaw, volatilityRaw float64) {
		spot := 20 + fuzzUnit(spotRaw)*480
		strike := spot * (0.9 + fuzzUnit(strikeRaw)*0.2)
		years := 0.1 + fuzzUnit(yearsRaw)*1.9
		rate := -0.03 + fuzzUnit(rateRaw)*0.08
		dividend := fuzzUnit(dividendRaw) * 0.08
		volatility := 0.2 + fuzzUnit(volatilityRaw)*0.8

		call, err := Calculate(Inputs{Option: Call, Spot: spot, Strike: strike, Years: years, Rate: rate, DividendYield: dividend, Volatility: volatility})
		if err != nil {
			t.Fatalf("bounded call inputs rejected: spot=%g strike=%g years=%g rate=%g dividend=%g volatility=%g: %v", spot, strike, years, rate, dividend, volatility, err)
		}
		put, err := Calculate(Inputs{Option: Put, Spot: spot, Strike: strike, Years: years, Rate: rate, DividendYield: dividend, Volatility: volatility})
		if err != nil {
			t.Fatalf("bounded put inputs rejected: spot=%g strike=%g years=%g rate=%g dividend=%g volatility=%g: %v", spot, strike, years, rate, dividend, volatility, err)
		}
		for _, outcome := range []struct {
			name   string
			result Result
		}{{"call", call}, {"put", put}} {
			result := outcome.result
			if !result.GreeksAvailable {
				t.Fatalf("%s Greeks unexpectedly unavailable before expiry", outcome.name)
			}
			for _, value := range []float64{result.Price, result.Delta, result.Gamma, result.Vega, result.Theta, result.Rho} {
				if !finite(value) {
					t.Fatalf("%s result contains a nonfinite value: %+v", outcome.name, result)
				}
			}
			if result.Price < 0 || result.Gamma < 0 || result.Vega < 0 {
				t.Fatalf("%s price or convexity/volatility sensitivity is negative: %+v", outcome.name, result)
			}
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

func TestCalculateNumericalTailErrorFailsClosed(t *testing.T) {
	in := Inputs{
		Option: Call, Spot: 20, Strike: 393.3333333333303, Years: 0.02,
		Rate: 0.0480000000000004, DividendYield: 0.005333333333333334,
		Volatility: 0.5486111111111112,
	}
	rawPrice, operandScale := rawCallPriceAndScale(in)
	envelope := 32*(math.Nextafter(1, 2)-1)*operandScale + 128*math.SmallestNonzeroFloat64
	if !(rawPrice < -envelope) {
		t.Fatalf("fixture no longer exercises a negative result beyond the roundoff envelope: raw=%g envelope=%g", rawPrice, envelope)
	}

	result, err := Calculate(in)
	if err != ErrModelDomain || result != (Result{}) {
		t.Fatalf("numerically unsupported deep-tail result did not fail closed: %+v, %v", result, err)
	}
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
