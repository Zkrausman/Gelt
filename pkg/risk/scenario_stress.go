package risk

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"gelt/pkg/pricing"
)

const (
	maxOptionStressPositions             = 200
	maxOptionStressAxisValues            = 9
	maxOptionStressScenarios             = 729
	maxOptionStressPositionScenarioCells = 25_000
	maxOptionStressDays                  = 3_650.0
	minOptionStressVolatility            = 0.01
	maxOptionStressVolatility            = 5.0
)

// ErrInvalidOptionStressInput reports malformed or unsupported caller data.
var ErrInvalidOptionStressInput = errors.New("invalid option stress input")

// OptionStressPosition is one explicitly supplied vanilla option position.
// ImpliedVolatility is a caller-provided annualized decimal, not a value fetched
// or inferred by this API. Quantity is signed: positive is long, negative short.
type OptionStressPosition struct {
	ID                string             `json:"id"`
	OptionType        pricing.OptionType `json:"option_type"`
	Strike            float64            `json:"strike"`
	Expiration        time.Time          `json:"expiration"`
	Quantity          int64              `json:"quantity"`
	Multiplier        int64              `json:"multiplier"`
	ImpliedVolatility float64            `json:"implied_volatility"`
}

// OptionStressGrid declares three independent axes for the Cartesian shock
// grid. SpotMultipliers scale the reference spot (1.10 means +10%); each
// VolatilityShifts value is added to each position's supplied decimal IV
// (0.10 means +10 volatility percentage points); DecayDays advances the
// as-of time by 24-hour days without crossing or settling an expiration.
type OptionStressGrid struct {
	SpotMultipliers  []float64 `json:"spot_multipliers"`
	VolatilityShifts []float64 `json:"volatility_shifts"`
	DecayDays        []float64 `json:"decay_days"`
}

// OptionStressInput is a deterministic offline request for one underlying.
// Rates use the same continuous European Black-Scholes conventions as
// pkg/pricing. Positions, volatility observations and shocks are supplied by
// the caller; data provenance is not independently verified.
type OptionStressInput struct {
	Underlying    string                 `json:"underlying"`
	AsOf          time.Time              `json:"as_of"`
	Spot          float64                `json:"spot"`
	RiskFreeRate  float64                `json:"risk_free_rate"`
	DividendYield float64                `json:"dividend_yield"`
	Positions     []OptionStressPosition `json:"positions"`
	Grid          OptionStressGrid       `json:"grid"`
}

// OptionStressCoverage identifies whether an aggregate includes every supplied
// position. MissingPositionIDs is sorted. A nil aggregate with incomplete
// coverage means unavailable, never an assumed zero.
type OptionStressCoverage struct {
	RequiredCount      int      `json:"required_count"`
	AvailableCount     int      `json:"available_count"`
	MissingPositionIDs []string `json:"missing_position_ids"`
}

// OptionStressGreeks contains signed position-scaled Greeks. Delta and gamma
// are per underlying unit; vega and rho are per absolute 1.0 change; theta is
// per model year. All are in caller-supplied quote units.
type OptionStressGreeks struct {
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Theta float64 `json:"theta"`
	Vega  float64 `json:"vega"`
	Rho   float64 `json:"rho"`
}

// OptionStressUnavailableReason is a fixed explanation for a nil scenario
// value or Greek. It never substitutes a fallback estimate.
type OptionStressUnavailableReason string

const (
	OptionStressSpotOutsideDomain  OptionStressUnavailableReason = "spot_outside_pricing_domain"
	OptionStressVolOutsideDomain   OptionStressUnavailableReason = "volatility_outside_pricing_domain"
	OptionStressTimeOutsideDomain  OptionStressUnavailableReason = "time_outside_pricing_domain"
	OptionStressBeyondExpiration   OptionStressUnavailableReason = "shock_beyond_expiration"
	OptionStressGreeksAtExpiration OptionStressUnavailableReason = "greeks_undefined_at_expiration"
	OptionStressModelUnavailable   OptionStressUnavailableReason = "model_unavailable"
)

// OptionStressIssue associates one unavailable metric with a supplied
// position. Metric is either "model_value" or "greeks".
type OptionStressIssue struct {
	PositionID string                        `json:"position_id"`
	Metric     string                        `json:"metric"`
	Reason     OptionStressUnavailableReason `json:"reason"`
}

