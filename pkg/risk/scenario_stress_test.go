package risk

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"gelt/pkg/pricing"
)

func optionStressFixture() OptionStressInput {
	asOf := time.Date(2026, time.January, 2, 15, 0, 0, 0, time.UTC)
	firstExpiry := asOf.Add(90 * 24 * time.Hour)
	secondExpiry := asOf.Add(180 * 24 * time.Hour)
	return OptionStressInput{
		Underlying: "FICT", AsOf: asOf, Spot: 100, RiskFreeRate: .03, DividendYield: .01,
		Positions: []OptionStressPosition{
			{ID: "call-90", OptionType: pricing.Call, Strike: 90, Expiration: firstExpiry, Quantity: 2, Multiplier: 100, ImpliedVolatility: .3},
			{ID: "call-100", OptionType: pricing.Call, Strike: 100, Expiration: firstExpiry, Quantity: -1, Multiplier: 100, ImpliedVolatility: .2},
			{ID: "put-100-first", OptionType: pricing.Put, Strike: 100, Expiration: firstExpiry, Quantity: 1, Multiplier: 100, ImpliedVolatility: .25},
			{ID: "put-100-later", OptionType: pricing.Put, Strike: 100, Expiration: secondExpiry, Quantity: -1, Multiplier: 100, ImpliedVolatility: .4},
		},
		Grid: OptionStressGrid{
			SpotMultipliers:  []float64{1.1, .9, 1},
			VolatilityShifts: []float64{0, .1, -.1},
			DecayDays:        []float64{30, 0},
		},
	}
}

func stressScenarioIndex(report OptionStressReport, spotMultiplier, volShift, decayDays float64) int {
	for index, scenario := range report.Scenarios {
		if scenario.SpotMultiplier == spotMultiplier && scenario.VolatilityShift == volShift && scenario.DecayDays == decayDays {
			return index
		}
	}
	return -1
}

func TestAnalyzeOptionStressProducesSortedGridAndModelValueChange(t *testing.T) {
	input := optionStressFixture()
	report, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	if report.DataBasis != "caller_supplied_unverified" || report.Underlying != "FICT" || report.PositionCount != 4 || report.Reference.Spot != input.Spot {
		t.Fatalf("unexpected report identity: %+v", report)
	}
	if len(report.Scenarios) != 18 {
		t.Fatalf("scenario count = %d, want 18", len(report.Scenarios))
	}
	for i := 1; i < len(report.Scenarios); i++ {
		prior, current := report.Scenarios[i-1], report.Scenarios[i]
		ordered := prior.SpotMultiplier < current.SpotMultiplier ||
			(prior.SpotMultiplier == current.SpotMultiplier && prior.VolatilityShift < current.VolatilityShift) ||
			(prior.SpotMultiplier == current.SpotMultiplier && prior.VolatilityShift == current.VolatilityShift && prior.DecayDays < current.DecayDays)
		if !ordered {
			t.Fatalf("scenario order is not canonical at %d: %+v then %+v", i, prior, current)
		}
	}
	base := report.Scenarios[stressScenarioIndex(report, 1, 0, 0)]
	if base.NetModelValue == nil || report.Reference.Valuation.NetModelValue == nil || base.NetValueChange == nil || *base.NetValueChange != 0 {
		t.Fatalf("base grid cell should equal reference: %+v", base)
	}
	if *base.NetModelValue != *report.Reference.Valuation.NetModelValue || base.NetGreeks == nil || base.ModelValueStatus != "complete" {
		t.Fatalf("base scenario differs from reference: %+v / %+v", base, report.Reference)
	}

	wantValue := 0.0
	wantGreeks := OptionStressGreeks{}
	for _, position := range input.Positions {
		years := position.Expiration.Sub(input.AsOf).Hours() / 24 / 365
		model, modelErr := pricing.Calculate(pricing.Inputs{
			Option: position.OptionType, Spot: input.Spot, Strike: position.Strike,
			Years: years, Rate: input.RiskFreeRate, DividendYield: input.DividendYield,
			Volatility: position.ImpliedVolatility,
		})
		if modelErr != nil {
			t.Fatal(modelErr)
		}
		scale := float64(position.Quantity * position.Multiplier)
		wantValue += model.Price * scale
		wantGreeks.Delta += model.Delta * scale
		wantGreeks.Gamma += model.Gamma * scale
		wantGreeks.Theta += model.Theta * scale
		wantGreeks.Vega += model.Vega * scale
		wantGreeks.Rho += model.Rho * scale
	}
	gotGreeks := report.Reference.Valuation.NetGreeks
	if math.Abs(*report.Reference.Valuation.NetModelValue-wantValue) > 1e-12 || gotGreeks == nil {
		t.Fatalf("reference value/Greeks = %g/%+v, want %g/%+v", *report.Reference.Valuation.NetModelValue, gotGreeks, wantValue, wantGreeks)
	}
	for _, pair := range [][2]float64{
		{gotGreeks.Delta, wantGreeks.Delta}, {gotGreeks.Gamma, wantGreeks.Gamma},
		{gotGreeks.Theta, wantGreeks.Theta}, {gotGreeks.Vega, wantGreeks.Vega}, {gotGreeks.Rho, wantGreeks.Rho},
	} {
		if math.Abs(pair[0]-pair[1]) > 1e-12*math.Max(1, math.Abs(pair[1])) {
			t.Fatalf("reference Greeks = %+v, want within float tolerance of %+v", gotGreeks, wantGreeks)
		}
	}
	if base.ValueCoverage.RequiredCount != 4 || base.ValueCoverage.AvailableCount != 4 || len(base.Issues) != 0 {
		t.Fatalf("complete base coverage = %+v issues=%+v", base.ValueCoverage, base.Issues)
	}
}

