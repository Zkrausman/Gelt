package backtest

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gelt/pkg/pricing"
)

// Package-level limits keep caller-supplied analytics bounded and predictable.
const (
	maxOptionAnalyticsPositions = 1_000
	maxOptionAnalyticsSnapshots = 10_000
	maxOptionAnalyticsMarks     = 100_000
	maxOptionAnalyticsQuotes    = 10_000
	maxOptionAnalyticsAllQuotes = 1_000_000
	maxOptionAnalyticsIDLength  = 128
	maxOptionAnalyticsSymbolLen = 64
	maxOptionAnalyticsContracts = 10_000
	maxOptionContractsPerLot    = 10_000
	maxOptionMultiplier         = 10_000
	maxOptionPrice              = 1_000_000.0
	maxOptionEquity             = 1_000_000_000_000.0
)

// ErrInvalidOptionAnalyticsInput reports an invalid or unsupported input.
var ErrInvalidOptionAnalyticsInput = errors.New("invalid option analytics input")

// ErrMissingOptionAnalyticsQuote reports a chain snapshot without a quote for
// a position that is active at that snapshot.
var ErrMissingOptionAnalyticsQuote = errors.New("missing option analytics quote")

const (
	// OptionPricingModeled means midpoint IV and Black-Scholes value/Greeks were
	// available within pkg/pricing's supported domain.
	OptionPricingModeled = "modeled"
	// OptionPricingIntrinsicAtExpiration means intrinsic model value is available
	// at expiry while IV and Greeks are unavailable.
	OptionPricingIntrinsicAtExpiration = "intrinsic_at_expiration"
	// OptionPricingTimeOutsideDomain means the positive time to expiry is outside
	// pkg/pricing's supported [1e-6, 10] year interval.
	OptionPricingTimeOutsideDomain = "time_outside_pricing_domain"
	// OptionPricingIVUnavailable means the market midpoint cannot produce a
	// bounded implied-volatility result.
	OptionPricingIVUnavailable = "implied_volatility_unavailable"
)

// OptionAnalyticsContract identifies one caller-supplied vanilla option on one
// underlying. Expiration is the exact UTC instant used by the model. Multiplier
// is caller-supplied; the library does not assume that every contract is 100.
type OptionAnalyticsContract struct {
	ID         string
	Underlying string
	Type       pricing.OptionType
	Strike     float64
	Expiration time.Time
	Multiplier int64
}

// OptionAnalyticsPosition is one open position lot. Quantity is signed
// (positive long, negative short), and EntryPremium is per underlying unit.
// This type describes supplied inventory only; it is not an order or fill.
type OptionAnalyticsPosition struct {
	ID           string
	Contract     OptionAnalyticsContract
	Quantity     int64
	EntryPremium float64
	EntryAt      time.Time
}

// OptionAnalyticsQuote is a caller-supplied bid/ask observation. Midpoint is
// used for mark-to-market P&L; no execution or fill is inferred from the quote.
type OptionAnalyticsQuote struct {
	Contract OptionAnalyticsContract
	Bid      float64
	Ask      float64
}

// OptionChainSnapshot is one chronologically ordered, single-underlying chain
// observation. Timestamps and expiration instants are interpreted in UTC.
type OptionChainSnapshot struct {
	AsOf           time.Time
	UnderlyingSpot float64
	Rate           float64
	DividendYield  float64
	Quotes         []OptionAnalyticsQuote
}

// OptionAnalyticsInput is a deterministic offline analysis request. InitialEquity
// is a positive model baseline used only to express marked P&L drawdown; it is
// not cash, buying power, or an account balance.
type OptionAnalyticsInput struct {
	InitialEquity float64
	Positions     []OptionAnalyticsPosition
	Snapshots     []OptionChainSnapshot
}

// OptionPositionGreeks contains position-scaled sensitivities. Delta/gamma are
// scaled by signed contracts and multiplier; vega/rho remain per absolute 1.0
// volatility/rate change, and theta is per model year, with the same scaling.
type OptionPositionGreeks struct {
	Delta float64
	Gamma float64
	Vega  float64
	Theta float64
	Rho   float64
}