// OptionStressValuation reports complete net values only when their coverage
// is complete. Values use signed quantity and explicit contract multiplier.
type OptionStressValuation struct {
	ModelValueStatus string               `json:"model_value_status"`
	NetModelValue    *float64             `json:"net_model_value"`
	NetGreeks        *OptionStressGreeks  `json:"net_greeks"`
	ValueCoverage    OptionStressCoverage `json:"value_coverage"`
	GreeksCoverage   OptionStressCoverage `json:"greeks_coverage"`
	Issues           []OptionStressIssue  `json:"issues"`
}

// OptionStressReference is the unschocked value at the supplied spot, IVs and
// as-of time. It is the comparison point for every grid scenario.
type OptionStressReference struct {
	Spot      float64               `json:"spot"`
	Valuation OptionStressValuation `json:"valuation"`
}

// OptionStressScenario is one Cartesian grid cell. NetValueChange is relative
// to the reference and is nil unless both scenario and reference values are
// complete.
type OptionStressScenario struct {
	SpotMultiplier  float64  `json:"spot_multiplier"`
	VolatilityShift float64  `json:"volatility_shift"`
	DecayDays       float64  `json:"decay_days"`
	Spot            float64  `json:"spot"`
	NetValueChange  *float64 `json:"net_value_change"`
	OptionStressValuation
}

// OptionIVSkewDiagnostic describes one expiry/option-type cross-section. The
// slope is ordinary least squares of supplied IV against log(strike/spot), in
// decimal-volatility units per unit log-moneyness. It is nil with fewer than
// two distinct strikes.
type OptionIVSkewDiagnostic struct {
	Expiration           time.Time          `json:"expiration"`
	OptionType           pricing.OptionType `json:"option_type"`
	DistinctStrikeCount  int                `json:"distinct_strike_count"`
	MinimumIV            float64            `json:"minimum_iv"`
	MedianIV             float64            `json:"median_iv"`
	MaximumIV            float64            `json:"maximum_iv"`
	SlopePerLogMoneyness *float64           `json:"slope_per_log_moneyness"`
	Status               string             `json:"status"`
}

// OptionIVTermPoint is an unweighted, unique-contract summary for one expiry.
type OptionIVTermPoint struct {
	Expiration       time.Time `json:"expiration"`
	DaysToExpiration float64   `json:"days_to_expiration"`
	ObservationCount int       `json:"observation_count"`
	MinimumIV        float64   `json:"minimum_iv"`
	MedianIV         float64   `json:"median_iv"`
	MaximumIV        float64   `json:"maximum_iv"`
}

// OptionIVTermStructure reports median supplied IV by expiration and, when at
// least two expirations exist, a descriptive least-squares slope in decimal IV
// per year. It does not interpolate, extrapolate or recommend a maturity.
type OptionIVTermStructure struct {
	Points       []OptionIVTermPoint `json:"points"`
	SlopePerYear *float64            `json:"slope_per_year"`
	Status       string              `json:"status"`
}

// OptionIVDiagnostics contains descriptive skew and term-structure summaries
// of the explicitly supplied position IVs. Repeated lots at the same
// expiry/type/strike count once and must carry the same IV.
type OptionIVDiagnostics struct {
	Skew          []OptionIVSkewDiagnostic `json:"skew"`
	TermStructure OptionIVTermStructure    `json:"term_structure"`
}

// OptionStressReport is a complete deterministic result. Scenarios are sorted
// by spot multiplier, volatility shift, then decay days; diagnostic groups are
// sorted by expiration and option type.
type OptionStressReport struct {
	DataBasis     string                 `json:"data_basis"`
	Underlying    string                 `json:"underlying"`
	AsOf          time.Time              `json:"as_of"`
	ReferenceSpot float64                `json:"reference_spot"`
	PositionCount int                    `json:"position_count"`
	Diagnostics   OptionIVDiagnostics    `json:"iv_diagnostics"`
	Reference     OptionStressReference  `json:"reference"`
	Scenarios     []OptionStressScenario `json:"scenarios"`
}

