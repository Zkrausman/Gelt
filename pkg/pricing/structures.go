package pricing

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

const (
	maxStructureLegs    = 4
	maxStructureSize    = 10_000
	maxStructurePremium = 1_000_000.0
)

// ErrInvalidStructure reports a malformed or unsupported multi-leg structure.
var ErrInvalidStructure = errors.New("invalid option structure")

// StructureKind identifies one supported, equal-size European option shape.
type StructureKind string

const (
	// VerticalSpread is a same-type, opposite-side, equal-size two-strike spread.
	VerticalSpread StructureKind = "vertical_spread"
	// IronCondor is a four-leg, defined-risk combination of a put and call spread.
	IronCondor StructureKind = "iron_condor"
	// Straddle is an equal-size call and put at the same strike on the same side.
	Straddle StructureKind = "straddle"
	// Strangle is an equal-size call and put at ordered, different strikes on the same side.
	Strangle StructureKind = "strangle"
)

// StructureLeg describes one supplied option position. Quantity is signed
// (positive long, negative short); Premium and Strike are per option share;
// Multiplier is explicit and is never assumed to be 100. Volatility is an
// annualized decimal used only for model value and Greeks.
type StructureLeg struct {
	Option     OptionType
	Strike     float64
	Quantity   int64
	Multiplier int64
	Premium    float64
	Volatility float64
}

// OptionStructure is a named shape made from explicitly supplied option legs.
// Legs may be in any order. All legs represent the same expiration.
type OptionStructure struct {
	Kind StructureKind
	Legs []StructureLeg
}

// StructureMarket holds the shared spot, maturity, and rate assumptions for
// the legs. Each leg supplies its own annualized volatility.
type StructureMarket struct {
	Spot          float64
	Years         float64
	Rate          float64
	DividendYield float64
}

// StructureGreeks contains signed, quantity- and multiplier-scaled sensitivities.
// Vega and rho are per absolute 1.0 change; theta is per model year.
type StructureGreeks struct {
	Delta float64
	Gamma float64
	Vega  float64
	Theta float64
	Rho   float64
}

// PayoffLimit describes an extreme signed expiration P&L. Value is the maximum
// P&L for MaxProfit and the minimum P&L for MaxLoss. Thus MaxLoss is normally
// negative; either value can be positive when the structure guarantees a gain
// or loss. When Unbounded is true, Value is ignored and the corresponding limit
// is positive infinity for MaxProfit or negative infinity for MaxLoss.
type PayoffLimit struct {
	Value     float64
	Unbounded bool
}

// BreakEvenRegion represents a set of nonnegative terminal underlying prices
// at which expiration P&L is numerically zero. Equal finite endpoints denote
// an isolated break-even point. UpperUnbounded denotes [LowerSpot, +infinity).
type BreakEvenRegion struct {
	LowerSpot      float64
	UpperSpot      float64
	UpperUnbounded bool
}

// ExpirationPayoff summarizes the signed P&L over all terminal underlying
// prices S >= 0, including finite extrema, unbounded tails, and break-even
// points or flat break-even intervals.
type ExpirationPayoff struct {
	MaxProfit        PayoffLimit
	MaxLoss          PayoffLimit
	BreakEvenRegions []BreakEvenRegion
}

// StructureAnalysis contains the signed net theoretical value and position-
// scaled Greeks at one supplied market point, plus the entry-premium-based
// expiration payoff profile. NetGreeks is nil at exact expiration, where this
// API defines intrinsic value but not Greeks.
type StructureAnalysis struct {
	NetModelValue float64
	NetGreeks     *StructureGreeks
	Expiration    ExpirationPayoff
}

