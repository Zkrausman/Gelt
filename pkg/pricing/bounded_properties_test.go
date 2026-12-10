package pricing

import (
	"math"
	"testing"
)

func TestBoundedPutCallParityAndFiniteGreeks(t *testing.T) {
	spots := []float64{0.01, 0.1, 20, 100, 10_000, 1e6}
	strikes := []float64{0.01, 0.2, 50, 100, 100_000, 1e6}
	years := []float64{1e-6, 1e-4, 0.5, 10}
	rates := []float64{-1, -0.1, 0, 0.08, 1}
	yields := []float64{0, 0.07, 1}
	volatilities := []float64{0.01, 0.2, 1.5, 5}

	cases := 0
	for _, spot := range spots {
		for _, strike := range strikes {
			for _, maturity := range years {
				for _, rate := range rates {
					for _, yield := range yields {
						for _, volatility := range volatilities {
							base := Inputs{
								Spot: spot, Strike: strike, Years: maturity, Rate: rate,
								DividendYield: yield, Volatility: volatility,
							}
							callInput, putInput := base, base
							callInput.Option, putInput.Option = Call, Put
							call, err := Calculate(callInput)
							if err != nil {
								t.Fatalf("bounded call rejected: %+v: %v", callInput, err)
							}
							put, err := Calculate(putInput)
							if err != nil {
								t.Fatalf("bounded put rejected: %+v: %v", putInput, err)
							}
							discountSpot := math.Exp(-yield * maturity)
							discountStrike := math.Exp(-rate * maturity)
							spotPV, strikePV := spot*discountSpot, strike*discountStrike
							for _, outcome := range []struct {
								name   string
								option OptionType
								result Result
							}{{name: "call", option: Call, result: call}, {name: "put", option: Put, result: put}} {
								name, result := outcome.name, outcome.result
								if !result.GreeksAvailable {
									t.Fatalf("%s Greeks unavailable before expiry: %+v", name, result)
								}
								for _, greek := range []struct {
									name  string
									value float64
								}{
									{name: "price", value: result.Price}, {name: "delta", value: result.Delta},
									{name: "gamma", value: result.Gamma}, {name: "vega", value: result.Vega},
									{name: "theta", value: result.Theta}, {name: "rho", value: result.Rho},
								} {
									value := greek.value
									if !finite(value) {
										t.Fatalf("%s %s is nonfinite for %+v: %g", name, greek.name, base, value)
									}
								}
								if result.Gamma < 0 || result.Vega < 0 {
									t.Fatalf("%s gamma/vega must be nonnegative for %+v: gamma=%g vega=%g", name, base, result.Gamma, result.Vega)
								}
								deltaTolerance := propertyTolerance(math.Abs(result.Delta) + discountSpot)
								switch outcome.option {
								case Call:
									if result.Delta < -deltaTolerance || result.Delta > discountSpot+deltaTolerance || result.Rho < 0 {
										t.Fatalf("call Greeks violate delta/rho bounds for %+v: delta=%g discounted spot=%g rho=%g", base, result.Delta, discountSpot, result.Rho)
									}
								case Put:
									if result.Delta < -discountSpot-deltaTolerance || result.Delta > deltaTolerance || result.Rho > 0 {
										t.Fatalf("put Greeks violate delta/rho bounds for %+v: delta=%g discounted spot=%g rho=%g", base, result.Delta, discountSpot, result.Rho)
									}
								}
							}

							for _, bound := range []struct {
								name                string
								price, lower, upper float64
							}{
								{name: "call", price: call.Price, lower: math.Max(spotPV-strikePV, 0), upper: spotPV},
								{name: "put", price: put.Price, lower: math.Max(strikePV-spotPV, 0), upper: strikePV},
							} {
								scale := math.Abs(bound.price) + math.Abs(bound.lower) + math.Abs(bound.upper) + math.Abs(spotPV) + math.Abs(strikePV)
								tolerance := propertyTolerance(scale)
								if bound.price < bound.lower-tolerance || bound.price > bound.upper+tolerance {
									t.Fatalf("%s price %.17g outside no-arbitrage bounds [%.17g, %.17g] ± %.3g for %+v", bound.name, bound.price, bound.lower, bound.upper, tolerance, base)
								}
							}
							priceResidual := (call.Price - put.Price) - (spotPV - strikePV)
							priceScale := math.Abs(call.Price) + math.Abs(put.Price) + math.Abs(spotPV) + math.Abs(strikePV)
							if math.Abs(priceResidual) > propertyTolerance(priceScale) {
								t.Fatalf("put-call parity residual %.17g exceeds tolerance for %+v (call=%g put=%g)", priceResidual, base, call.Price, put.Price)
							}
							if !approximatelyEqual(call.Delta-put.Delta, discountSpot, math.Abs(call.Delta)+math.Abs(put.Delta)+math.Abs(discountSpot)) {
								t.Fatalf("delta parity failed for %+v: call=%g put=%g discount=%g", base, call.Delta, put.Delta, discountSpot)
							}
							if !approximatelyEqual(call.Gamma, put.Gamma, math.Abs(call.Gamma)+math.Abs(put.Gamma)) ||
								!approximatelyEqual(call.Vega, put.Vega, math.Abs(call.Vega)+math.Abs(put.Vega)) {
								t.Fatalf("call/put gamma or vega parity failed for %+v: call=%+v put=%+v", base, call, put)
							}
							thetaParity := yield*spotPV - rate*strikePV
							if !approximatelyEqual(call.Theta-put.Theta, thetaParity, math.Abs(call.Theta)+math.Abs(put.Theta)+math.Abs(thetaParity)) {
								t.Fatalf("theta parity failed for %+v: call=%g put=%g want difference=%g", base, call.Theta, put.Theta, thetaParity)
							}
							rhoParity := strike * maturity * discountStrike
							if !approximatelyEqual(call.Rho-put.Rho, rhoParity, math.Abs(call.Rho)+math.Abs(put.Rho)+math.Abs(rhoParity)) {
								t.Fatalf("rho parity failed for %+v: call=%g put=%g want difference=%g", base, call.Rho, put.Rho, rhoParity)
							}
							cases++
						}
					}
				}
			}
		}
	}
	if cases != 8_640 {
		t.Fatalf("checked %d bounded model points, want 8640", cases)
	}
}

