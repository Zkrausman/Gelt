package backtest

import (
	"fmt"
	"sort"
	"time"

	"gelt/pkg/pricing"
)

const maxOptionAnalyticsStructures = 500

const (
	// OptionStructurePricingModeled indicates every leg has a model value and Greeks.
	OptionStructurePricingModeled = "modeled"
	// OptionStructurePricingIntrinsicAtExpiration indicates intrinsic values exist but Greeks do not.
	OptionStructurePricingIntrinsicAtExpiration = "intrinsic_at_expiration"
	// OptionStructurePricingUnavailable indicates complete midpoint marks exist but model values or Greeks are unavailable.
	OptionStructurePricingUnavailable = "pricing_unavailable"
	// OptionStructurePricingIncomplete indicates at least one supplied leg was not yet active.
	OptionStructurePricingIncomplete = "structure_incomplete"
)

// OptionStructureDefinition groups existing position IDs into one explicitly
// supplied standard multi-leg shape. Every position must belong to exactly one
// definition; all legs in a definition must share an underlying and expiration.
type OptionStructureDefinition struct {
	ID          string
	Kind        pricing.StructureKind
	PositionIDs []string
}

// OptionStructureAnalyticsInput combines caller-supplied open positions,
// structure groupings, and historical/fictional chain snapshots. Its position
// and snapshot validation matches AnalyzeOptionPositions.
type OptionStructureAnalyticsInput struct {
	InitialEquity float64
	Positions     []OptionAnalyticsPosition
	Structures    []OptionStructureDefinition
	Snapshots     []OptionChainSnapshot
}

// OptionStructureMark is one historical valuation of a supplied structure.
// Aggregated market value and P&L are nil until all legs are active. ModelValue
// and Greeks are independently nil when any leg's pricing result is unavailable.
type OptionStructureMark struct {
	AsOf              time.Time
	UnderlyingSpot    float64
	AvailableLegCount int
	RequiredLegCount  int
	Legs              []OptionPositionMark
	MarketValue       *float64
	UnrealizedPnL     *float64
	ModelValue        *float64
	Greeks            *OptionPositionGreeks
	PricingStatus     string
}

// OptionStructureResult contains one supplied shape's bounded expiry profile
// and its historical caller-supplied marks in snapshot order.
type OptionStructureResult struct {
	ID               string
	Kind             pricing.StructureKind
	PositionIDs      []string
	ExpirationPayoff pricing.ExpirationPayoff
	Marks            []OptionStructureMark
}

// OptionStructureAnalyticsResult retains the M19 portfolio valuation and adds
// structure-level payoff profiles, net Greeks, and midpoint valuation history.
type OptionStructureAnalyticsResult struct {
	Portfolio  OptionAnalyticsResult
	Structures []OptionStructureResult
}

type normalizedOptionStructure struct {
	id               string
	kind             pricing.StructureKind
	positionIDs      []string
	expirationPayoff pricing.ExpirationPayoff
}