type optionStressSurfaceKey struct {
	expiration time.Time
	optionType pricing.OptionType
	strike     float64
}

type optionStressSurfacePoint struct {
	expiration time.Time
	optionType pricing.OptionType
	strike     float64
	iv         float64
}

type optionStressLinearPoint struct {
	x float64
	y float64
}

// AnalyzeOptionStress computes caller-declared spot, volatility and time-decay
// scenarios for explicitly supplied European option positions. It performs no
// network access, account lookup, strategy choice, recommendation, alert,
// circuit-breaker evaluation or execution. See OptionStressInput for units and
// bounds; unsupported scenario cells retain nil values and fixed reason codes.
func AnalyzeOptionStress(input OptionStressInput) (OptionStressReport, error) {
	normalized, err := normalizeOptionStressInput(input)
	if err != nil {
		return OptionStressReport{}, err
	}

	diagnostics := optionIVDiagnostics(normalized)
	referenceValuation, err := valueOptionStressPositions(normalized, normalized.Spot, 0, 0)
	if err != nil {
		return OptionStressReport{}, err
	}
	report := OptionStressReport{
		DataBasis: "caller_supplied_unverified", Underlying: normalized.Underlying,
		AsOf: normalized.AsOf, ReferenceSpot: normalized.Spot, PositionCount: len(normalized.Positions),
		Diagnostics: diagnostics,
		Reference:   OptionStressReference{Spot: normalized.Spot, Valuation: referenceValuation},
		Scenarios:   make([]OptionStressScenario, 0, len(normalized.Grid.SpotMultipliers)*len(normalized.Grid.VolatilityShifts)*len(normalized.Grid.DecayDays)),
	}
	for _, spotMultiplier := range normalized.Grid.SpotMultipliers {
		for _, volatilityShift := range normalized.Grid.VolatilityShifts {
			for _, decayDays := range normalized.Grid.DecayDays {
				spot := normalized.Spot * spotMultiplier
				valuation, valueErr := valueOptionStressPositions(normalized, spot, volatilityShift, decayDays)
				if valueErr != nil {
					return OptionStressReport{}, valueErr
				}
				scenario := OptionStressScenario{
					SpotMultiplier: spotMultiplier, VolatilityShift: volatilityShift,
					DecayDays: decayDays, Spot: spot,
					OptionStressValuation: valuation,
				}
				if scenario.NetModelValue != nil && referenceValuation.NetModelValue != nil {
					change := *scenario.NetModelValue - *referenceValuation.NetModelValue
					if !finitePortfolioRisk(change) {
						return OptionStressReport{}, optionStressInputError("scenario net value change is nonfinite")
					}
					scenario.NetValueChange = &change
				}
				report.Scenarios = append(report.Scenarios, scenario)
			}
		}
	}
	return report, nil
}

