package pricing

import (
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"
)

func TestExpirationPayoffProfiles(t *testing.T) {
	tests := []struct {
		name            string
		structure       OptionStructure
		maxProfit       float64
		profitUnbounded bool
		maxLoss         float64
		lossUnbounded   bool
		breakEvens      []BreakEvenRegion
		payoffs         map[float64]float64
	}{
		{
			name: "call debit vertical",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Premium: 4},
				{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Premium: 1},
			}},
			maxProfit: 700, maxLoss: -300,
			breakEvens: []BreakEvenRegion{{LowerSpot: 103, UpperSpot: 103}},
			payoffs:    map[float64]float64{0: -300, 100: -300, 103: 0, 110: 700, 150: 700},
		},
		{
			name: "put debit vertical",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Put, Strike: 110, Quantity: 1, Multiplier: 100, Premium: 5},
				{Option: Put, Strike: 100, Quantity: -1, Multiplier: 100, Premium: 2},
			}},
			maxProfit: 700, maxLoss: -300,
			breakEvens: []BreakEvenRegion{{LowerSpot: 107, UpperSpot: 107}},
			payoffs:    map[float64]float64{0: 700, 100: 700, 107: 0, 110: -300, 150: -300},
		},
		{
			name: "call credit vertical",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Call, Strike: 100, Quantity: -1, Multiplier: 100, Premium: 5},
				{Option: Call, Strike: 110, Quantity: 1, Multiplier: 100, Premium: 2},
			}},
			maxProfit: 300, maxLoss: -700,
			breakEvens: []BreakEvenRegion{{LowerSpot: 103, UpperSpot: 103}},
			payoffs:    map[float64]float64{0: 300, 100: 300, 103: 0, 110: -700, 150: -700},
		},
		{
			name: "short iron condor",
			structure: OptionStructure{Kind: IronCondor, Legs: []StructureLeg{
				{Option: Put, Strike: 90, Quantity: 1, Multiplier: 100, Premium: 1},
				{Option: Put, Strike: 95, Quantity: -1, Multiplier: 100, Premium: 3},
				{Option: Call, Strike: 105, Quantity: -1, Multiplier: 100, Premium: 3},
				{Option: Call, Strike: 110, Quantity: 1, Multiplier: 100, Premium: 1},
			}},
			maxProfit: 400, maxLoss: -100,
			breakEvens: []BreakEvenRegion{{LowerSpot: 91, UpperSpot: 91}, {LowerSpot: 109, UpperSpot: 109}},
			payoffs:    map[float64]float64{0: -100, 91: 0, 95: 400, 100: 400, 105: 400, 109: 0, 120: -100},
		},
		{
			name: "long iron condor",
			structure: OptionStructure{Kind: IronCondor, Legs: []StructureLeg{
				{Option: Put, Strike: 90, Quantity: -1, Multiplier: 100, Premium: 1},
				{Option: Put, Strike: 95, Quantity: 1, Multiplier: 100, Premium: 3},
				{Option: Call, Strike: 105, Quantity: 1, Multiplier: 100, Premium: 3},
				{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Premium: 1},
			}},
			maxProfit: 100, maxLoss: -400,
			breakEvens: []BreakEvenRegion{{LowerSpot: 91, UpperSpot: 91}, {LowerSpot: 109, UpperSpot: 109}},
			payoffs:    map[float64]float64{0: 100, 91: 0, 95: -400, 100: -400, 105: -400, 109: 0, 120: 100},
		},
		{
			name: "long straddle has unbounded upside",
			structure: OptionStructure{Kind: Straddle, Legs: []StructureLeg{
				{Option: Put, Strike: 100, Quantity: 1, Multiplier: 100, Premium: 2},
				{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Premium: 3},
			}},
			maxProfit: 0, profitUnbounded: true, maxLoss: -500,
			breakEvens: []BreakEvenRegion{{LowerSpot: 95, UpperSpot: 95}, {LowerSpot: 105, UpperSpot: 105}},
			payoffs:    map[float64]float64{0: 9500, 95: 0, 100: -500, 105: 0, 150: 4_500},
		},
		{
			name: "short strangle has unbounded downside",
			structure: OptionStructure{Kind: Strangle, Legs: []StructureLeg{
				{Option: Put, Strike: 90, Quantity: -1, Multiplier: 100, Premium: 2},
				{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Premium: 3},
			}},
			maxProfit: 500, maxLoss: 0, lossUnbounded: true,
			breakEvens: []BreakEvenRegion{{LowerSpot: 85, UpperSpot: 85}, {LowerSpot: 115, UpperSpot: 115}},
			payoffs:    map[float64]float64{0: -8_500, 85: 0, 90: 500, 100: 500, 110: 500, 115: 0, 150: -3_500},
		},
		{
			name: "flat lower break-even region",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100},
				{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100},
			}},
			maxProfit: 1_000, maxLoss: 0,
			breakEvens: []BreakEvenRegion{{LowerSpot: 0, UpperSpot: 100}},
			payoffs:    map[float64]float64{0: 0, 100: 0, 105: 500, 110: 1_000},
		},
		{
			name: "flat unbounded upper break-even region",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Premium: 10},
				{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100},
			}},
			maxProfit: 0, maxLoss: -1_000,
			breakEvens: []BreakEvenRegion{{LowerSpot: 110, UpperUnbounded: true}},
			payoffs:    map[float64]float64{0: -1_000, 100: -1_000, 110: 0, 150: 0},
		},
		{
			name: "debit above width guarantees a loss",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Premium: 14},
				{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100},
			}},
			maxProfit: -400, maxLoss: -1_400, breakEvens: []BreakEvenRegion{},
			payoffs: map[float64]float64{0: -1_400, 100: -1_400, 110: -400, 150: -400},
		},
		{
			name: "credit above width guarantees a gain",
			structure: OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
				{Option: Call, Strike: 100, Quantity: -1, Multiplier: 100, Premium: 20},
				{Option: Call, Strike: 110, Quantity: 1, Multiplier: 100},
			}},
			maxProfit: 2_000, maxLoss: 1_000, breakEvens: []BreakEvenRegion{},
			payoffs: map[float64]float64{0: 2_000, 100: 2_000, 110: 1_000, 150: 1_000},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := AnalyzeExpirationPayoff(test.structure)
			if err != nil {
				t.Fatal(err)
			}
			if got.MaxProfit.Unbounded != test.profitUnbounded || (!test.profitUnbounded && !closeTo(got.MaxProfit.Value, test.maxProfit, 1e-10)) {
				t.Errorf("max profit = %+v, want unbounded=%v value=%g", got.MaxProfit, test.profitUnbounded, test.maxProfit)
			}
			if got.MaxLoss.Unbounded != test.lossUnbounded || (!test.lossUnbounded && !closeTo(got.MaxLoss.Value, test.maxLoss, 1e-10)) {
				t.Errorf("max loss = %+v, want unbounded=%v value=%g", got.MaxLoss, test.lossUnbounded, test.maxLoss)
			}
			if !reflect.DeepEqual(got.BreakEvenRegions, test.breakEvens) {
				t.Errorf("break-even regions = %+v, want %+v", got.BreakEvenRegions, test.breakEvens)
			}
			for spot, want := range test.payoffs {
				payoff, payoffErr := PayoffAtExpiration(test.structure, spot)
				if payoffErr != nil || !closeTo(payoff, want, 1e-10) {
					t.Errorf("payoff(%g) = %.12g, %v; want %.12g", spot, payoff, payoffErr, want)
				}
			}
		})
	}
}