// AnalyzeStructure computes the sum of per-leg Black-Scholes values and Greeks
// and the structure's entry-premium-based expiration profile. It performs no
// market-data access, volatility calibration, strategy selection, or execution.
// All legs use one supplied spot, time, rate, and dividend yield; volatility is
// supplied independently for each leg. At exact expiration NetGreeks is nil.
func AnalyzeStructure(structure OptionStructure, market StructureMarket) (StructureAnalysis, error) {
	legs, err := validateStructure(structure, true)
	if err != nil {
		return StructureAnalysis{}, err
	}
	if !validStructureMarket(market) {
		return StructureAnalysis{}, ErrModelDomain
	}
	expiration, err := expirationPayoff(legs)
	if err != nil {
		return StructureAnalysis{}, err
	}

	var modelValue float64
	greeks := StructureGreeks{}
	greeksAvailable := true
	for _, leg := range legs {
		model, calculateErr := Calculate(Inputs{
			Option: leg.Option, Spot: market.Spot, Strike: leg.Strike,
			Years: market.Years, Rate: market.Rate, DividendYield: market.DividendYield,
			Volatility: leg.Volatility,
		})
		if calculateErr != nil {
			return StructureAnalysis{}, calculateErr
		}
		scale := float64(leg.Quantity) * float64(leg.Multiplier)
		modelValue, err = finiteStructureSum(modelValue, model.Price*scale)
		if err != nil {
			return StructureAnalysis{}, err
		}
		if !model.GreeksAvailable {
			greeksAvailable = false
			continue
		}
		greeks.Delta, err = finiteStructureSum(greeks.Delta, model.Delta*scale)
		if err != nil {
			return StructureAnalysis{}, err
		}
		greeks.Gamma, err = finiteStructureSum(greeks.Gamma, model.Gamma*scale)
		if err != nil {
			return StructureAnalysis{}, err
		}
		greeks.Vega, err = finiteStructureSum(greeks.Vega, model.Vega*scale)
		if err != nil {
			return StructureAnalysis{}, err
		}
		greeks.Theta, err = finiteStructureSum(greeks.Theta, model.Theta*scale)
		if err != nil {
			return StructureAnalysis{}, err
		}
		greeks.Rho, err = finiteStructureSum(greeks.Rho, model.Rho*scale)
		if err != nil {
			return StructureAnalysis{}, err
		}
	}
	result := StructureAnalysis{NetModelValue: modelValue, Expiration: expiration}
	if greeksAvailable {
		result.NetGreeks = &greeks
	}
	return result, nil
}

// AnalyzeExpirationPayoff computes the signed expiration P&L profile from
// explicitly supplied strikes, sides, quantities, multipliers, and entry
// premiums. Volatility and market assumptions do not affect expiration payoff.
func AnalyzeExpirationPayoff(structure OptionStructure) (ExpirationPayoff, error) {
	legs, err := validateStructure(structure, false)
	if err != nil {
		return ExpirationPayoff{}, err
	}
	return expirationPayoff(legs)
}

// PayoffAtExpiration returns signed position P&L at one nonnegative terminal
// underlying price. Premiums and option intrinsic values are per share; signed
// quantity and explicit multiplier scale each leg.
func PayoffAtExpiration(structure OptionStructure, terminalSpot float64) (float64, error) {
	legs, err := validateStructure(structure, false)
	if err != nil {
		return 0, err
	}
	if !finite(terminalSpot) || terminalSpot < 0 {
		return 0, ErrModelDomain
	}
	value, _, err := payoffAt(legs, terminalSpot)
	return value, err
}

func validStructureMarket(market StructureMarket) bool {
	return finite(market.Spot) && finite(market.Years) && finite(market.Rate) && finite(market.DividendYield) &&
		market.Spot >= 0.01 && market.Spot <= 1e6 &&
		(market.Years == 0 || (market.Years >= 1e-6 && market.Years <= 10)) &&
		market.Rate >= -1 && market.Rate <= 1 && market.DividendYield >= 0 && market.DividendYield <= 1
}

func validateStructure(structure OptionStructure, requireVolatility bool) ([]StructureLeg, error) {
	if len(structure.Legs) < 2 || len(structure.Legs) > maxStructureLegs {
		return nil, structureInputError("leg count must be 2 or 4")
	}
	legs := append([]StructureLeg(nil), structure.Legs...)
	for i, leg := range legs {
		if leg.Option != Call && leg.Option != Put {
			return nil, structureInputError("leg %d option must be call or put", i)
		}
		if !finite(leg.Strike) || leg.Strike < 0.01 || leg.Strike > 1e6 {
			return nil, structureInputError("leg %d strike is outside [0.01, 1e6]", i)
		}
		if leg.Quantity == 0 || leg.Quantity < -maxStructureSize || leg.Quantity > maxStructureSize {
			return nil, structureInputError("leg %d quantity must be nonzero and in [%d, %d]", i, -maxStructureSize, maxStructureSize)
		}
		if leg.Multiplier <= 0 || leg.Multiplier > maxStructureSize {
			return nil, structureInputError("leg %d multiplier must be in [1, %d]", i, maxStructureSize)
		}
		if !finite(leg.Premium) || leg.Premium < 0 || leg.Premium > maxStructurePremium {
			return nil, structureInputError("leg %d premium must be finite and in [0, %g]", i, maxStructurePremium)
		}
		if requireVolatility && (!finite(leg.Volatility) || leg.Volatility < minVolatility || leg.Volatility > maxVolatility) {
			return nil, structureInputError("leg %d volatility must be finite and in [%g, %g]", i, minVolatility, maxVolatility)
		}
	}
	sort.Slice(legs, func(i, j int) bool {
		if legs[i].Option != legs[j].Option {
			return legs[i].Option < legs[j].Option
		}
		if legs[i].Strike != legs[j].Strike {
			return legs[i].Strike < legs[j].Strike
		}
		if legs[i].Quantity != legs[j].Quantity {
			return legs[i].Quantity < legs[j].Quantity
		}
		if legs[i].Multiplier != legs[j].Multiplier {
			return legs[i].Multiplier < legs[j].Multiplier
		}
		return legs[i].Premium < legs[j].Premium
	})
	if err := validateStructureShape(structure.Kind, legs); err != nil {
		return nil, err
	}
	return legs, nil
}