func normalizeOptionStressInput(source OptionStressInput) (OptionStressInput, error) {
	input := source
	if !validPortfolioRiskText(input.Underlying, maxPortfolioRiskNameLength) {
		return OptionStressInput{}, optionStressInputError("underlying is invalid")
	}
	if input.AsOf.IsZero() {
		return OptionStressInput{}, optionStressInputError("as_of is required")
	}
	input.AsOf = input.AsOf.Round(0).UTC()
	if !finitePortfolioRisk(input.Spot) || input.Spot < 0.01 || input.Spot > 1e6 {
		return OptionStressInput{}, optionStressInputError("spot must be finite and in [0.01, 1e6]")
	}
	if !finitePortfolioRisk(input.RiskFreeRate) || input.RiskFreeRate < -1 || input.RiskFreeRate > 1 {
		return OptionStressInput{}, optionStressInputError("risk_free_rate must be finite and in [-1, 1]")
	}
	if !finitePortfolioRisk(input.DividendYield) || input.DividendYield < 0 || input.DividendYield > 1 {
		return OptionStressInput{}, optionStressInputError("dividend_yield must be finite and in [0, 1]")
	}
	if len(input.Positions) < 1 || len(input.Positions) > maxOptionStressPositions {
		return OptionStressInput{}, optionStressInputError("positions must be in [1, %d]", maxOptionStressPositions)
	}
	positions := append([]OptionStressPosition(nil), input.Positions...)
	seenIDs := make(map[string]struct{}, len(positions))
	surfaceIVs := make(map[optionStressSurfaceKey]float64, len(positions))
	for index := range positions {
		position := &positions[index]
		if !validPortfolioRiskText(position.ID, maxPortfolioRiskIDLength) {
			return OptionStressInput{}, optionStressInputError("position %d has invalid ID", index)
		}
		if _, exists := seenIDs[position.ID]; exists {
			return OptionStressInput{}, optionStressInputError("duplicate position ID %q", position.ID)
		}
		seenIDs[position.ID] = struct{}{}
		if position.OptionType != pricing.Call && position.OptionType != pricing.Put {
			return OptionStressInput{}, optionStressInputError("position %q option_type must be call or put", position.ID)
		}
		if !finitePortfolioRisk(position.Strike) || position.Strike < 0.01 || position.Strike > 1e6 {
			return OptionStressInput{}, optionStressInputError("position %q strike must be finite and in [0.01, 1e6]", position.ID)
		}
		if position.Expiration.IsZero() {
			return OptionStressInput{}, optionStressInputError("position %q expiration is required", position.ID)
		}
		position.Expiration = position.Expiration.Round(0).UTC()
		daysToExpiration := position.Expiration.Sub(input.AsOf).Hours() / 24
		if daysToExpiration < 0 || daysToExpiration > maxOptionStressDays {
			return OptionStressInput{}, optionStressInputError("position %q expiration must be in [as_of, as_of + %g days]", position.ID, maxOptionStressDays)
		}
		if position.Quantity == 0 || position.Quantity < -maxPortfolioRiskQuantity || position.Quantity > maxPortfolioRiskQuantity {
			return OptionStressInput{}, optionStressInputError("position %q quantity must be nonzero and in [%d, %d]", position.ID, -maxPortfolioRiskQuantity, maxPortfolioRiskQuantity)
		}
		if position.Multiplier <= 0 || position.Multiplier > maxPortfolioRiskMultiplier {
			return OptionStressInput{}, optionStressInputError("position %q multiplier must be in [1, %d]", position.ID, maxPortfolioRiskMultiplier)
		}
		if !finitePortfolioRisk(position.ImpliedVolatility) || position.ImpliedVolatility < minOptionStressVolatility || position.ImpliedVolatility > maxOptionStressVolatility {
			return OptionStressInput{}, optionStressInputError("position %q implied_volatility must be finite and in [%g, %g]", position.ID, minOptionStressVolatility, maxOptionStressVolatility)
		}
		key := optionStressSurfaceKey{expiration: position.Expiration, optionType: position.OptionType, strike: position.Strike}
		if prior, exists := surfaceIVs[key]; exists && prior != position.ImpliedVolatility {
			return OptionStressInput{}, optionStressInputError("positions at one expiration, type and strike must share one IV")
		}
		surfaceIVs[key] = position.ImpliedVolatility
	}
	sort.Slice(positions, func(i, j int) bool { return positions[i].ID < positions[j].ID })
	input.Positions = positions
	var err error
	input.Grid.SpotMultipliers, err = normalizeOptionStressAxis("spot_multipliers", source.Grid.SpotMultipliers, 0.1, 10, false)
	if err != nil {
		return OptionStressInput{}, err
	}
	input.Grid.VolatilityShifts, err = normalizeOptionStressAxis("volatility_shifts", source.Grid.VolatilityShifts, -1, 1, false)
	if err != nil {
		return OptionStressInput{}, err
	}
	input.Grid.DecayDays, err = normalizeOptionStressAxis("decay_days", source.Grid.DecayDays, 0, maxOptionStressDays, false)
	if err != nil {
		return OptionStressInput{}, err
	}
	scenarioCount := len(input.Grid.SpotMultipliers) * len(input.Grid.VolatilityShifts) * len(input.Grid.DecayDays)
	if scenarioCount > maxOptionStressScenarios {
		return OptionStressInput{}, optionStressInputError("scenario count exceeds %d", maxOptionStressScenarios)
	}
	if scenarioCount > maxOptionStressPositionScenarioCells/len(input.Positions) {
		return OptionStressInput{}, optionStressInputError("position/scenario product exceeds %d", maxOptionStressPositionScenarioCells)
	}
	return input, nil
}