func TestAnalyzeOptionStressNetValueRetainsResidualAfterCancellation(t *testing.T) {
	asOf := time.Date(2026, time.January, 2, 15, 0, 0, 0, time.UTC)
	expiration := asOf.Add(365 * 24 * time.Hour)
	input := OptionStressInput{
		Underlying: "FICT", AsOf: asOf, Spot: 900_000,
		Positions: []OptionStressPosition{
			{ID: "a-large-long", OptionType: pricing.Call, Strike: 0.01, Expiration: expiration, Quantity: maxPortfolioRiskQuantity, Multiplier: maxPortfolioRiskMultiplier, ImpliedVolatility: 0.01},
			{ID: "b-small-residual", OptionType: pricing.Call, Strike: 941_400, Expiration: expiration, Quantity: 1, Multiplier: 1, ImpliedVolatility: 0.01},
			{ID: "c-large-short", OptionType: pricing.Call, Strike: 0.01, Expiration: expiration, Quantity: -maxPortfolioRiskQuantity, Multiplier: maxPortfolioRiskMultiplier, ImpliedVolatility: 0.01},
		},
		Grid: OptionStressGrid{SpotMultipliers: []float64{1}, VolatilityShifts: []float64{0}, DecayDays: []float64{0}},
	}

	model, err := pricing.Calculate(pricing.Inputs{
		Option: pricing.Call, Spot: input.Spot, Strike: input.Positions[1].Strike,
		Years: 1, Volatility: 0.01,
	})
	if err != nil || model.Price <= 0 {
		t.Fatalf("residual position model price = %+v, err=%v", model, err)
	}
	large, err := pricing.Calculate(pricing.Inputs{
		Option: pricing.Call, Spot: input.Spot, Strike: input.Positions[0].Strike,
		Years: 1, Volatility: 0.01,
	})
	if err != nil || model.Price >= math.Nextafter(large.Price*1e8, math.Inf(1))-large.Price*1e8 {
		t.Fatalf("fixture residual %.17g is not below the large contribution's float spacing", model.Price)
	}
	report, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	got := report.Reference.Valuation.NetModelValue
	if got == nil || math.Abs(*got-model.Price) > 1e-12 {
		t.Fatalf("net model value = %v, want residual position value %.17g after cancellation", got, model.Price)
	}
}

func TestOptionStressIVSkewAndTermStructureAreDescriptiveAndUnweighted(t *testing.T) {
	input := optionStressFixture()
	// A second lot for a surface point does not overweight the IV observation.
	duplicate := input.Positions[0]
	duplicate.ID = "same-contract-extra-lot"
	duplicate.Quantity = -1
	input.Positions = append(input.Positions, duplicate)
	report, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics := report.Diagnostics
	if len(diagnostics.Skew) != 3 {
		t.Fatalf("skew group count = %d, want call and put groups across two expirations", len(diagnostics.Skew))
	}
	call := diagnostics.Skew[0]
	if call.OptionType != pricing.Call || call.DistinctStrikeCount != 2 || call.MinimumIV != .2 || call.MedianIV != .25 || call.MaximumIV != .3 || call.SlopePerLogMoneyness == nil || *call.SlopePerLogMoneyness >= 0 || call.Status != "available" {
		t.Fatalf("call skew = %+v", call)
	}
	put := diagnostics.Skew[2]
	if put.OptionType != pricing.Put || put.DistinctStrikeCount != 1 || put.SlopePerLogMoneyness != nil || put.Status != "insufficient_strikes" {
		t.Fatalf("single-strike put skew must be unavailable: %+v", put)
	}
	term := diagnostics.TermStructure
	if len(term.Points) != 2 || term.SlopePerYear == nil || term.Status != "available" {
		t.Fatalf("term structure = %+v", term)
	}
	if term.Points[0].ObservationCount != 3 || term.Points[0].MedianIV != .25 || term.Points[1].ObservationCount != 1 || term.Points[1].MedianIV != .4 {
		t.Fatalf("term points should count unique contracts once: %+v", term.Points)
	}
	if *term.SlopePerYear <= 0 {
		t.Fatalf("median supplied IV rises by expiry in the fixture; slope=%g", *term.SlopePerYear)
	}
}