func validateStructureShape(kind StructureKind, legs []StructureLeg) error {
	switch kind {
	case VerticalSpread:
		if len(legs) != 2 || legs[0].Option != legs[1].Option || legs[0].Strike == legs[1].Strike || !sameStructureSize(legs[0], legs[1]) || sameSign(legs[0].Quantity, legs[1].Quantity) {
			return structureInputError("vertical spread requires two different strikes of one option type, with equal size on opposite sides")
		}
	case Straddle, Strangle:
		if len(legs) != 2 || legs[0].Option == legs[1].Option || !sameStructureSize(legs[0], legs[1]) || !sameSign(legs[0].Quantity, legs[1].Quantity) {
			return structureInputError("%s requires one call and one put of equal size on the same side", kind)
		}
		put, call := optionPair(legs)
		if (kind == Straddle && put.Strike != call.Strike) || (kind == Strangle && put.Strike >= call.Strike) {
			if kind == Straddle {
				return structureInputError("straddle requires equal call and put strikes")
			}
			return structureInputError("strangle requires a lower put strike and higher call strike")
		}
	case IronCondor:
		if len(legs) != 4 {
			return structureInputError("iron condor requires four legs")
		}
		puts, calls := make([]StructureLeg, 0, 2), make([]StructureLeg, 0, 2)
		for _, leg := range legs {
			if leg.Option == Put {
				puts = append(puts, leg)
			} else {
				calls = append(calls, leg)
			}
		}
		if len(puts) != 2 || len(calls) != 2 || puts[0].Strike >= puts[1].Strike || calls[0].Strike >= calls[1].Strike || puts[1].Strike >= calls[0].Strike {
			return structureInputError("iron condor requires ordered put and call wings with separated short strikes")
		}
		for i := 1; i < len(legs); i++ {
			if !sameStructureSize(legs[0], legs[i]) {
				return structureInputError("iron condor legs must have equal quantities and multipliers")
			}
		}
		shortCondor := puts[0].Quantity > 0 && puts[1].Quantity < 0 && calls[0].Quantity < 0 && calls[1].Quantity > 0
		longCondor := puts[0].Quantity < 0 && puts[1].Quantity > 0 && calls[0].Quantity > 0 && calls[1].Quantity < 0
		if !shortCondor && !longCondor {
			return structureInputError("iron condor requires either the standard short or long wing orientation")
		}
	default:
		return structureInputError("unsupported structure kind %q", kind)
	}
	return nil
}

func optionPair(legs []StructureLeg) (put, call StructureLeg) {
	for _, leg := range legs {
		if leg.Option == Put {
			put = leg
		} else {
			call = leg
		}
	}
	return put, call
}

func sameStructureSize(left, right StructureLeg) bool {
	leftQuantity, rightQuantity := left.Quantity, right.Quantity
	if leftQuantity < 0 {
		leftQuantity = -leftQuantity
	}
	if rightQuantity < 0 {
		rightQuantity = -rightQuantity
	}
	return leftQuantity == rightQuantity && left.Multiplier == right.Multiplier
}

func sameSign(left, right int64) bool { return (left < 0) == (right < 0) }

func expirationPayoff(legs []StructureLeg) (ExpirationPayoff, error) {
	knots := make([]float64, 1, len(legs)+1)
	for _, leg := range legs {
		knots = append(knots, leg.Strike)
	}
	sort.Float64s(knots)
	uniqueKnots := knots[:0]
	for _, knot := range knots {
		if len(uniqueKnots) == 0 || uniqueKnots[len(uniqueKnots)-1] != knot {
			uniqueKnots = append(uniqueKnots, knot)
		}
	}

	maximum, minimum := math.Inf(-1), math.Inf(1)
	values := make([]float64, len(uniqueKnots))
	for i, knot := range uniqueKnots {
		value, _, err := payoffAt(legs, knot)
		if err != nil {
			return ExpirationPayoff{}, err
		}
		values[i] = value
		maximum = math.Max(maximum, value)
		minimum = math.Min(minimum, value)
	}
	tailSlope := 0.0
	for _, leg := range legs {
		if leg.Option == Call {
			tailSlope += float64(leg.Quantity) * float64(leg.Multiplier)
		}
	}
	result := ExpirationPayoff{
		MaxProfit:        PayoffLimit{Value: maximum},
		MaxLoss:          PayoffLimit{Value: minimum},
		BreakEvenRegions: make([]BreakEvenRegion, 0),
	}
	if tailSlope > 0 {
		result.MaxProfit = PayoffLimit{Unbounded: true}
	} else if tailSlope < 0 {
		result.MaxLoss = PayoffLimit{Unbounded: true}
	}
	result.BreakEvenRegions = findBreakEvenRegions(legs, uniqueKnots, values, tailSlope)
	return result, nil
}