func normalizeOptionStressAxis(name string, values []float64, minimum, maximum float64, minimumExclusive bool) ([]float64, error) {
	if len(values) < 1 || len(values) > maxOptionStressAxisValues {
		return nil, optionStressInputError("grid.%s must contain 1 to %d values", name, maxOptionStressAxisValues)
	}
	result := append([]float64(nil), values...)
	for index, value := range result {
		if !finitePortfolioRisk(value) || (minimumExclusive && value <= minimum) || (!minimumExclusive && value < minimum) || value > maximum {
			return nil, optionStressInputError("grid.%s[%d] is outside its finite supported range", name, index)
		}
		if value == 0 {
			result[index] = 0 // canonicalize negative zero before sorting/reporting
		}
	}
	sort.Float64s(result)
	for index := 1; index < len(result); index++ {
		if result[index] == result[index-1] {
			return nil, optionStressInputError("grid.%s contains duplicate values", name)
		}
	}
	return result, nil
}

func valueOptionStressPositions(input OptionStressInput, spot, volatilityShift, decayDays float64) (OptionStressValuation, error) {
	count := len(input.Positions)
	modelSum, deltaSum, gammaSum, thetaSum, vegaSum, rhoSum := optionStressAccumulator{}, optionStressAccumulator{}, optionStressAccumulator{}, optionStressAccumulator{}, optionStressAccumulator{}, optionStressAccumulator{}
	issues := make([]OptionStressIssue, 0)
	for _, position := range input.Positions {
		model, greekValues, modelReason, greekReason := priceOptionStressPosition(input, position, spot, volatilityShift, decayDays)
		scale := float64(position.Quantity) * float64(position.Multiplier)
		if modelReason != "" {
			modelSum.missing = append(modelSum.missing, position.ID)
			issues = append(issues, OptionStressIssue{PositionID: position.ID, Metric: "model_value", Reason: modelReason})
		} else if err := modelSum.add(position.ID, model*scale); err != nil {
			return OptionStressValuation{}, err
		}
		if greekReason != "" {
			deltaSum.missing = append(deltaSum.missing, position.ID)
			gammaSum.missing = append(gammaSum.missing, position.ID)
			thetaSum.missing = append(thetaSum.missing, position.ID)
			vegaSum.missing = append(vegaSum.missing, position.ID)
			rhoSum.missing = append(rhoSum.missing, position.ID)
			issues = append(issues, OptionStressIssue{PositionID: position.ID, Metric: "greeks", Reason: greekReason})
		} else {
			for _, entry := range []struct {
				name string
				acc  *optionStressAccumulator
				v    float64
			}{{"delta", &deltaSum, greekValues.Delta}, {"gamma", &gammaSum, greekValues.Gamma}, {"theta", &thetaSum, greekValues.Theta}, {"vega", &vegaSum, greekValues.Vega}, {"rho", &rhoSum, greekValues.Rho}} {
				if err := entry.acc.add(position.ID, entry.v*scale); err != nil {
					return OptionStressValuation{}, err
				}
			}
		}
	}
	valueCoverage := optionStressCoverage(count, modelSum)
	greeksCoverage := optionStressCoverage(count, deltaSum)
	valuation := OptionStressValuation{
		ModelValueStatus: "complete", ValueCoverage: valueCoverage,
		GreeksCoverage: greeksCoverage, Issues: issues,
	}
	if valueCoverage.AvailableCount == count {
		valuation.NetModelValue = portfolioRiskFloatPointer(modelSum.total())
	} else {
		valuation.ModelValueStatus = "unavailable"
	}
	if greeksCoverage.AvailableCount == count {
		valuation.NetGreeks = &OptionStressGreeks{
			Delta: deltaSum.total(), Gamma: gammaSum.total(), Theta: thetaSum.total(),
			Vega: vegaSum.total(), Rho: rhoSum.total(),
		}
	}
	return valuation, nil
}