// AnalyzeOptionStructures computes deterministic expiry profiles and historical
// structure marks for caller-supplied option positions and chain snapshots. It
// reuses AnalyzeOptionPositions for quote validation, midpoint P&L, per-leg
// model values and Greeks; no fills, exercise, assignment, cash, provider,
// strategy, recommendation, account, or execution event is inferred.
func AnalyzeOptionStructures(input OptionStructureAnalyticsInput) (OptionStructureAnalyticsResult, error) {
	if len(input.Structures) == 0 || len(input.Structures) > maxOptionAnalyticsStructures {
		return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure count must be in [1, %d]", maxOptionAnalyticsStructures)
	}
	if len(input.Positions) == 0 || len(input.Positions) > maxOptionAnalyticsPositions {
		return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("position count must be in [1, %d]", maxOptionAnalyticsPositions)
	}

	positionsByID := make(map[string]OptionAnalyticsPosition, len(input.Positions))
	for _, position := range input.Positions {
		if !validOptionAnalyticsID(position.ID, maxOptionAnalyticsIDLength) {
			return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("position has invalid ID")
		}
		if _, exists := positionsByID[position.ID]; exists {
			return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("duplicate position ID %q", position.ID)
		}
		positionsByID[position.ID] = position
	}

	definitions := append([]OptionStructureDefinition(nil), input.Structures...)
	seenDefinitionIDs := make(map[string]struct{}, len(definitions))
	assignedPositions := make(map[string]string, len(input.Positions))
	normalized := make([]normalizedOptionStructure, 0, len(definitions))
	for _, definition := range definitions {
		if !validOptionAnalyticsID(definition.ID, maxOptionAnalyticsIDLength) {
			return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure has invalid ID")
		}
		if _, exists := seenDefinitionIDs[definition.ID]; exists {
			return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("duplicate structure ID %q", definition.ID)
		}
		seenDefinitionIDs[definition.ID] = struct{}{}

		expectedLegs := 2
		if definition.Kind == pricing.IronCondor {
			expectedLegs = 4
		}
		if len(definition.PositionIDs) != expectedLegs {
			return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure %q requires %d position IDs", definition.ID, expectedLegs)
		}
		positionIDs := append([]string(nil), definition.PositionIDs...)
		sort.Strings(positionIDs)
		legs := make([]pricing.StructureLeg, 0, len(positionIDs))
		var underlying string
		var expiration time.Time
		for _, positionID := range positionIDs {
			if !validOptionAnalyticsID(positionID, maxOptionAnalyticsIDLength) {
				return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure %q has invalid position ID", definition.ID)
			}
			position, exists := positionsByID[positionID]
			if !exists {
				return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure %q references unknown position %q", definition.ID, positionID)
			}
			if prior, exists := assignedPositions[positionID]; exists {
				return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("position %q belongs to structures %q and %q", positionID, prior, definition.ID)
			}
			assignedPositions[positionID] = definition.ID
			contractExpiration := normalizeOptionAnalyticsTime(position.Contract.Expiration)
			if len(legs) == 0 {
				underlying, expiration = position.Contract.Underlying, contractExpiration
			} else if position.Contract.Underlying != underlying || !contractExpiration.Equal(expiration) {
				return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure %q legs must share one underlying and expiration", definition.ID)
			}
			legs = append(legs, pricing.StructureLeg{
				Option: position.Contract.Type, Strike: position.Contract.Strike,
				Quantity: position.Quantity, Multiplier: position.Contract.Multiplier,
				Premium: position.EntryPremium,
			})
		}
		payoff, err := pricing.AnalyzeExpirationPayoff(pricing.OptionStructure{Kind: definition.Kind, Legs: legs})
		if err != nil {
			return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure %q: %v", definition.ID, err)
		}
		normalized = append(normalized, normalizedOptionStructure{
			id: definition.ID, kind: definition.Kind, positionIDs: positionIDs,
			expirationPayoff: payoff,
		})
	}
	if len(assignedPositions) != len(positionsByID) {
		unassigned := make([]string, 0, len(positionsByID)-len(assignedPositions))
		for positionID := range positionsByID {
			if _, exists := assignedPositions[positionID]; !exists {
				unassigned = append(unassigned, positionID)
			}
		}
		sort.Strings(unassigned)
		return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("position %q is not assigned to a structure", unassigned[0])
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].id < normalized[j].id })

	portfolio, err := AnalyzeOptionPositions(OptionAnalyticsInput{
		InitialEquity: input.InitialEquity,
		Positions:     input.Positions,
		Snapshots:     input.Snapshots,
	})
	if err != nil {
		return OptionStructureAnalyticsResult{}, err
	}
	result := OptionStructureAnalyticsResult{
		Portfolio:  portfolio,
		Structures: make([]OptionStructureResult, 0, len(normalized)),
	}
	for _, definition := range normalized {
		structureResult := OptionStructureResult{
			ID: definition.id, Kind: definition.kind,
			PositionIDs:      append([]string(nil), definition.positionIDs...),
			ExpirationPayoff: definition.expirationPayoff,
			Marks:            make([]OptionStructureMark, 0, len(portfolio.Marks)),
		}
		for _, portfolioMark := range portfolio.Marks {
			positionMarks := make(map[string]OptionPositionMark, len(portfolioMark.Positions))
			for _, mark := range portfolioMark.Positions {
				positionMarks[mark.PositionID] = mark
			}
			structureMark := OptionStructureMark{
				AsOf: portfolioMark.AsOf, UnderlyingSpot: portfolioMark.UnderlyingSpot,
				RequiredLegCount: len(definition.positionIDs),
				Legs:             make([]OptionPositionMark, 0, len(definition.positionIDs)),
				PricingStatus:    OptionStructurePricingIncomplete,
			}
			for _, positionID := range definition.positionIDs {
				if mark, exists := positionMarks[positionID]; exists {
					structureMark.Legs = append(structureMark.Legs, cloneOptionPositionMark(mark))
				}
			}
			structureMark.AvailableLegCount = len(structureMark.Legs)
			if structureMark.AvailableLegCount == structureMark.RequiredLegCount {
				if err := aggregateOptionStructureMark(&structureMark); err != nil {
					return OptionStructureAnalyticsResult{}, optionAnalyticsInputError("structure %q at %s: %v", definition.id, structureMark.AsOf.Format(time.RFC3339Nano), err)
				}
			}
			structureResult.Marks = append(structureResult.Marks, structureMark)
		}
		result.Structures = append(result.Structures, structureResult)
	}
	return result, nil
}