func payoffAt(legs []StructureLeg, spot float64) (float64, float64, error) {
	var total, compensation, scale float64
	for _, leg := range legs {
		intrinsic := math.Max(spot-leg.Strike, 0)
		if leg.Option == Put {
			intrinsic = math.Max(leg.Strike-spot, 0)
		}
		contribution := float64(leg.Quantity) * float64(leg.Multiplier) * (intrinsic - leg.Premium)
		if !finite(contribution) {
			return 0, 0, ErrModelDomain
		}
		y := contribution - compensation
		next := total + y
		compensation = (next - total) - y
		total = next
		scale += math.Abs(contribution)
	}
	if !finite(total) || !finite(scale) {
		return 0, 0, ErrModelDomain
	}
	return total, scale, nil
}

func findBreakEvenRegions(legs []StructureLeg, knots, values []float64, tailSlope float64) []BreakEvenRegion {
	regions := make([]BreakEvenRegion, 0)
	zeroAt := make([]bool, len(knots))
	for i, knot := range knots {
		_, scale, _ := payoffAt(legs, knot)
		zeroAt[i] = numericallyZero(values[i], scale)
		if zeroAt[i] {
			regions = append(regions, BreakEvenRegion{LowerSpot: knot, UpperSpot: knot})
		}
	}
	for i := 0; i+1 < len(knots); i++ {
		if zeroAt[i] && zeroAt[i+1] {
			regions = append(regions, BreakEvenRegion{LowerSpot: knots[i], UpperSpot: knots[i+1]})
			continue
		}
		if zeroAt[i] || zeroAt[i+1] || (values[i] < 0) == (values[i+1] < 0) {
			continue
		}
		root := knots[i] + (knots[i+1]-knots[i])*(-values[i])/(values[i+1]-values[i])
		if finite(root) && root >= knots[i] && root <= knots[i+1] {
			regions = append(regions, BreakEvenRegion{LowerSpot: root, UpperSpot: root})
		}
	}
	last := len(knots) - 1
	lastSpot := knots[last]
	if tailSlope == 0 {
		if zeroAt[last] {
			regions = append(regions, BreakEvenRegion{LowerSpot: lastSpot, UpperUnbounded: true})
		}
	} else if !zeroAt[last] {
		root := lastSpot - values[last]/tailSlope
		if finite(root) && root > lastSpot {
			regions = append(regions, BreakEvenRegion{LowerSpot: root, UpperSpot: root})
		}
	}
	return mergeBreakEvenRegions(regions)
}

func numericallyZero(value, scale float64) bool {
	if value == 0 {
		return true
	}
	const ulps = 32.0
	tolerance := ulps * (math.Nextafter(1, 2) - 1) * scale
	return scale > 0 && math.Abs(value) <= tolerance
}

func mergeBreakEvenRegions(regions []BreakEvenRegion) []BreakEvenRegion {
	sort.Slice(regions, func(i, j int) bool {
		if regions[i].LowerSpot != regions[j].LowerSpot {
			return regions[i].LowerSpot < regions[j].LowerSpot
		}
		if regions[i].UpperUnbounded != regions[j].UpperUnbounded {
			return regions[i].UpperUnbounded
		}
		return regions[i].UpperSpot < regions[j].UpperSpot
	})
	merged := make([]BreakEvenRegion, 0, len(regions))
	for _, region := range regions {
		if len(merged) == 0 {
			merged = append(merged, region)
			continue
		}
		last := &merged[len(merged)-1]
		if last.UpperUnbounded {
			continue
		}
		if region.LowerSpot > last.UpperSpot {
			merged = append(merged, region)
			continue
		}
		if region.UpperUnbounded {
			last.UpperUnbounded = true
		} else if region.UpperSpot > last.UpperSpot {
			last.UpperSpot = region.UpperSpot
		}
	}
	return merged
}

func finiteStructureSum(left, right float64) (float64, error) {
	sum := left + right
	if !finite(right) || !finite(sum) {
		return 0, ErrModelDomain
	}
	return sum, nil
}

func structureInputError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidStructure, fmt.Sprintf(format, args...))
}