func priceOptionStressPosition(input OptionStressInput, position OptionStressPosition, spot, volatilityShift, decayDays float64) (float64, OptionStressGreeks, OptionStressUnavailableReason, OptionStressUnavailableReason) {
	if !finitePortfolioRisk(spot) || spot < 0.01 || spot > 1e6 {
		return 0, OptionStressGreeks{}, OptionStressSpotOutsideDomain, OptionStressSpotOutsideDomain
	}
	daysToExpiration := position.Expiration.Sub(input.AsOf).Hours() / 24
	if decayDays > daysToExpiration {
		return 0, OptionStressGreeks{}, OptionStressBeyondExpiration, OptionStressBeyondExpiration
	}
	remainingDays := daysToExpiration - decayDays
	volatility := position.ImpliedVolatility + volatilityShift
	if remainingDays == 0 {
		// Intrinsic value is independent of IV at exact expiration, so ignore the
		// IV shock and use the valid caller IV for Calculate's input contract.
		volatility = position.ImpliedVolatility
	} else if !finitePortfolioRisk(volatility) || volatility < minOptionStressVolatility || volatility > maxOptionStressVolatility {
		return 0, OptionStressGreeks{}, OptionStressVolOutsideDomain, OptionStressVolOutsideDomain
	}
	years := remainingDays / 365
	if years > 0 && (years < 1e-6 || years > 10) {
		return 0, OptionStressGreeks{}, OptionStressTimeOutsideDomain, OptionStressTimeOutsideDomain
	}
	model, err := pricing.Calculate(pricing.Inputs{
		Option: position.OptionType, Spot: spot, Strike: position.Strike,
		Years: years, Rate: input.RiskFreeRate, DividendYield: input.DividendYield,
		Volatility: volatility,
	})
	if err != nil {
		return 0, OptionStressGreeks{}, OptionStressModelUnavailable, OptionStressModelUnavailable
	}
	if !model.GreeksAvailable {
		return model.Price, OptionStressGreeks{}, "", OptionStressGreeksAtExpiration
	}
	return model.Price, OptionStressGreeks{
		Delta: model.Delta, Gamma: model.Gamma, Theta: model.Theta,
		Vega: model.Vega, Rho: model.Rho,
	}, "", ""
}

type optionStressAccumulator struct {
	sum          float64
	compensation float64
	available    int
	missing      []string
}

func (acc *optionStressAccumulator) add(id string, value float64) error {
	if !finitePortfolioRisk(value) {
		return optionStressInputError("position %q produces a nonfinite scenario result", id)
	}
	updated := acc.sum + value
	if !finitePortfolioRisk(updated) {
		return optionStressInputError("aggregate at position %q is nonfinite", id)
	}
	if math.Abs(acc.sum) >= math.Abs(value) {
		acc.compensation += (acc.sum - updated) + value
	} else {
		acc.compensation += (value - updated) + acc.sum
	}
	if !finitePortfolioRisk(acc.compensation) || !finitePortfolioRisk(updated+acc.compensation) {
		return optionStressInputError("aggregate at position %q is nonfinite", id)
	}
	acc.sum = updated
	acc.available++
	return nil
}

func (acc optionStressAccumulator) total() float64 {
	return acc.sum + acc.compensation
}

func optionStressCoverage(required int, acc optionStressAccumulator) OptionStressCoverage {
	return OptionStressCoverage{
		RequiredCount: required, AvailableCount: acc.available,
		MissingPositionIDs: append([]string{}, acc.missing...),
	}
}

