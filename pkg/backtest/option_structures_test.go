package backtest

import (
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"gelt/pkg/pricing"
)

func optionStructureFixture() OptionStructureAnalyticsInput {
	first := analyticsTime(2)
	second := analyticsTime(3)
	expiration := time.Date(2027, time.July, 2, 15, 0, 0, 0, time.UTC)
	longCall := analyticsContract("FICT-C-100", pricing.Call, 100, expiration)
	shortCall := analyticsContract("FICT-C-110", pricing.Call, 110, expiration)
	positions := []OptionAnalyticsPosition{
		{ID: "long-100", Contract: longCall, Quantity: 1, EntryPremium: 4, EntryAt: first},
		{ID: "short-110", Contract: shortCall, Quantity: -1, EntryPremium: 1, EntryAt: second},
	}
	firstSnapshot := OptionChainSnapshot{AsOf: first, UnderlyingSpot: 100, Rate: .02, Quotes: []OptionAnalyticsQuote{
		structureModelQuote(longCall, first, 100, .02, .2),
	}}
	secondSnapshot := OptionChainSnapshot{AsOf: second, UnderlyingSpot: 102, Rate: .02, Quotes: []OptionAnalyticsQuote{
		structureModelQuote(longCall, second, 102, .02, .2),
		structureModelQuote(shortCall, second, 102, .02, .2),
	}}
	expirySnapshot := OptionChainSnapshot{AsOf: expiration, UnderlyingSpot: 107, Rate: .02, Quotes: []OptionAnalyticsQuote{
		analyticsQuote(longCall, 7, 0), analyticsQuote(shortCall, 0, 0),
	}}
	return OptionStructureAnalyticsInput{
		InitialEquity: 10_000,
		Positions:     positions,
		Structures: []OptionStructureDefinition{{
			ID: "call-debit", Kind: pricing.VerticalSpread,
			PositionIDs: []string{"short-110", "long-100"},
		}},
		Snapshots: []OptionChainSnapshot{firstSnapshot, secondSnapshot, expirySnapshot},
	}
}

func structureModelQuote(contract OptionAnalyticsContract, asOf time.Time, spot, rate, volatility float64) OptionAnalyticsQuote {
	model, err := pricing.Calculate(pricing.Inputs{
		Option: contract.Type, Spot: spot, Strike: contract.Strike,
		Years: contract.Expiration.Sub(asOf).Hours() / (24 * 365),
		Rate:  rate, Volatility: volatility,
	})
	if err != nil {
		panic(err)
	}
	return analyticsQuote(contract, model.Price, 0)
}