// OptionPositionMark attributes midpoint mark-to-market value and P&L to one
// supplied position lot. ModelPrice and IV are per option share. Greeks are
// position-scaled. Nil model fields mean that pkg/pricing could not provide
// that value; zero is never substituted for an unavailable result.
type OptionPositionMark struct {
	PositionID     string
	ContractID     string
	Type           pricing.OptionType
	Quantity       int64
	Multiplier     int64
	EntryPremium   float64
	MarketMidpoint float64
	SignedValue    float64
	UnrealizedPnL  float64
	ModelPrice     *float64
	ImpliedVol     *float64
	Greeks         *OptionPositionGreeks
	PricingStatus  string
}

// OptionPortfolioMark contains one complete marked portfolio observation.
// Equity equals InitialEquity plus total position P&L relative to supplied
// entry premiums; it excludes cash, fees, margin, and any assumed liquidation.
type OptionPortfolioMark struct {
	AsOf              time.Time
	UnderlyingSpot    float64
	Positions         []OptionPositionMark
	UnrealizedPnL     float64
	CallUnrealizedPnL float64
	PutUnrealizedPnL  float64
	ModelEquity       float64
	PeakModelEquity   float64
	DrawdownPct       float64
}

// OptionAnalyticsSummary reports ending open-position outcomes and drawdown.
// PositionWinRatePct is the percentage of supplied lots with positive
// midpoint unrealized P&L at the last snapshot; it is not a completed-trade
// win rate.
type OptionAnalyticsSummary struct {
	InitialEquity           float64
	EndingModelEquity       float64
	EndingUnrealizedPnL     float64
	EndingCallUnrealizedPnL float64
	EndingPutUnrealizedPnL  float64
	PositionCount           int
	WinningPositionCount    int
	PositionWinRatePct      float64
	MaxDrawdownPct          float64
	MaxDrawdownPeakAt       *time.Time
	MaxDrawdownTroughAt     *time.Time
}

// OptionAnalyticsResult contains ordered portfolio marks and their ending
// summary. It is analysis of supplied positions/chains, not strategy output or
// evidence of executable prices.
type OptionAnalyticsResult struct {
	Marks   []OptionPortfolioMark
	Summary OptionAnalyticsSummary
}