func TestAnalyzeStructureNetGreeksAndModelValue(t *testing.T) {
	structure := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
		{Option: Call, Strike: 110, Quantity: -2, Multiplier: 100, Premium: 4, Volatility: .25},
		{Option: Call, Strike: 100, Quantity: 2, Multiplier: 100, Premium: 8, Volatility: .2},
	}}
	market := StructureMarket{Spot: 105, Years: .5, Rate: .03, DividendYield: .01}
	got, err := AnalyzeStructure(structure, market)
	if err != nil || got.NetGreeks == nil {
		t.Fatalf("AnalyzeStructure = %+v, %v", got, err)
	}
	var wantPrice float64
	want := StructureGreeks{}
	for _, leg := range structure.Legs {
		model, calculateErr := Calculate(Inputs{
			Option: leg.Option, Spot: market.Spot, Strike: leg.Strike, Years: market.Years,
			Rate: market.Rate, DividendYield: market.DividendYield, Volatility: leg.Volatility,
		})
		if calculateErr != nil {
			t.Fatal(calculateErr)
		}
		scale := float64(leg.Quantity * leg.Multiplier)
		wantPrice += model.Price * scale
		want.Delta += model.Delta * scale
		want.Gamma += model.Gamma * scale
		want.Vega += model.Vega * scale
		want.Theta += model.Theta * scale
		want.Rho += model.Rho * scale
	}
	if !closeTo(got.NetModelValue, wantPrice, 1e-12) || !reflect.DeepEqual(*got.NetGreeks, want) {
		t.Fatalf("net model output = %+v; want value %.12g Greeks %+v", got, wantPrice, want)
	}

	const step = 1e-3
	up, down := market, market
	up.Spot += step
	down.Spot -= step
	valueUp, err := AnalyzeStructure(structure, up)
	if err != nil {
		t.Fatal(err)
	}
	valueDown, err := AnalyzeStructure(structure, down)
	if err != nil {
		t.Fatal(err)
	}
	finiteDifferenceDelta := (valueUp.NetModelValue - valueDown.NetModelValue) / (2 * step)
	if math.Abs(finiteDifferenceDelta-got.NetGreeks.Delta) > 1e-7 {
		t.Fatalf("net delta %.12g differs from finite difference %.12g", got.NetGreeks.Delta, finiteDifferenceDelta)
	}
}