func TestOptionStressDiagnosticsLeaveSlopeUnavailableWhenCoordinatesCollapse(t *testing.T) {
	if _, available := optionStressLinearSlope([]optionStressLinearPoint{{x: 1, y: .2}, {x: 1, y: .3}}); available {
		t.Fatal("zero-variance regression coordinates must not produce a fabricated zero slope")
	}

	input := optionStressFixture()
	input.Positions = input.Positions[:2]
	input.Positions[0].Expiration = input.AsOf.Add(9 * 365 * 24 * time.Hour)
	input.Positions[1].Expiration = input.Positions[0].Expiration.Add(time.Nanosecond)
	input.Grid = OptionStressGrid{SpotMultipliers: []float64{1}, VolatilityShifts: []float64{0}, DecayDays: []float64{0}}
	report, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	term := report.Diagnostics.TermStructure
	if len(term.Points) != 2 || term.SlopePerYear != nil || term.Status != "insufficient_time_resolution" {
		t.Fatalf("term points that collapse at float precision must leave slope unavailable: %+v", term)
	}
}

func TestOptionStressUnavailableDomainsAndExactExpiration(t *testing.T) {
	input := optionStressFixture()
	input.Positions = input.Positions[:1]
	input.Positions[0].ImpliedVolatility = 5.0
	input.Grid = OptionStressGrid{
		SpotMultipliers: []float64{1, 10}, VolatilityShifts: []float64{0, 1}, DecayDays: []float64{0, 90, 91},
	}
	input.Positions[0].Expiration = input.AsOf.Add(90 * 24 * time.Hour)
	input.Spot = 200_000
	report, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	byShock := func(spotMultiplier, shift, decay float64) OptionStressScenario {
		t.Helper()
		index := stressScenarioIndex(report, spotMultiplier, shift, decay)
		if index < 0 {
			t.Fatalf("scenario not found: %g/%g/%g", spotMultiplier, shift, decay)
		}
		return report.Scenarios[index]
	}
	volUnavailable := byShock(1, 1, 0)
	if volUnavailable.NetModelValue != nil || volUnavailable.NetValueChange != nil || volUnavailable.ValueCoverage.AvailableCount != 0 || len(volUnavailable.Issues) == 0 || volUnavailable.Issues[0].Reason != OptionStressVolOutsideDomain {
		t.Fatalf("out-of-domain shocked IV was invented: %+v", volUnavailable)
	}
	spotUnavailable := byShock(10, 0, 0)
	if spotUnavailable.NetModelValue != nil || len(spotUnavailable.Issues) == 0 || spotUnavailable.Issues[0].Reason != OptionStressSpotOutsideDomain {
		t.Fatalf("out-of-domain shocked spot was invented: %+v", spotUnavailable)
	}
	expiry := byShock(1, 1, 90)
	wantIntrinsic := math.Max(input.Spot-input.Positions[0].Strike, 0) * float64(input.Positions[0].Quantity*input.Positions[0].Multiplier)
	// The +1.0 IV shock exceeds the model ceiling, but has no effect on expiry
	// intrinsic value; only Greeks remain unavailable at exact expiration.
	if expiry.NetModelValue == nil || *expiry.NetModelValue != wantIntrinsic || expiry.NetGreeks != nil || expiry.ModelValueStatus != "complete" ||
		expiry.GreeksCoverage.AvailableCount != 0 || len(expiry.GreeksCoverage.MissingPositionIDs) != 1 || expiry.GreeksCoverage.MissingPositionIDs[0] != input.Positions[0].ID ||
		len(expiry.Issues) != 1 || expiry.Issues[0].Reason != OptionStressGreeksAtExpiration {
		t.Fatalf("expiry should retain intrinsic value and disclose unavailable Greeks: %+v", expiry)
	}
	pastExpiry := byShock(1, 0, 91)
	if pastExpiry.NetModelValue != nil || pastExpiry.NetGreeks != nil || pastExpiry.ValueCoverage.MissingPositionIDs[0] != input.Positions[0].ID || pastExpiry.Issues[0].Reason != OptionStressBeyondExpiration {
		t.Fatalf("scenario crossing expiration should be unavailable: %+v", pastExpiry)
	}
}

