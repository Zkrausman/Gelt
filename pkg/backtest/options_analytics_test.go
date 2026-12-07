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

func analyticsTime(day int) time.Time {
	return time.Date(2026, time.January, day, 15, 0, 0, 0, time.UTC)
}

func analyticsContract(id string, option pricing.OptionType, strike float64, expiry time.Time) OptionAnalyticsContract {
	return OptionAnalyticsContract{ID: id, Underlying: "FICT", Type: option, Strike: strike, Expiration: expiry, Multiplier: 100}
}

func analyticsQuote(contract OptionAnalyticsContract, midpoint, halfSpread float64) OptionAnalyticsQuote {
	return OptionAnalyticsQuote{Contract: contract, Bid: midpoint - halfSpread, Ask: midpoint + halfSpread}
}

func validOptionAnalyticsInput() OptionAnalyticsInput {
	entry := analyticsTime(2)
	contract := analyticsContract("FICT-C-100", pricing.Call, 100, entry.Add(365*24*time.Hour))
	position := OptionAnalyticsPosition{ID: "lot-1", Contract: contract, Quantity: 1, EntryPremium: 9, EntryAt: entry}
	snapshot := OptionChainSnapshot{AsOf: entry, UnderlyingSpot: 100, Rate: 0.05, Quotes: []OptionAnalyticsQuote{analyticsQuote(contract, 10, 0.01)}}
	return OptionAnalyticsInput{InitialEquity: 1_000, Positions: []OptionAnalyticsPosition{position}, Snapshots: []OptionChainSnapshot{snapshot}}
}

func TestAnalyzeOptionPositionsUsesPricingForCallsAndPuts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		contract   OptionAnalyticsContract
		spot       float64
		rate       float64
		dividend   float64
		years      float64
		volatility float64
		price      float64
		delta      float64
		gamma      float64
		vega       float64
		theta      float64
		rho        float64
		quantity   int64
	}{
		{
			name: "call", contract: analyticsContract("FICT-C-100", pricing.Call, 100, analyticsTime(2).Add(365*24*time.Hour)),
			spot: 100, rate: 0.05, years: 1, volatility: 0.2,
			price: 10.45058357218556678, delta: 0.63683065117561907, gamma: 0.01876201734584689,
			vega: 37.52403469169378784, theta: -6.41402754643819580, rho: 53.23248154537634034, quantity: 1,
		},
		{
			name: "put", contract: analyticsContract("FICT-P-95", pricing.Put, 95, analyticsTime(2).Add(time.Duration(0.75*365*24)*time.Hour)),
			spot: 80, rate: 0.03, dividend: 0.02, years: 0.75, volatility: 0.25,
			price: 16.46105672891539585, delta: -0.73137443205858781, gamma: 0.01835907227857300,
			vega: 22.03088673428759461, theta: -2.59288320820026698, rho: -56.22825847020181558, quantity: -2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := analyticsTime(2)
			position := OptionAnalyticsPosition{ID: "lot", Contract: tc.contract, Quantity: tc.quantity, EntryPremium: tc.price, EntryAt: entry}
			midpoint := tc.price
			if tc.name == "put" {
				midpoint = tc.price
			}
			input := OptionAnalyticsInput{
				InitialEquity: 1_000,
				Positions:     []OptionAnalyticsPosition{position},
				Snapshots: []OptionChainSnapshot{{
					AsOf: entry, UnderlyingSpot: tc.spot, Rate: tc.rate, DividendYield: tc.dividend,
					Quotes: []OptionAnalyticsQuote{analyticsQuote(tc.contract, midpoint, 0.01)},
				}},
			}
			got, err := AnalyzeOptionPositions(input)
			if err != nil {
				t.Fatal(err)
			}
			mark := got.Marks[0].Positions[0]
			if mark.PricingStatus != OptionPricingModeled || mark.ModelPrice == nil || mark.ImpliedVol == nil || mark.Greeks == nil {
				t.Fatalf("model output unavailable: %+v", mark)
			}
			if math.Abs(*mark.ModelPrice-tc.price) > 1e-9 || math.Abs(*mark.ImpliedVol-tc.volatility) > 1e-8 {
				t.Fatalf("model price/IV = %.12g/%.12g; want %.12g/%.12g", *mark.ModelPrice, *mark.ImpliedVol, tc.price, tc.volatility)
			}
			scale := float64(tc.quantity * tc.contract.Multiplier)
			for name, pair := range map[string][2]float64{
				"delta": {mark.Greeks.Delta, tc.delta * scale},
				"gamma": {mark.Greeks.Gamma, tc.gamma * scale},
				"vega":  {mark.Greeks.Vega, tc.vega * scale},
				"theta": {mark.Greeks.Theta, tc.theta * scale},
				"rho":   {mark.Greeks.Rho, tc.rho * scale},
			} {
				if math.Abs(pair[0]-pair[1]) > 1e-7 {
					t.Errorf("%s = %.12g; want %.12g", name, pair[0], pair[1])
				}
			}
			if math.Abs(mark.UnrealizedPnL) > 1e-10 {
				t.Fatalf("entry-at-midpoint P&L = %g, want zero", mark.UnrealizedPnL)
			}
		})
	}
}