func TestAnalyzeStructureAcceptsExtendedVolatilityDomain(t *testing.T) {
	market := StructureMarket{Spot: 100, Years: 1, Rate: .03, DividendYield: .01}
	for _, volatility := range []float64{1.5, 3.0, 5.0} {
		structure := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
			{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Volatility: volatility},
			{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Volatility: volatility},
		}}
		result, err := AnalyzeStructure(structure, market)
		if err != nil || result.NetGreeks == nil || !finite(result.NetModelValue) {
			t.Errorf("AnalyzeStructure at %.1f volatility = %+v, %v", volatility, result, err)
		}
	}

	tooHigh := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
		{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Volatility: 5.01},
		{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Volatility: 5.01},
	}}
	if result, err := AnalyzeStructure(tooHigh, market); !errors.Is(err, ErrInvalidStructure) {
		t.Fatalf("structure volatility above 5.0 accepted: %+v, %v", result, err)
	}
}

func TestAnalyzeStructureExpiryKeepsIntrinsicValueAndNoGreeks(t *testing.T) {
	structure := OptionStructure{Kind: Strangle, Legs: []StructureLeg{
		{Option: Put, Strike: 90, Quantity: 1, Multiplier: 100, Premium: 2, Volatility: .2},
		{Option: Call, Strike: 110, Quantity: 1, Multiplier: 100, Premium: 3, Volatility: .25},
	}}
	result, err := AnalyzeStructure(structure, StructureMarket{Spot: 120, Years: 0, Rate: .03, DividendYield: .01})
	if err != nil || result.NetGreeks != nil || !closeTo(result.NetModelValue, 1_000, 1e-12) {
		t.Fatalf("expiry structure result = %+v, %v", result, err)
	}
}

func TestStructureValidationAndNumericalEdges(t *testing.T) {
	valid := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
		{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Premium: 2, Volatility: .2},
		{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Premium: 1, Volatility: .2},
	}}
	invalidStructures := []OptionStructure{
		{Kind: VerticalSpread, Legs: valid.Legs[:1]},
		{Kind: VerticalSpread, Legs: []StructureLeg{valid.Legs[0], {Option: Put, Strike: 110, Quantity: -1, Multiplier: 100}}},
		{Kind: VerticalSpread, Legs: []StructureLeg{valid.Legs[0], {Option: Call, Strike: 100, Quantity: -1, Multiplier: 100}}},
		{Kind: VerticalSpread, Legs: []StructureLeg{valid.Legs[0], {Option: Call, Strike: 110, Quantity: -2, Multiplier: 100}}},
		{Kind: VerticalSpread, Legs: []StructureLeg{valid.Legs[0], {Option: Call, Strike: 110, Quantity: -1, Multiplier: 50}}},
		{Kind: "unknown", Legs: valid.Legs},
		{Kind: Straddle, Legs: []StructureLeg{{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100}, {Option: Put, Strike: 100, Quantity: -1, Multiplier: 100}}},
		{Kind: Strangle, Legs: []StructureLeg{{Option: Call, Strike: 90, Quantity: 1, Multiplier: 100}, {Option: Put, Strike: 100, Quantity: 1, Multiplier: 100}}},
	}
	for i, structure := range invalidStructures {
		if _, err := AnalyzeExpirationPayoff(structure); !errors.Is(err, ErrInvalidStructure) {
			t.Errorf("invalid shape %d error = %v", i, err)
		}
	}
	for name, mutate := range map[string]func(*OptionStructure){
		"nonfinite premium":  func(s *OptionStructure) { s.Legs[0].Premium = math.NaN() },
		"premium over bound": func(s *OptionStructure) { s.Legs[0].Premium = maxStructurePremium + 1 },
		"negative strike":    func(s *OptionStructure) { s.Legs[0].Strike = -.1 },
		"zero quantity":      func(s *OptionStructure) { s.Legs[0].Quantity = 0 },
		"oversized quantity": func(s *OptionStructure) { s.Legs[0].Quantity = maxStructureSize + 1 },
		"zero multiplier":    func(s *OptionStructure) { s.Legs[0].Multiplier = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			structure := cloneStructure(valid)
			mutate(&structure)
			if _, err := AnalyzeExpirationPayoff(structure); !errors.Is(err, ErrInvalidStructure) {
				t.Fatalf("invalid numeric input error = %v", err)
			}
		})
	}
	for _, spot := range []float64{-1, math.NaN(), math.Inf(1)} {
		if _, err := PayoffAtExpiration(valid, spot); !errors.Is(err, ErrModelDomain) {
			t.Errorf("invalid terminal spot %v error = %v", spot, err)
		}
	}
	zeroVolatility := cloneStructure(valid)
	zeroVolatility.Legs[0].Volatility = 0
	if _, err := AnalyzeStructure(zeroVolatility, StructureMarket{Spot: 100, Years: 1, Rate: 0, DividendYield: 0}); !errors.Is(err, ErrInvalidStructure) {
		t.Errorf("zero leg volatility error = %v", err)
	}
	for _, market := range []StructureMarket{{Spot: 0}, {Spot: 100, Years: 11}, {Spot: 100, Years: 1, Rate: math.NaN()}} {
		if _, err := AnalyzeStructure(valid, market); !errors.Is(err, ErrModelDomain) {
			t.Errorf("invalid market %+v error = %v", market, err)
		}
	}
}