func cloneOptionPositionMark(source OptionPositionMark) OptionPositionMark {
	copy := source
	if source.ModelPrice != nil {
		copy.ModelPrice = floatPointer(*source.ModelPrice)
	}
	if source.ImpliedVol != nil {
		copy.ImpliedVol = floatPointer(*source.ImpliedVol)
	}
	if source.Greeks != nil {
		greeks := *source.Greeks
		copy.Greeks = &greeks
	}
	return copy
}

func aggregateOptionStructureMark(mark *OptionStructureMark) error {
	var marketValue, unrealizedPnL, modelValue float64
	greeks := OptionPositionGreeks{}
	modelAvailable, greeksAvailable, intrinsicOnly := true, true, true
	for _, leg := range mark.Legs {
		var ok bool
		marketValue, ok = finiteOptionAnalyticsSum(marketValue, leg.SignedValue)
		if !ok {
			return fmt.Errorf("market value is nonfinite")
		}
		unrealizedPnL, ok = finiteOptionAnalyticsSum(unrealizedPnL, leg.UnrealizedPnL)
		if !ok {
			return fmt.Errorf("unrealized P&L is nonfinite")
		}
		if leg.ModelPrice == nil {
			modelAvailable = false
		} else {
			scale := float64(leg.Quantity) * float64(leg.Multiplier)
			modelValue, ok = finiteOptionAnalyticsSum(modelValue, *leg.ModelPrice*scale)
			if !ok {
				return fmt.Errorf("net model value is nonfinite")
			}
		}
		if leg.Greeks == nil {
			greeksAvailable = false
		} else {
			for _, values := range []struct {
				target *float64
				value  float64
			}{{&greeks.Delta, leg.Greeks.Delta}, {&greeks.Gamma, leg.Greeks.Gamma}, {&greeks.Vega, leg.Greeks.Vega}, {&greeks.Theta, leg.Greeks.Theta}, {&greeks.Rho, leg.Greeks.Rho}} {
				*values.target, ok = finiteOptionAnalyticsSum(*values.target, values.value)
				if !ok {
					return fmt.Errorf("net Greeks are nonfinite")
				}
			}
		}
		if leg.PricingStatus != OptionPricingIntrinsicAtExpiration {
			intrinsicOnly = false
		}
	}
	mark.MarketValue = floatPointer(marketValue)
	mark.UnrealizedPnL = floatPointer(unrealizedPnL)
	if modelAvailable {
		mark.ModelValue = floatPointer(modelValue)
	}
	if greeksAvailable {
		mark.Greeks = &greeks
	}
	switch {
	case modelAvailable && greeksAvailable:
		mark.PricingStatus = OptionStructurePricingModeled
	case modelAvailable && intrinsicOnly:
		mark.PricingStatus = OptionStructurePricingIntrinsicAtExpiration
	default:
		mark.PricingStatus = OptionStructurePricingUnavailable
	}
	return nil
}