func TestAnalyzeOptionPositionsAttributesSidePnLAndPositionWinRate(t *testing.T) {
	entry := analyticsTime(2)
	expiry := entry.Add(365 * 24 * time.Hour)
	call := analyticsContract("FICT-C-100", pricing.Call, 100, expiry)
	put := analyticsContract("FICT-P-100", pricing.Put, 100, expiry)
	input := OptionAnalyticsInput{
		InitialEquity: 2_000,
		Positions: []OptionAnalyticsPosition{
			{ID: "call-lot", Contract: call, Quantity: 1, EntryPremium: 9, EntryAt: entry},
			{ID: "put-short", Contract: put, Quantity: -2, EntryPremium: 12, EntryAt: entry},
		},
		Snapshots: []OptionChainSnapshot{{AsOf: entry, UnderlyingSpot: 100, Rate: 0.02, Quotes: []OptionAnalyticsQuote{
			analyticsQuote(call, 10, 0.01), analyticsQuote(put, 8, 0.01),
		}}},
	}
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	mark := got.Marks[0]
	if mark.UnrealizedPnL != 900 || mark.CallUnrealizedPnL != 100 || mark.PutUnrealizedPnL != 800 {
		t.Fatalf("P&L attribution = total %.2f, call %.2f, put %.2f", mark.UnrealizedPnL, mark.CallUnrealizedPnL, mark.PutUnrealizedPnL)
	}
	if mark.ModelEquity != 2_900 || got.Summary.EndingModelEquity != 2_900 {
		t.Fatalf("model equity = %g/%g; want 2900", mark.ModelEquity, got.Summary.EndingModelEquity)
	}
	if got.Summary.PositionCount != 2 || got.Summary.WinningPositionCount != 2 || got.Summary.PositionWinRatePct != 100 {
		t.Fatalf("position outcome summary = %+v", got.Summary)
	}
	if mark.Positions[0].PositionID != "call-lot" || mark.Positions[1].PositionID != "put-short" {
		t.Fatalf("position attribution is not stably ordered: %+v", mark.Positions)
	}
}