func TestAnalyzeStructureRejectsNonFiniteMarketFields(t *testing.T) {
	structure := OptionStructure{Kind: VerticalSpread, Legs: []StructureLeg{
		{Option: Call, Strike: 100, Quantity: 1, Multiplier: 100, Volatility: .2},
		{Option: Call, Strike: 110, Quantity: -1, Multiplier: 100, Volatility: .2},
	}}
	baseMarket := StructureMarket{Spot: 100, Years: 1, Rate: .03, DividendYield: .01}
	fields := []struct {
		name  string
		write func(*StructureMarket, float64)
	}{
		{name: "spot", write: func(market *StructureMarket, value float64) { market.Spot = value }},
		{name: "years", write: func(market *StructureMarket, value float64) { market.Years = value }},
		{name: "rate", write: func(market *StructureMarket, value float64) { market.Rate = value }},
		{name: "dividend_yield", write: func(market *StructureMarket, value float64) { market.DividendYield = value }},
	}
	invalidValues := []struct {
		name  string
		value float64
	}{
		{name: "nan", value: math.NaN()},
		{name: "positive_infinity", value: math.Inf(1)},
		{name: "negative_infinity", value: math.Inf(-1)},
	}

	for _, field := range fields {
		for _, invalid := range invalidValues {
			t.Run(field.name+"/"+invalid.name, func(t *testing.T) {
				market := baseMarket
				field.write(&market, invalid.value)
				got, err := AnalyzeStructure(structure, market)
				if !errors.Is(err, ErrModelDomain) {
					t.Fatalf("AnalyzeStructure accepted nonfinite %s=%v: %+v, %v", field.name, invalid.value, got, err)
				}
				if !reflect.DeepEqual(got, StructureAnalysis{}) {
					t.Fatalf("AnalyzeStructure returned partial output for nonfinite %s=%v: %+v", field.name, invalid.value, got)
				}
			})
		}
	}
}

func TestAnalyzeStructureDoesNotMutateInputsAndIsConcurrentDeterministic(t *testing.T) {
	structure := OptionStructure{Kind: IronCondor, Legs: []StructureLeg{
		{Option: Put, Strike: 90, Quantity: 1, Multiplier: 100, Premium: 1, Volatility: .2},
		{Option: Call, Strike: 110, Quantity: 1, Multiplier: 100, Premium: 1, Volatility: .2},
		{Option: Put, Strike: 95, Quantity: -1, Multiplier: 100, Premium: 3, Volatility: .22},
		{Option: Call, Strike: 105, Quantity: -1, Multiplier: 100, Premium: 3, Volatility: .24},
	}}
	before := cloneStructure(structure)
	market := StructureMarket{Spot: 100, Years: .5, Rate: .03, DividendYield: .01}
	want, err := AnalyzeStructure(structure, market)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(structure, before) {
		t.Fatal("AnalyzeStructure mutated caller leg order or values")
	}

	const workers = 20
	results := make(chan StructureAnalysis, workers)
	errorsCh := make(chan error, workers)
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			got, analyzeErr := AnalyzeStructure(structure, market)
			if analyzeErr != nil {
				errorsCh <- analyzeErr
				return
			}
			results <- got
		}()
	}
	group.Wait()
	close(results)
	close(errorsCh)
	for err := range errorsCh {
		t.Error(err)
	}
	for got := range results {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("concurrent result %+v differs from reference %+v", got, want)
		}
	}
}

func cloneStructure(source OptionStructure) OptionStructure {
	return OptionStructure{Kind: source.Kind, Legs: append([]StructureLeg(nil), source.Legs...)}
}

func closeTo(got, want, tolerance float64) bool { return math.Abs(got-want) <= tolerance }