// AnalyzeOptionPositions values caller-supplied long/short call and put
// positions against chronologically ordered option-chain snapshots.
//
// Midpoint marks drive position P&L. When the midpoint has a bounded implied
// volatility, pkg/pricing supplies European Black-Scholes model value and
// Greeks using continuous dividend yield, a continuously compounded annual
// rate, and ACT/365 time. At exact expiration only intrinsic model value is
// available. Unsupported positive maturities and unbracketed/zero midpoints
// retain their midpoint P&L while model fields remain unavailable.
//
// Every active position must have an exact matching quote at every snapshot.
// Missing quotes reject the whole request rather than silently understating
// portfolio P&L. Input is bounded, no input slices are modified, and no network,
// provider, strategy, recommendation, account, or execution path is used.
func AnalyzeOptionPositions(input OptionAnalyticsInput) (OptionAnalyticsResult, error) {
	if !finiteOptionAnalytics(input.InitialEquity) || input.InitialEquity <= 0 || input.InitialEquity > maxOptionEquity {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("initial equity must be finite and in (0, %g]", maxOptionEquity)
	}
	if len(input.Positions) == 0 || len(input.Positions) > maxOptionAnalyticsPositions {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("position count must be in [1, %d]", maxOptionAnalyticsPositions)
	}
	if len(input.Snapshots) == 0 || len(input.Snapshots) > maxOptionAnalyticsSnapshots {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot count must be in [1, %d]", maxOptionAnalyticsSnapshots)
	}
	if len(input.Positions) > maxOptionAnalyticsMarks/len(input.Snapshots) {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("position/snapshot product exceeds %d", maxOptionAnalyticsMarks)
	}

	positions := append([]OptionAnalyticsPosition(nil), input.Positions...)
	contracts := make(map[string]OptionAnalyticsContract, len(positions))
	positionIDs := make(map[string]struct{}, len(positions))
	underlying := ""
	for i := range positions {
		p := &positions[i]
		if !validOptionAnalyticsID(p.ID, maxOptionAnalyticsIDLength) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %d has invalid ID", i)
		}
		if _, exists := positionIDs[p.ID]; exists {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("duplicate position ID %q", p.ID)
		}
		positionIDs[p.ID] = struct{}{}
		p.Contract.Expiration = normalizeOptionAnalyticsTime(p.Contract.Expiration)
		if err := validateOptionAnalyticsContract(p.Contract); err != nil {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %q: %v", p.ID, err)
		}
		if underlying == "" {
			underlying = p.Contract.Underlying
		} else if p.Contract.Underlying != underlying {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("all positions must use one underlying")
		}
		if prior, exists := contracts[p.Contract.ID]; exists && !sameOptionAnalyticsContract(prior, p.Contract) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("contract ID %q has conflicting definitions", p.Contract.ID)
		}
		contracts[p.Contract.ID] = p.Contract
		if p.Quantity == 0 || p.Quantity < -maxOptionContractsPerLot || p.Quantity > maxOptionContractsPerLot {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %q quantity must be nonzero and in [%d, %d]", p.ID, -maxOptionContractsPerLot, maxOptionContractsPerLot)
		}
		if !finiteOptionAnalytics(p.EntryPremium) || p.EntryPremium < 0 || p.EntryPremium > maxOptionPrice {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %q entry premium must be finite and in [0, %g]", p.ID, maxOptionPrice)
		}
		if p.EntryAt.IsZero() {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %q entry time is required", p.ID)
		}
		p.EntryAt = normalizeOptionAnalyticsTime(p.EntryAt)
		if p.EntryAt.After(p.Contract.Expiration) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %q starts after expiration", p.ID)
		}
	}
	if len(contracts) > maxOptionAnalyticsContracts {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("contract count exceeds %d", maxOptionAnalyticsContracts)
	}
	sort.Slice(positions, func(i, j int) bool { return positions[i].ID < positions[j].ID })

	snapshots := make([]OptionChainSnapshot, len(input.Snapshots))
	contractIDs := make(map[string]OptionAnalyticsContract, len(contracts))
	totalQuotes := 0
	for id, contract := range contracts {
		contractIDs[id] = contract
	}
	for i, source := range input.Snapshots {
		if source.AsOf.IsZero() {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d requires an as-of time", i)
		}
		snapshot := source
		snapshot.AsOf = normalizeOptionAnalyticsTime(source.AsOf)
		if i > 0 && !snapshot.AsOf.After(snapshots[i-1].AsOf) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d is not strictly after snapshot %d", i, i-1)
		}
		if !finiteOptionAnalytics(snapshot.UnderlyingSpot) || snapshot.UnderlyingSpot < 0.01 || snapshot.UnderlyingSpot > maxOptionPrice {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d spot must be finite and in [0.01, %g]", i, maxOptionPrice)
		}
		if !finiteOptionAnalytics(snapshot.Rate) || snapshot.Rate < -1 || snapshot.Rate > 1 {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d rate must be finite and in [-1, 1]", i)
		}
		if !finiteOptionAnalytics(snapshot.DividendYield) || snapshot.DividendYield < 0 || snapshot.DividendYield > 1 {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d dividend yield must be finite and in [0, 1]", i)
		}
		if len(snapshot.Quotes) > maxOptionAnalyticsQuotes {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d quote count exceeds %d", i, maxOptionAnalyticsQuotes)
		}
		totalQuotes += len(snapshot.Quotes)
		if totalQuotes > maxOptionAnalyticsAllQuotes {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("total quote count exceeds %d", maxOptionAnalyticsAllQuotes)
		}
		snapshot.Quotes = append([]OptionAnalyticsQuote(nil), snapshot.Quotes...)
		seenQuotes := make(map[string]struct{}, len(snapshot.Quotes))
		for j := range snapshot.Quotes {
			quote := &snapshot.Quotes[j]
			quote.Contract.Expiration = normalizeOptionAnalyticsTime(quote.Contract.Expiration)
			if err := validateOptionAnalyticsContract(quote.Contract); err != nil {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d quote %d: %v", i, j, err)
			}
			if quote.Contract.Underlying != underlying {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d mixes underlyings", i)
			}
			if !finiteOptionAnalytics(quote.Bid) || !finiteOptionAnalytics(quote.Ask) || quote.Bid < 0 || quote.Ask < quote.Bid || quote.Ask > maxOptionPrice {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d quote %q has invalid bid/ask", i, quote.Contract.ID)
			}
			if _, exists := seenQuotes[quote.Contract.ID]; exists {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d repeats contract %q", i, quote.Contract.ID)
			}
			seenQuotes[quote.Contract.ID] = struct{}{}
			if prior, exists := contractIDs[quote.Contract.ID]; exists && !sameOptionAnalyticsContract(prior, quote.Contract) {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("contract ID %q changes definition", quote.Contract.ID)
			}
			if _, exists := contractIDs[quote.Contract.ID]; !exists && len(contractIDs) >= maxOptionAnalyticsContracts {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("contract count exceeds %d", maxOptionAnalyticsContracts)
			}
			contractIDs[quote.Contract.ID] = quote.Contract
		}
		snapshots[i] = snapshot
	}
	if len(contractIDs) > maxOptionAnalyticsContracts {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("contract count exceeds %d", maxOptionAnalyticsContracts)
	}
	lastSnapshot := snapshots[len(snapshots)-1].AsOf
	for _, position := range positions {
		if position.EntryAt.After(lastSnapshot) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("position %q starts after the final snapshot", position.ID)
		}
	}

	result := OptionAnalyticsResult{Marks: make([]OptionPortfolioMark, 0, len(snapshots))}
	peakEquity := input.InitialEquity
	var peakAt *time.Time
	var maximumDrawdown float64
	var maximumDrawdownPeakAt, maximumDrawdownTroughAt *time.Time
	for snapshotIndex, snapshot := range snapshots {
		quotes := make(map[string]OptionAnalyticsQuote, len(snapshot.Quotes))
		for _, quote := range snapshot.Quotes {
			quotes[quote.Contract.ID] = quote
		}
		mark := OptionPortfolioMark{
			AsOf:           snapshot.AsOf,
			UnderlyingSpot: snapshot.UnderlyingSpot,
			Positions:      make([]OptionPositionMark, 0, len(positions)),
		}
		for _, position := range positions {
			if snapshot.AsOf.Before(position.EntryAt) {
				continue
			}
			if snapshot.AsOf.After(position.Contract.Expiration) {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d follows expiration for contract %q", snapshotIndex, position.Contract.ID)
			}
			quote, exists := quotes[position.Contract.ID]
			if !exists {
				return OptionAnalyticsResult{}, fmt.Errorf("%w: snapshot %d (%s), position %q, contract %q", ErrMissingOptionAnalyticsQuote, snapshotIndex, snapshot.AsOf.Format(time.RFC3339Nano), position.ID, position.Contract.ID)
			}
			if !sameOptionAnalyticsContract(position.Contract, quote.Contract) {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d quote definition differs for contract %q", snapshotIndex, position.Contract.ID)
			}
			positionMark, err := markOptionPosition(position, quote, snapshot)
			if err != nil {
				return OptionAnalyticsResult{}, err
			}
			mark.Positions = append(mark.Positions, positionMark)
			var ok bool
			mark.UnrealizedPnL, ok = finiteOptionAnalyticsSum(mark.UnrealizedPnL, positionMark.UnrealizedPnL)
			if !ok {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d total P&L is nonfinite", snapshotIndex)
			}
			if position.Contract.Type == pricing.Call {
				mark.CallUnrealizedPnL, ok = finiteOptionAnalyticsSum(mark.CallUnrealizedPnL, positionMark.UnrealizedPnL)
			} else {
				mark.PutUnrealizedPnL, ok = finiteOptionAnalyticsSum(mark.PutUnrealizedPnL, positionMark.UnrealizedPnL)
			}
			if !ok {
				return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d side-attributed P&L is nonfinite", snapshotIndex)
			}
		}
		mark.ModelEquity, _ = finiteOptionAnalyticsSum(input.InitialEquity, mark.UnrealizedPnL)
		if !finiteOptionAnalytics(mark.ModelEquity) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d model equity is nonfinite", snapshotIndex)
		}
		if mark.ModelEquity > peakEquity {
			peakEquity = mark.ModelEquity
			peakAt = timePointer(snapshot.AsOf)
		}
		mark.PeakModelEquity = peakEquity
		mark.DrawdownPct = (peakEquity - mark.ModelEquity) / peakEquity * 100
		if !finiteOptionAnalytics(mark.DrawdownPct) {
			return OptionAnalyticsResult{}, optionAnalyticsInputError("snapshot %d drawdown is nonfinite", snapshotIndex)
		}
		if mark.DrawdownPct > maximumDrawdown {
			maximumDrawdown = mark.DrawdownPct
			maximumDrawdownPeakAt = cloneTimePointer(peakAt)
			maximumDrawdownTroughAt = timePointer(snapshot.AsOf)
		}
		result.Marks = append(result.Marks, mark)
	}

	ending := result.Marks[len(result.Marks)-1]
	winners := 0
	for _, position := range ending.Positions {
		if position.UnrealizedPnL > 0 {
			winners++
		}
	}
	winRate := float64(winners) / float64(len(ending.Positions)) * 100
	if !finiteOptionAnalytics(winRate) {
		return OptionAnalyticsResult{}, optionAnalyticsInputError("position win rate is nonfinite")
	}
	result.Summary = OptionAnalyticsSummary{
		InitialEquity:           input.InitialEquity,
		EndingModelEquity:       ending.ModelEquity,
		EndingUnrealizedPnL:     ending.UnrealizedPnL,
		EndingCallUnrealizedPnL: ending.CallUnrealizedPnL,
		EndingPutUnrealizedPnL:  ending.PutUnrealizedPnL,
		PositionCount:           len(ending.Positions),
		WinningPositionCount:    winners,
		PositionWinRatePct:      winRate,
		MaxDrawdownPct:          maximumDrawdown,
		MaxDrawdownPeakAt:       maximumDrawdownPeakAt,
		MaxDrawdownTroughAt:     maximumDrawdownTroughAt,
	}
	return result, nil
}