func TestOptionStressAcceptsExtendedIVDomainAndKeepsShockAxisBounds(t *testing.T) {
	for _, volatility := range []float64{1.5, 3.0, 5.0} {
		t.Run(strconv.FormatFloat(volatility, 'f', 1, 64), func(t *testing.T) {
			input := optionStressFixture()
			input.Positions = input.Positions[:1]
			input.Positions[0].ImpliedVolatility = volatility
			input.Grid = OptionStressGrid{
				SpotMultipliers: []float64{1}, VolatilityShifts: []float64{-1, 0, 1}, DecayDays: []float64{0},
			}
			report, err := AnalyzeOptionStress(input)
			if err != nil {
				t.Fatalf("AnalyzeOptionStress at %.1f IV: %v", volatility, err)
			}
			if report.Diagnostics.Skew[0].MinimumIV != volatility || report.Diagnostics.Skew[0].MaximumIV != volatility ||
				report.Diagnostics.TermStructure.Points[0].MinimumIV != volatility || report.Diagnostics.TermStructure.Points[0].MaximumIV != volatility {
				t.Fatalf("diagnostics did not preserve supplied %.1f IV: %+v", volatility, report.Diagnostics)
			}
			if report.Reference.Valuation.NetModelValue == nil || report.Reference.Valuation.NetGreeks == nil {
				t.Fatalf("reference valuation unavailable at valid %.1f IV: %+v", volatility, report.Reference.Valuation)
			}
			for _, shift := range []float64{-1.0, 0, 1.0} {
				scenarioIndex := stressScenarioIndex(report, 1, shift, 0)
				if scenarioIndex < 0 {
					t.Fatalf("scenario %.1f not found in %d scenarios", shift, len(report.Scenarios))
				}
				scenario := report.Scenarios[scenarioIndex]
				if volatility+shift <= maxOptionStressVolatility {
					if scenario.NetModelValue == nil || scenario.NetGreeks == nil {
						t.Errorf("valid %.1f IV plus %.1f shift unavailable: %+v", volatility, shift, scenario)
					}
				} else if scenario.NetModelValue != nil || scenario.NetGreeks != nil || len(scenario.Issues) == 0 || scenario.Issues[0].Reason != OptionStressVolOutsideDomain {
					t.Errorf("IV %.1f plus %.1f exceeded the model bound without an unavailable state: %+v", volatility, shift, scenario)
				}
			}
		})
	}

	input := optionStressFixture()
	input.Grid.VolatilityShifts = []float64{1.01}
	if _, err := AnalyzeOptionStress(input); !errors.Is(err, ErrInvalidOptionStressInput) {
		t.Fatalf("additive IV shock outside unchanged [-1,1] axis was accepted: %v", err)
	}
}

func TestOptionStressReportsTimeDomainUnavailableWithoutDroppingOtherMetrics(t *testing.T) {
	input := optionStressFixture()
	input.Positions = input.Positions[:1]
	input.Positions[0].Expiration = input.AsOf.Add(10 * time.Second)
	input.Grid = OptionStressGrid{SpotMultipliers: []float64{1}, VolatilityShifts: []float64{0}, DecayDays: []float64{0}}
	report, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	if report.Reference.Valuation.NetModelValue != nil || report.Reference.Valuation.NetGreeks != nil || report.Reference.Valuation.Issues[0].Reason != OptionStressTimeOutsideDomain {
		t.Fatalf("positive maturity below model domain should be unavailable: %+v", report.Reference)
	}
}