func TestAnalyzeOptionStructuresUsesHistoricalMarksAndKeepsUnavailableExplicit(t *testing.T) {
	input := optionStructureFixture()
	result, err := AnalyzeOptionStructures(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Structures) != 1 {
		t.Fatalf("structure count = %d, want 1", len(result.Structures))
	}
	structure := result.Structures[0]
	if structure.ID != "call-debit" || structure.Kind != pricing.VerticalSpread || !reflect.DeepEqual(structure.PositionIDs, []string{"long-100", "short-110"}) {
		t.Fatalf("structure identity/order = %+v", structure)
	}
	if structure.ExpirationPayoff.MaxProfit.Unbounded || structure.ExpirationPayoff.MaxProfit.Value != 700 ||
		structure.ExpirationPayoff.MaxLoss.Unbounded || structure.ExpirationPayoff.MaxLoss.Value != -300 ||
		!reflect.DeepEqual(structure.ExpirationPayoff.BreakEvenRegions, []pricing.BreakEvenRegion{{LowerSpot: 103, UpperSpot: 103}}) {
		t.Fatalf("expiration payoff = %+v", structure.ExpirationPayoff)
	}
	if len(structure.Marks) != 3 {
		t.Fatalf("mark count = %d, want 3", len(structure.Marks))
	}
	incomplete := structure.Marks[0]
	if incomplete.AvailableLegCount != 1 || incomplete.RequiredLegCount != 2 || incomplete.PricingStatus != OptionStructurePricingIncomplete ||
		incomplete.MarketValue != nil || incomplete.UnrealizedPnL != nil || incomplete.ModelValue != nil || incomplete.Greeks != nil {
		t.Fatalf("pre-entry mark filled unavailable aggregate: %+v", incomplete)
	}

	complete := structure.Marks[1]
	if complete.AvailableLegCount != 2 || complete.PricingStatus != OptionStructurePricingModeled ||
		complete.MarketValue == nil || complete.UnrealizedPnL == nil || complete.ModelValue == nil || complete.Greeks == nil {
		t.Fatalf("complete historical mark has incomplete status/aggregates: %+v", complete)
	}
	portfolioMark := result.Portfolio.Marks[1]
	wantMarketValue, wantPnL, wantModelValue := 0.0, 0.0, 0.0
	wantGreeks := OptionPositionGreeks{}
	for _, leg := range complete.Legs {
		wantMarketValue += leg.SignedValue
		wantPnL += leg.UnrealizedPnL
		if leg.ModelPrice == nil || leg.Greeks == nil {
			t.Fatalf("fixture leg unexpectedly lacks modeled outputs: %+v", leg)
		}
		wantModelValue += *leg.ModelPrice * float64(leg.Quantity*leg.Multiplier)
		wantGreeks.Delta += leg.Greeks.Delta
		wantGreeks.Gamma += leg.Greeks.Gamma
		wantGreeks.Vega += leg.Greeks.Vega
		wantGreeks.Theta += leg.Greeks.Theta
		wantGreeks.Rho += leg.Greeks.Rho
	}
	if math.Abs(*complete.MarketValue-wantMarketValue) > 1e-12 || math.Abs(*complete.UnrealizedPnL-wantPnL) > 1e-12 ||
		math.Abs(*complete.ModelValue-wantModelValue) > 1e-12 || !reflect.DeepEqual(*complete.Greeks, wantGreeks) {
		t.Fatalf("structure aggregate differs from per-leg history: got %+v, want value=%g pnl=%g model=%g greeks=%+v", complete, wantMarketValue, wantPnL, wantModelValue, wantGreeks)
	}
	if len(portfolioMark.Positions) != 2 {
		t.Fatalf("portfolio active leg count = %d, want 2", len(portfolioMark.Positions))
	}

	expiry := structure.Marks[2]
	if expiry.PricingStatus != OptionStructurePricingIntrinsicAtExpiration || expiry.ModelValue == nil || expiry.Greeks != nil ||
		math.Abs(*expiry.MarketValue-700) > 1e-12 || math.Abs(*expiry.UnrealizedPnL-400) > 1e-12 || *expiry.ModelValue != 700 {
		t.Fatalf("expiration mark = %+v", expiry)
	}
	for _, leg := range expiry.Legs {
		if leg.PricingStatus != OptionPricingIntrinsicAtExpiration || leg.Greeks != nil {
			t.Fatalf("expiration leg should disclose intrinsic-only pricing: %+v", leg)
		}
	}

	// Structure attribution is independently mutable and does not alias the M19
	// portfolio mark's nested model/Greek pointers.
	*structure.Marks[1].Legs[0].ModelPrice = -99
	if *result.Portfolio.Marks[1].Positions[0].ModelPrice == -99 {
		t.Fatal("structure mark aliases portfolio model-price storage")
	}
}