func markOptionPosition(position OptionAnalyticsPosition, quote OptionAnalyticsQuote, snapshot OptionChainSnapshot) (OptionPositionMark, error) {
	midpoint := quote.Bid/2 + quote.Ask/2
	signedContracts := float64(position.Quantity) * float64(position.Contract.Multiplier)
	value := signedContracts * midpoint
	pnl := signedContracts * (midpoint - position.EntryPremium)
	if !finiteOptionAnalytics(midpoint) || !finiteOptionAnalytics(value) || !finiteOptionAnalytics(pnl) {
		return OptionPositionMark{}, optionAnalyticsInputError("position %q produces nonfinite midpoint value or P&L", position.ID)
	}
	mark := OptionPositionMark{
		PositionID:     position.ID,
		ContractID:     position.Contract.ID,
		Type:           position.Contract.Type,
		Quantity:       position.Quantity,
		Multiplier:     position.Contract.Multiplier,
		EntryPremium:   position.EntryPremium,
		MarketMidpoint: midpoint,
		SignedValue:    value,
		UnrealizedPnL:  pnl,
		PricingStatus:  OptionPricingIVUnavailable,
	}
	if snapshot.AsOf.Equal(position.Contract.Expiration) {
		model, err := pricing.Calculate(pricing.Inputs{
			Option: position.Contract.Type, Spot: snapshot.UnderlyingSpot, Strike: position.Contract.Strike,
			Years: 0, Rate: snapshot.Rate, DividendYield: snapshot.DividendYield, Volatility: 0.2,
		})
		if err != nil {
			return OptionPositionMark{}, optionAnalyticsInputError("position %q expiry model: %v", position.ID, err)
		}
		mark.ModelPrice = floatPointer(model.Price)
		mark.PricingStatus = OptionPricingIntrinsicAtExpiration
		return mark, nil
	}
	years := position.Contract.Expiration.Sub(snapshot.AsOf).Hours() / (24 * 365)
	if years < 1e-6 || years > 10 {
		mark.PricingStatus = OptionPricingTimeOutsideDomain
		return mark, nil
	}
	if midpoint <= 0 {
		return mark, nil
	}
	modelInput := pricing.Inputs{
		Option: position.Contract.Type, Spot: snapshot.UnderlyingSpot, Strike: position.Contract.Strike,
		Years: years, Rate: snapshot.Rate, DividendYield: snapshot.DividendYield, Volatility: 0.2,
	}
	iv, err := pricing.ImpliedVolatility(modelInput, midpoint)
	if err == nil {
		modelInput.Volatility = iv
		model, modelErr := pricing.Calculate(modelInput)
		if modelErr == nil && model.GreeksAvailable {
			scale := float64(position.Quantity) * float64(position.Contract.Multiplier)
			greeks := OptionPositionGreeks{
				Delta: model.Delta * scale,
				Gamma: model.Gamma * scale,
				Vega:  model.Vega * scale,
				Theta: model.Theta * scale,
				Rho:   model.Rho * scale,
			}
			for _, value := range []float64{model.Price, iv, greeks.Delta, greeks.Gamma, greeks.Vega, greeks.Theta, greeks.Rho} {
				if !finiteOptionAnalytics(value) {
					return OptionPositionMark{}, optionAnalyticsInputError("position %q produces nonfinite model output", position.ID)
				}
			}
			mark.ModelPrice = floatPointer(model.Price)
			mark.ImpliedVol = floatPointer(iv)
			mark.Greeks = &greeks
			mark.PricingStatus = OptionPricingModeled
		}
	}
	return mark, nil
}