func TestAnalyzeOptionStressRejectsInvalidAndUnboundedInputs(t *testing.T) {
	tests := map[string]func(*OptionStressInput){
		"empty positions":       func(input *OptionStressInput) { input.Positions = nil },
		"duplicate position ID": func(input *OptionStressInput) { input.Positions = append(input.Positions, input.Positions[0]) },
		"conflicting IV at surface point": func(input *OptionStressInput) {
			duplicate := input.Positions[0]
			duplicate.ID = "duplicate-contract"
			duplicate.ImpliedVolatility += .01
			input.Positions = append(input.Positions, duplicate)
		},
		"invalid option type":     func(input *OptionStressInput) { input.Positions[0].OptionType = "binary" },
		"zero quantity":           func(input *OptionStressInput) { input.Positions[0].Quantity = 0 },
		"excess quantity":         func(input *OptionStressInput) { input.Positions[0].Quantity = maxPortfolioRiskQuantity + 1 },
		"zero multiplier":         func(input *OptionStressInput) { input.Positions[0].Multiplier = 0 },
		"invalid volatility":      func(input *OptionStressInput) { input.Positions[0].ImpliedVolatility = 0 },
		"volatility above 5.0":    func(input *OptionStressInput) { input.Positions[0].ImpliedVolatility = 5.01 },
		"expiration before as-of": func(input *OptionStressInput) { input.Positions[0].Expiration = input.AsOf.Add(-time.Second) },
		"expiration beyond bound": func(input *OptionStressInput) { input.Positions[0].Expiration = input.AsOf.Add(3651 * 24 * time.Hour) },
		"missing spot axis":       func(input *OptionStressInput) { input.Grid.SpotMultipliers = nil },
		"duplicate spot axis":     func(input *OptionStressInput) { input.Grid.SpotMultipliers = []float64{1, 1} },
		"zero spot multiplier":    func(input *OptionStressInput) { input.Grid.SpotMultipliers = []float64{0} },
		"nonfinite vol shock":     func(input *OptionStressInput) { input.Grid.VolatilityShifts = []float64{math.NaN()} },
		"negative decay":          func(input *OptionStressInput) { input.Grid.DecayDays = []float64{-1} },
		"axis count limit": func(input *OptionStressInput) {
			input.Grid.DecayDays = make([]float64, maxOptionStressAxisValues+1)
			for i := range input.Grid.DecayDays {
				input.Grid.DecayDays[i] = float64(i)
			}
		},
		"position scenario product": func(input *OptionStressInput) {
			for i := 0; i < 35; i++ {
				position := input.Positions[0]
				position.ID = "extra-" + strconv.Itoa(i)
				input.Positions = append(input.Positions, position)
			}
			input.Grid.SpotMultipliers = []float64{.5, .6, .7, .8, .9, 1, 1.1, 1.2, 1.3}
			input.Grid.VolatilityShifts = []float64{-.4, -.3, -.2, -.1, 0, .1, .2, .3, .4}
			input.Grid.DecayDays = []float64{0, 10, 20, 30, 40, 50, 60, 70, 80}
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			input := optionStressFixture()
			mutate(&input)
			if _, err := AnalyzeOptionStress(input); !errors.Is(err, ErrInvalidOptionStressInput) {
				t.Fatalf("invalid input error = %v", err)
			}
		})
	}
	for name, mutate := range map[string]func(*OptionStressInput){
		"invalid spot":     func(input *OptionStressInput) { input.Spot = math.Inf(1) },
		"invalid rate":     func(input *OptionStressInput) { input.RiskFreeRate = math.NaN() },
		"invalid dividend": func(input *OptionStressInput) { input.DividendYield = -0.1 },
		"missing as-of":    func(input *OptionStressInput) { input.AsOf = time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			input := optionStressFixture()
			mutate(&input)
			if _, err := AnalyzeOptionStress(input); !errors.Is(err, ErrInvalidOptionStressInput) {
				t.Fatalf("invalid market input error = %v", err)
			}
		})
	}
}

func TestAnalyzeOptionStressDoesNotMutateAndIsConcurrentDeterministic(t *testing.T) {
	input := optionStressFixture()
	before := input
	before.Positions = append([]OptionStressPosition(nil), input.Positions...)
	before.Grid.SpotMultipliers = append([]float64(nil), input.Grid.SpotMultipliers...)
	before.Grid.VolatilityShifts = append([]float64(nil), input.Grid.VolatilityShifts...)
	before.Grid.DecayDays = append([]float64(nil), input.Grid.DecayDays...)
	want, err := AnalyzeOptionStress(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input, before) {
		t.Fatal("analysis mutated caller input")
	}
	const workers = 16
	results := make([]OptionStressReport, workers)
	errorsByWorker := make([]error, workers)
	var group sync.WaitGroup
	for index := range workers {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			results[index], errorsByWorker[index] = AnalyzeOptionStress(input)
		}(index)
	}
	group.Wait()
	for index := range workers {
		if errorsByWorker[index] != nil || !reflect.DeepEqual(results[index], want) {
			t.Fatalf("worker %d error=%v result differs from deterministic reference", index, errorsByWorker[index])
		}
	}
}