func TestAnalyzeOptionPositionsComputesPeakToTroughDrawdown(t *testing.T) {
	input := validOptionAnalyticsInput()
	input.Positions[0].EntryPremium = 10
	contract := input.Positions[0].Contract
	first := input.Snapshots[0]
	second := first
	second.AsOf = first.AsOf.Add(24 * time.Hour)
	second.Quotes = []OptionAnalyticsQuote{analyticsQuote(contract, 12, 0.01)}
	third := first
	third.AsOf = first.AsOf.Add(48 * time.Hour)
	third.Quotes = []OptionAnalyticsQuote{analyticsQuote(contract, 11, 0.01)}
	input.Snapshots = []OptionChainSnapshot{first, second, third}
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	wantDD := (100.0 / 1_200.0) * 100
	if math.Abs(got.Marks[2].DrawdownPct-wantDD) > 1e-12 || math.Abs(got.Summary.MaxDrawdownPct-wantDD) > 1e-12 {
		t.Fatalf("drawdown = %.12g/%.12g; want %.12g", got.Marks[2].DrawdownPct, got.Summary.MaxDrawdownPct, wantDD)
	}
	if got.Summary.MaxDrawdownPeakAt == nil || !got.Summary.MaxDrawdownPeakAt.Equal(second.AsOf) ||
		got.Summary.MaxDrawdownTroughAt == nil || !got.Summary.MaxDrawdownTroughAt.Equal(third.AsOf) {
		t.Fatalf("drawdown interval = %+v to %+v", got.Summary.MaxDrawdownPeakAt, got.Summary.MaxDrawdownTroughAt)
	}
	if got.Summary.PositionWinRatePct != 100 || got.Marks[1].ModelEquity != 1_200 || got.Marks[2].ModelEquity != 1_100 {
		t.Fatalf("drawdown path or win rate mismatch: %+v", got.Summary)
	}
}

func TestAnalyzeOptionPositionsDoesNotInventPricingValues(t *testing.T) {
	input := validOptionAnalyticsInput()
	contract := input.Positions[0].Contract
	input.Snapshots[0].Quotes[0] = analyticsQuote(contract, 0, 0)
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	mark := got.Marks[0].Positions[0]
	if mark.MarketMidpoint != 0 || mark.UnrealizedPnL != -900 || mark.PricingStatus != OptionPricingIVUnavailable ||
		mark.ModelPrice != nil || mark.ImpliedVol != nil || mark.Greeks != nil {
		t.Fatalf("zero midpoint must keep P&L and mark-derived values distinct: %+v", mark)
	}
}

func TestAnalyzeOptionPositionsUsesIntrinsicOnlyAtExpiration(t *testing.T) {
	expiry := analyticsTime(2)
	contract := analyticsContract("FICT-C-100", pricing.Call, 100, expiry)
	input := OptionAnalyticsInput{
		InitialEquity: 100,
		Positions:     []OptionAnalyticsPosition{{ID: "lot", Contract: contract, Quantity: 1, EntryPremium: 2, EntryAt: expiry.Add(-time.Hour)}},
		Snapshots: []OptionChainSnapshot{{AsOf: expiry, UnderlyingSpot: 110, Quotes: []OptionAnalyticsQuote{
			analyticsQuote(contract, 10, 0.01),
		}}},
	}
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	mark := got.Marks[0].Positions[0]
	if mark.PricingStatus != OptionPricingIntrinsicAtExpiration || mark.ModelPrice == nil || *mark.ModelPrice != 10 ||
		mark.ImpliedVol != nil || mark.Greeks != nil {
		t.Fatalf("expiry output should contain intrinsic value only: %+v", mark)
	}
}

func TestAnalyzeOptionPositionsReportsUnsupportedTimeDomainWithoutLosingQuotePnL(t *testing.T) {
	input := validOptionAnalyticsInput()
	input.Snapshots[0].AsOf = input.Positions[0].Contract.Expiration.Add(-time.Second)
	input.Positions[0].EntryAt = input.Snapshots[0].AsOf
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	mark := got.Marks[0].Positions[0]
	if mark.PricingStatus != OptionPricingTimeOutsideDomain || mark.ModelPrice != nil || mark.Greeks != nil || mark.UnrealizedPnL != 100 {
		t.Fatalf("short maturity should retain midpoint P&L and mark model unavailable: %+v", mark)
	}
}

func TestAnalyzeOptionPositionsRequiresCompleteQuotes(t *testing.T) {
	input := validOptionAnalyticsInput()
	input.Snapshots[0].Quotes = nil
	if _, err := AnalyzeOptionPositions(input); !errors.Is(err, ErrMissingOptionAnalyticsQuote) {
		t.Fatalf("missing quote error = %v", err)
	}
}