func validateOptionAnalyticsContract(contract OptionAnalyticsContract) error {
	if !validOptionAnalyticsID(contract.ID, maxOptionAnalyticsIDLength) {
		return errors.New("invalid contract ID")
	}
	if !validOptionAnalyticsID(contract.Underlying, maxOptionAnalyticsSymbolLen) {
		return errors.New("invalid underlying")
	}
	if contract.Type != pricing.Call && contract.Type != pricing.Put {
		return errors.New("option type must be call or put")
	}
	if !finiteOptionAnalytics(contract.Strike) || contract.Strike < 0.01 || contract.Strike > maxOptionPrice {
		return errors.New("strike outside supported bounds")
	}
	if contract.Expiration.IsZero() {
		return errors.New("expiration is required")
	}
	if contract.Multiplier <= 0 || contract.Multiplier > maxOptionMultiplier {
		return errors.New("multiplier outside supported bounds")
	}
	return nil
}

func sameOptionAnalyticsContract(left, right OptionAnalyticsContract) bool {
	return left.ID == right.ID && left.Underlying == right.Underlying && left.Type == right.Type &&
		left.Strike == right.Strike && left.Expiration.Equal(right.Expiration) && left.Multiplier == right.Multiplier
}

func validOptionAnalyticsID(value string, maximum int) bool {
	return value != "" && strings.TrimSpace(value) == value && len(value) <= maximum
}

func normalizeOptionAnalyticsTime(value time.Time) time.Time {
	return value.Round(0).UTC()
}

func finiteOptionAnalytics(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func finiteOptionAnalyticsSum(left, right float64) (float64, bool) {
	sum := left + right
	return sum, finiteOptionAnalytics(sum)
}

func optionAnalyticsInputError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidOptionAnalyticsInput, fmt.Sprintf(format, args...))
}

func floatPointer(value float64) *float64 { return &value }

func timePointer(value time.Time) *time.Time { return &value }

func cloneTimePointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