func TestBoundedImpliedVolatilityMonotonicity(t *testing.T) {
	volatilities := []float64{0.1, 0.2, 0.4, 0.8, 1.2, 2.0}
	cases := []struct {
		name string
		in   Inputs
	}{
		{name: "call below spot", in: Inputs{Option: Call, Spot: 95, Strike: 100, Years: 1, Rate: 0.03, DividendYield: 0.01, Volatility: 0.2}},
		{name: "call above spot", in: Inputs{Option: Call, Spot: 105, Strike: 100, Years: 1, Rate: -0.02, DividendYield: 0.04, Volatility: 0.2}},
		{name: "put below strike", in: Inputs{Option: Put, Spot: 95, Strike: 100, Years: 1, Rate: 0.03, DividendYield: 0.01, Volatility: 0.2}},
		{name: "put above strike", in: Inputs{Option: Put, Spot: 105, Strike: 100, Years: 1, Rate: -0.02, DividendYield: 0.04, Volatility: 0.2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previousPrice, previousIV := math.Inf(-1), math.Inf(-1)
			for index, volatility := range volatilities {
				in := tc.in
				in.Volatility = volatility
				result, err := Calculate(in)
				if err != nil {
					t.Fatalf("Calculate at volatility %.2f: %v", volatility, err)
				}
				if index > 0 && result.Price <= previousPrice {
					t.Fatalf("model price did not increase with volatility: %.2f -> %.17g after %.2f -> %.17g", volatility, result.Price, volatilities[index-1], previousPrice)
				}
				implied, err := ImpliedVolatility(tc.in, result.Price)
				if err != nil {
					t.Fatalf("ImpliedVolatility for price %.17g at volatility %.2f: %v", result.Price, volatility, err)
				}
				if index > 0 && implied <= previousIV {
					t.Fatalf("implied volatility did not increase with target price: %.17g after %.17g", implied, previousIV)
				}
				if math.Abs(implied-volatility) > 1e-7 {
					t.Fatalf("implied volatility %.17g did not recover %.2f within tolerance", implied, volatility)
				}
				previousPrice, previousIV = result.Price, implied
			}
		})
	}
}