func optionIVDiagnostics(input OptionStressInput) OptionIVDiagnostics {
	pointByKey := make(map[optionStressSurfaceKey]optionStressSurfacePoint, len(input.Positions))
	for _, position := range input.Positions {
		key := optionStressSurfaceKey{expiration: position.Expiration, optionType: position.OptionType, strike: position.Strike}
		pointByKey[key] = optionStressSurfacePoint{expiration: position.Expiration, optionType: position.OptionType, strike: position.Strike, iv: position.ImpliedVolatility}
	}
	points := make([]optionStressSurfacePoint, 0, len(pointByKey))
	for _, point := range pointByKey {
		points = append(points, point)
	}
	sort.Slice(points, func(i, j int) bool {
		if !points[i].expiration.Equal(points[j].expiration) {
			return points[i].expiration.Before(points[j].expiration)
		}
		if points[i].optionType != points[j].optionType {
			return points[i].optionType < points[j].optionType
		}
		return points[i].strike < points[j].strike
	})

	result := OptionIVDiagnostics{Skew: make([]OptionIVSkewDiagnostic, 0), TermStructure: OptionIVTermStructure{Points: make([]OptionIVTermPoint, 0)}}
	for index := 0; index < len(points); {
		end := index + 1
		for end < len(points) && points[end].expiration.Equal(points[index].expiration) && points[end].optionType == points[index].optionType {
			end++
		}
		group := points[index:end]
		ivs := make([]float64, 0, len(group))
		for _, point := range group {
			ivs = append(ivs, point.iv)
		}
		minimumIV, medianIV, maximumIV := optionStressIVStats(ivs)
		item := OptionIVSkewDiagnostic{
			Expiration: group[0].expiration, OptionType: group[0].optionType,
			DistinctStrikeCount: len(group), MinimumIV: minimumIV, MedianIV: medianIV,
			MaximumIV: maximumIV, Status: "available",
		}
		if len(group) >= 2 {
			linearPoints := make([]optionStressLinearPoint, 0, len(group))
			for _, point := range group {
				logMoneyness := math.Log1p((point.strike - input.Spot) / input.Spot)
				linearPoints = append(linearPoints, optionStressLinearPoint{x: logMoneyness, y: point.iv})
			}
			if slope, available := optionStressLinearSlope(linearPoints); available {
				item.SlopePerLogMoneyness = portfolioRiskFloatPointer(slope)
			} else {
				item.Status = "insufficient_moneyness_resolution"
			}
		} else {
			item.Status = "insufficient_strikes"
		}
		result.Skew = append(result.Skew, item)
		index = end
	}

	for index := 0; index < len(points); {
		end := index + 1
		for end < len(points) && points[end].expiration.Equal(points[index].expiration) {
			end++
		}
		group := points[index:end]
		ivs := make([]float64, 0, len(group))
		for _, point := range group {
			ivs = append(ivs, point.iv)
		}
		minimumIV, medianIV, maximumIV := optionStressIVStats(ivs)
		days := group[0].expiration.Sub(input.AsOf).Hours() / 24
		result.TermStructure.Points = append(result.TermStructure.Points, OptionIVTermPoint{
			Expiration: group[0].expiration, DaysToExpiration: days, ObservationCount: len(group),
			MinimumIV: minimumIV, MedianIV: medianIV, MaximumIV: maximumIV,
		})
		index = end
	}
	if len(result.TermStructure.Points) >= 2 {
		termPoints := make([]optionStressLinearPoint, 0, len(result.TermStructure.Points))
		for _, point := range result.TermStructure.Points {
			termPoints = append(termPoints, optionStressLinearPoint{
				x: point.DaysToExpiration / 365,
				y: point.MedianIV,
			})
		}
		if slope, available := optionStressLinearSlope(termPoints); available {
			result.TermStructure.SlopePerYear = portfolioRiskFloatPointer(slope)
			result.TermStructure.Status = "available"
		} else {
			result.TermStructure.Status = "insufficient_time_resolution"
		}
	} else {
		result.TermStructure.Status = "insufficient_expirations"
	}
	return result
}

func optionStressLinearSlope(points []optionStressLinearPoint) (float64, bool) {
	var meanX, meanY float64
	for _, point := range points {
		meanX += point.x
		meanY += point.y
	}
	meanX /= float64(len(points))
	meanY /= float64(len(points))
	var covariance, variance float64
	for _, point := range points {
		dx := point.x - meanX
		covariance += dx * (point.y - meanY)
		variance += dx * dx
	}
	if !finitePortfolioRisk(variance) || variance <= 0 || !finitePortfolioRisk(covariance) {
		return 0, false
	}
	slope := covariance / variance
	if !finitePortfolioRisk(slope) {
		return 0, false
	}
	return slope, true
}

func optionStressIVStats(values []float64) (minimum, median, maximum float64) {
	sort.Float64s(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		median = values[middle]
	} else {
		median = (values[middle-1] + values[middle]) / 2
	}
	return values[0], median, values[len(values)-1]
}

func optionStressInputError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidOptionStressInput, fmt.Sprintf(format, args...))
}