func TestAnalyzeOptionPositionsStartsLotAtItsEntrySnapshot(t *testing.T) {
	input := validOptionAnalyticsInput()
	first := input.Snapshots[0]
	first.Quotes = nil
	position := &input.Positions[0]
	position.EntryAt = first.AsOf.Add(12 * time.Hour)
	second := input.Snapshots[0]
	second.AsOf = first.AsOf.Add(24 * time.Hour)
	second.Quotes = []OptionAnalyticsQuote{analyticsQuote(position.Contract, 10, 0.01)}
	input.Snapshots = []OptionChainSnapshot{first, second}
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Marks[0].Positions) != 0 || got.Marks[0].ModelEquity != input.InitialEquity ||
		len(got.Marks[1].Positions) != 1 || got.Marks[1].UnrealizedPnL != 100 {
		t.Fatalf("position should enter the marked portfolio at its first eligible snapshot: %+v", got.Marks)
	}
}

func TestAnalyzeOptionPositionsAllowsModelDrawdownBeyondOneHundredPercent(t *testing.T) {
	input := validOptionAnalyticsInput()
	input.Positions[0].Quantity = 10
	input.Positions[0].EntryPremium = 100
	input.Snapshots[0].Quotes[0] = analyticsQuote(input.Positions[0].Contract, 0, 0)
	got, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	if got.Marks[0].ModelEquity >= 0 || got.Summary.MaxDrawdownPct != 10_000 ||
		got.Summary.MaxDrawdownPeakAt != nil || got.Summary.MaxDrawdownTroughAt == nil {
		t.Fatalf("model-only drawdown should retain baseline peak and allow losses over 100%%: %+v", got.Summary)
	}
}

func TestAnalyzeOptionPositionsRejectsMalformedInputs(t *testing.T) {
	for name, mutate := range map[string]func(*OptionAnalyticsInput){
		"no positions":             func(i *OptionAnalyticsInput) { i.Positions = nil },
		"no snapshots":             func(i *OptionAnalyticsInput) { i.Snapshots = nil },
		"zero initial equity":      func(i *OptionAnalyticsInput) { i.InitialEquity = 0 },
		"nonfinite initial equity": func(i *OptionAnalyticsInput) { i.InitialEquity = math.NaN() },
		"duplicate position id":    func(i *OptionAnalyticsInput) { i.Positions = append(i.Positions, i.Positions[0]) },
		"invalid option type":      func(i *OptionAnalyticsInput) { i.Positions[0].Contract.Type = "american" },
		"invalid strike":           func(i *OptionAnalyticsInput) { i.Positions[0].Contract.Strike = 0 },
		"zero quantity":            func(i *OptionAnalyticsInput) { i.Positions[0].Quantity = 0 },
		"excess quantity":          func(i *OptionAnalyticsInput) { i.Positions[0].Quantity = maxOptionContractsPerLot + 1 },
		"zero multiplier":          func(i *OptionAnalyticsInput) { i.Positions[0].Contract.Multiplier = 0 },
		"negative entry premium":   func(i *OptionAnalyticsInput) { i.Positions[0].EntryPremium = -1 },
		"nonfinite entry premium":  func(i *OptionAnalyticsInput) { i.Positions[0].EntryPremium = math.Inf(1) },
		"missing entry time":       func(i *OptionAnalyticsInput) { i.Positions[0].EntryAt = time.Time{} },
		"entry after expiration": func(i *OptionAnalyticsInput) {
			i.Positions[0].EntryAt = i.Positions[0].Contract.Expiration.Add(time.Second)
		},
		"entry after final snapshot": func(i *OptionAnalyticsInput) { i.Positions[0].EntryAt = i.Snapshots[0].AsOf.Add(time.Second) },
		"invalid snapshot spot":      func(i *OptionAnalyticsInput) { i.Snapshots[0].UnderlyingSpot = math.NaN() },
		"invalid snapshot rate":      func(i *OptionAnalyticsInput) { i.Snapshots[0].Rate = 1.01 },
		"invalid snapshot dividend":  func(i *OptionAnalyticsInput) { i.Snapshots[0].DividendYield = -0.01 },
		"nonfinite bid":              func(i *OptionAnalyticsInput) { i.Snapshots[0].Quotes[0].Bid = math.NaN() },
		"nonfinite ask":              func(i *OptionAnalyticsInput) { i.Snapshots[0].Quotes[0].Ask = math.Inf(1) },
		"ask below bid":              func(i *OptionAnalyticsInput) { i.Snapshots[0].Quotes[0].Ask = i.Snapshots[0].Quotes[0].Bid - 1 },
		"duplicate chain quote": func(i *OptionAnalyticsInput) {
			i.Snapshots[0].Quotes = append(i.Snapshots[0].Quotes, i.Snapshots[0].Quotes[0])
		},
		"conflicting quote identity": func(i *OptionAnalyticsInput) { i.Snapshots[0].Quotes[0].Contract.Type = pricing.Put },
		"mixed underlying":           func(i *OptionAnalyticsInput) { i.Snapshots[0].Quotes[0].Contract.Underlying = "OTHER" },
		"duplicate snapshots":        func(i *OptionAnalyticsInput) { i.Snapshots = append(i.Snapshots, i.Snapshots[0]) },
		"out of order snapshots": func(i *OptionAnalyticsInput) {
			later := i.Snapshots[0]
			later.AsOf = later.AsOf.Add(time.Hour)
			i.Snapshots = []OptionChainSnapshot{later, i.Snapshots[0]}
		},
		"post expiration snapshot": func(i *OptionAnalyticsInput) {
			i.Snapshots[0].AsOf = i.Positions[0].Contract.Expiration.Add(time.Second)
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := validOptionAnalyticsInput()
			mutate(&input)
			if _, err := AnalyzeOptionPositions(input); !errors.Is(err, ErrInvalidOptionAnalyticsInput) {
				t.Fatalf("expected invalid input error, got %v", err)
			}
		})
	}
}