func TestAnalyzeOptionStructuresRejectsInvalidGroupingAndMissingActiveQuotes(t *testing.T) {
	base := optionStructureFixture()
	tests := map[string]func(*OptionStructureAnalyticsInput){
		"duplicate definition ID": func(input *OptionStructureAnalyticsInput) {
			input.Structures = append(input.Structures, input.Structures[0])
		},
		"duplicate position assignment": func(input *OptionStructureAnalyticsInput) {
			input.Structures = append(input.Structures, OptionStructureDefinition{ID: "second", Kind: pricing.VerticalSpread, PositionIDs: []string{"long-100", "short-110"}})
		},
		"unknown position": func(input *OptionStructureAnalyticsInput) {
			input.Structures[0].PositionIDs[0] = "missing"
		},
		"unassigned position": func(input *OptionStructureAnalyticsInput) {
			input.Structures[0].PositionIDs = input.Structures[0].PositionIDs[:1]
		},
		"shape mismatch": func(input *OptionStructureAnalyticsInput) {
			input.Structures[0].Kind = pricing.Straddle
		},
		"expiration mismatch": func(input *OptionStructureAnalyticsInput) {
			input.Positions[1].Contract.Expiration = input.Positions[1].Contract.Expiration.Add(time.Hour)
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			input := optionStructureFixture()
			mutate(&input)
			if _, err := AnalyzeOptionStructures(input); !errors.Is(err, ErrInvalidOptionAnalyticsInput) {
				t.Fatalf("invalid grouping error = %v", err)
			}
		})
	}

	missing := base
	missing.Snapshots = append([]OptionChainSnapshot(nil), base.Snapshots...)
	missing.Snapshots[1].Quotes = missing.Snapshots[1].Quotes[:1]
	if _, err := AnalyzeOptionStructures(missing); !errors.Is(err, ErrMissingOptionAnalyticsQuote) {
		t.Fatalf("missing active leg quote error = %v", err)
	}
}

func TestAnalyzeOptionStructuresKeepsPnlWhenModelPricingIsUnavailable(t *testing.T) {
	input := optionStructureFixture()
	input.Snapshots = append([]OptionChainSnapshot(nil), input.Snapshots...)
	input.Snapshots[1].Quotes = []OptionAnalyticsQuote{
		analyticsQuote(input.Positions[0].Contract, 0, 0),
		analyticsQuote(input.Positions[1].Contract, 0, 0),
	}
	result, err := AnalyzeOptionStructures(input)
	if err != nil {
		t.Fatal(err)
	}
	mark := result.Structures[0].Marks[1]
	if mark.PricingStatus != OptionStructurePricingUnavailable || mark.MarketValue == nil || mark.UnrealizedPnL == nil || mark.ModelValue != nil || mark.Greeks != nil {
		t.Fatalf("unavailable model should retain only complete quote aggregates: %+v", mark)
	}
}

func TestAnalyzeOptionStructuresDoesNotMutateInputAndIsConcurrentDeterministic(t *testing.T) {
	input := optionStructureFixture()
	before := input
	before.Positions = append([]OptionAnalyticsPosition(nil), input.Positions...)
	before.Structures = append([]OptionStructureDefinition(nil), input.Structures...)
	before.Structures[0].PositionIDs = append([]string(nil), input.Structures[0].PositionIDs...)
	before.Snapshots = append([]OptionChainSnapshot(nil), input.Snapshots...)
	for i := range before.Snapshots {
		before.Snapshots[i].Quotes = append([]OptionAnalyticsQuote(nil), input.Snapshots[i].Quotes...)
	}
	want, err := AnalyzeOptionStructures(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input, before) {
		t.Fatal("analysis mutated caller input")
	}

	const workers = 12
	results := make([]OptionStructureAnalyticsResult, workers)
	errorsByWorker := make([]error, workers)
	var group sync.WaitGroup
	for i := range workers {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			results[index], errorsByWorker[index] = AnalyzeOptionStructures(input)
		}(i)
	}
	group.Wait()
	for i := range workers {
		if errorsByWorker[i] != nil {
			t.Fatalf("worker %d: %v", i, errorsByWorker[i])
		}
		if !reflect.DeepEqual(results[i], want) {
			t.Fatalf("worker %d result differs from deterministic reference", i)
		}
	}
}