func TestBoundedVerticalAndCondorPayoffsMatchKnotExtrema(t *testing.T) {
	checked := 0
	for i := int64(1); i <= 40; i++ {
		lower := float64(10 + 3*i)
		width := float64(1 + i%7)
		upper := lower + width
		quantity := 1 + i%3
		multiplier := 25 * (1 + i%4)
		longPremium := float64(i%7) * 0.25
		shortPremium := float64(i%5) * 0.5
		for _, option := range []OptionType{Call, Put} {
			for _, orientation := range []int64{1, -1} {
				structure := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
					{Option: option, Strike: lower, Quantity: orientation * quantity, Multiplier: multiplier, Premium: longPremium},
					{Option: option, Strike: upper, Quantity: -orientation * quantity, Multiplier: multiplier, Premium: shortPremium},
				}}
				assertPayoffProfileMatchesKnotExtrema(t, structure)
				checked++
			}
		}

		wing := float64(1 + i%4)
		strikes := [4]float64{lower, lower + wing, lower + 3*wing, lower + 4*wing}
		size := 1 + i%3
		condorMultiplier := 10 * (1 + i%5)
		premiums := [4]float64{float64(i%3) * 0.25, float64(i%5) * 0.5, float64(i%7) * 0.125, float64(i%4) * 0.75}
		for _, orientation := range []int64{1, -1} {
			structure := OptionStructure{Kind: IronCondor, Legs: []StructureLeg{
				{Option: Put, Strike: strikes[0], Quantity: orientation * size, Multiplier: condorMultiplier, Premium: premiums[0]},
				{Option: Put, Strike: strikes[1], Quantity: -orientation * size, Multiplier: condorMultiplier, Premium: premiums[1]},
				{Option: Call, Strike: strikes[2], Quantity: -orientation * size, Multiplier: condorMultiplier, Premium: premiums[2]},
				{Option: Call, Strike: strikes[3], Quantity: orientation * size, Multiplier: condorMultiplier, Premium: premiums[3]},
			}}
			assertPayoffProfileMatchesKnotExtrema(t, structure)
			checked++
		}
	}
	if checked != 240 {
		t.Fatalf("checked %d bounded multi-leg structures, want 240", checked)
	}
}

func assertPayoffProfileMatchesKnotExtrema(t *testing.T, structure OptionStructure) {
	t.Helper()
	profile, err := AnalyzeExpirationPayoff(structure)
	if err != nil {
		t.Fatalf("AnalyzeExpirationPayoff(%+v): %v", structure, err)
	}
	if profile.MaxProfit.Unbounded || profile.MaxLoss.Unbounded || !finite(profile.MaxProfit.Value) || !finite(profile.MaxLoss.Value) {
		t.Fatalf("defined-risk structure has nonfinite bounds: %+v", profile)
	}

	knots := make([]float64, 0, len(structure.Legs)+1)
	knots = append(knots, 0)
	for _, leg := range structure.Legs {
		knots = append(knots, leg.Strike)
	}
	maximumStrike := 0.0
	for _, knot := range knots {
		maximumStrike = math.Max(maximumStrike, knot)
	}
	knots = append(knots, maximumStrike+100)
	minimum, maximum := math.Inf(1), math.Inf(-1)
	for _, terminalSpot := range knots {
		got, err := PayoffAtExpiration(structure, terminalSpot)
		if err != nil || !finite(got) {
			t.Fatalf("PayoffAtExpiration(%g) = %g, %v", terminalSpot, got, err)
		}
		want := directPayoffReference(structure, terminalSpot)
		scale := directPayoffScale(structure, terminalSpot)
		if math.Abs(got-want) > propertyTolerance(scale) {
			t.Fatalf("payoff at %g = %.17g, direct leg sum %.17g (scale=%g)", terminalSpot, got, want, scale)
		}
		minimum = math.Min(minimum, want)
		maximum = math.Max(maximum, want)
	}
	profileScale := math.Abs(minimum) + math.Abs(maximum)
	if !approximatelyEqual(profile.MaxLoss.Value, minimum, profileScale) || !approximatelyEqual(profile.MaxProfit.Value, maximum, profileScale) {
		t.Fatalf("reported payoff bounds %+v differ from independent knot extrema [%g,%g]", profile, minimum, maximum)
	}
}

func directPayoffReference(structure OptionStructure, terminalSpot float64) float64 {
	var total float64
	for _, leg := range structure.Legs {
		intrinsic := math.Max(terminalSpot-leg.Strike, 0)
		if leg.Option == Put {
			intrinsic = math.Max(leg.Strike-terminalSpot, 0)
		}
		total += float64(leg.Quantity) * float64(leg.Multiplier) * (intrinsic - leg.Premium)
	}
	return total
}

func directPayoffScale(structure OptionStructure, terminalSpot float64) float64 {
	var scale float64
	for _, leg := range structure.Legs {
		intrinsic := math.Max(terminalSpot-leg.Strike, 0)
		if leg.Option == Put {
			intrinsic = math.Max(leg.Strike-terminalSpot, 0)
		}
		scale += math.Abs(float64(leg.Quantity) * float64(leg.Multiplier) * (intrinsic - leg.Premium))
	}
	return scale
}

func approximatelyEqual(got, want, scale float64) bool {
	return math.Abs(got-want) <= propertyTolerance(scale)
}

func propertyTolerance(scale float64) float64 {
	return 64*(math.Nextafter(1, 2)-1)*scale + 128*math.SmallestNonzeroFloat64
}