func TestAnalyzeOptionPositionsDoesNotMutateAndIsConcurrentDeterministic(t *testing.T) {
	input := validOptionAnalyticsInput()
	input.Positions[0].ID = "z-lot"
	input.Positions = append(input.Positions,
		OptionAnalyticsPosition{ID: "a-lot", Contract: input.Positions[0].Contract, Quantity: -1, EntryPremium: 11, EntryAt: input.Positions[0].EntryAt},
	)
	input.Snapshots[0].Quotes = append(input.Snapshots[0].Quotes, input.Snapshots[0].Quotes[0])
	input.Snapshots[0].Quotes[1].Bid = 10.99
	input.Snapshots[0].Quotes[1].Ask = 11.01
	// Two lots may share a contract identifier, so there is one chain quote for
	// that contract; the duplicate quote above is deliberately removed here.
	input.Snapshots[0].Quotes = input.Snapshots[0].Quotes[:1]
	before := input
	before.Positions = append([]OptionAnalyticsPosition(nil), input.Positions...)
	inputSnapshot := append([]OptionChainSnapshot(nil), input.Snapshots...)
	inputSnapshot[0].Quotes = append([]OptionAnalyticsQuote(nil), input.Snapshots[0].Quotes...)
	before.Snapshots = inputSnapshot
	want, err := AnalyzeOptionPositions(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input, before) {
		t.Fatal("analysis mutated caller input")
	}
	const workers = 16
	results := make([]OptionAnalyticsResult, workers)
	errorsByWorker := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		go func(index int) {
			defer wg.Done()
			results[index], errorsByWorker[index] = AnalyzeOptionPositions(input)
		}(i)
	}
	wg.Wait()
	for i := range workers {
		if errorsByWorker[i] != nil {
			t.Fatalf("worker %d: %v", i, errorsByWorker[i])
		}
		if !reflect.DeepEqual(results[i], want) {
			t.Fatalf("worker %d result differs from deterministic reference", i)
		}
	}
	if want.Marks[0].Positions[0].PositionID != "a-lot" || want.Marks[0].Positions[1].PositionID != "z-lot" {
		t.Fatalf("lot attribution order should be stable by ID: %+v", want.Marks[0].Positions)
	}
}
