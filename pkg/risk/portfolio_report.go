package risk

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"gelt/pkg/pricing"
)

const (
	maxPortfolioRiskPositions   = 1_000
	maxPortfolioRiskIDLength    = 128
	maxPortfolioRiskNameLength  = 64
	maxPortfolioRiskQuantity    = 10_000
	maxPortfolioRiskMultiplier  = 10_000
	maxPortfolioRiskInputValue  = 1_000_000.0
	maxPortfolioRiskEquity      = 1_000_000_000_000_000.0
	maxPortfolioRiskLimitUSD    = 1e24
	maxPortfolioRiskDrawdownPct = 10_000.0
)

// ErrInvalidPortfolioRiskInput reports malformed or out-of-domain caller data.
var ErrInvalidPortfolioRiskInput = errors.New("invalid portfolio risk input")

// PortfolioRiskPosition is one explicitly supplied option position. Quantity
// is signed (positive long, negative short). Greek inputs are per option share;
// OptionMarkUSD is the option premium per share and UnderlyingSpotUSD is the
// underlying price. Nil mark, spot, or Greek values mean unavailable, not zero.
type PortfolioRiskPosition struct {
	ID                string             `json:"id"`
	Underlying        string             `json:"underlying"`
	OptionType        pricing.OptionType `json:"option_type"`
	Quantity          int64              `json:"quantity"`
	Multiplier        int64              `json:"multiplier"`
	OptionMarkUSD     *float64           `json:"option_mark_usd"`
	UnderlyingSpotUSD *float64           `json:"underlying_spot_usd"`
	Delta             *float64           `json:"delta"`
	Gamma             *float64           `json:"gamma"`
	Theta             *float64           `json:"theta"`
	Vega              *float64           `json:"vega"`
}

// PortfolioRiskLimits contains optional reporting thresholds. Nil disables a
// comparison; zero is a configured zero limit. These thresholds only label the
// returned report and never trigger or alter a risk guard, strategy, or order.
type PortfolioRiskLimits struct {
	MaxGrossOptionMarketValueUSD           *float64 `json:"max_gross_option_market_value_usd"`
	MaxGrossDeltaAdjustedExposureUSD       *float64 `json:"max_gross_delta_adjusted_exposure_usd"`
	MaxAbsoluteNetDeltaAdjustedExposureUSD *float64 `json:"max_absolute_net_delta_adjusted_exposure_usd"`
	MaxDrawdownPct                         *float64 `json:"max_drawdown_pct"`
}

// PortfolioRiskInput is a read-only report request. Equity values are supplied
// by the caller; nil means unavailable. No account or market state is loaded.
type PortfolioRiskInput struct {
	Positions        []PortfolioRiskPosition `json:"positions"`
	CurrentEquityUSD *float64                `json:"current_equity_usd"`
	PeakEquityUSD    *float64                `json:"peak_equity_usd"`
	Limits           PortfolioRiskLimits     `json:"limits"`
}

// PortfolioMetricCoverage describes whether a metric includes every required
// input. MissingItems contains position IDs or named inputs, sorted by ID/name.
type PortfolioMetricCoverage struct {
	RequiredCount  int      `json:"required_count"`
	AvailableCount int      `json:"available_count"`
	MissingItems   []string `json:"missing_items"`
}

// PortfolioRiskMetric is nil when one or more required values are missing.
// A nil Value is unavailable, never an assumed zero. Complete empty portfolios
// return a non-nil zero Value with zero required positions.
type PortfolioRiskMetric struct {
	Value    *float64                `json:"value"`
	Coverage PortfolioMetricCoverage `json:"coverage"`
}

// PortfolioNetGreeks reports complete net position-scaled Greeks when all
// positions provide the corresponding per-share input.
type PortfolioNetGreeks struct {
	Delta PortfolioRiskMetric `json:"delta"`
	Gamma PortfolioRiskMetric `json:"gamma"`
	Theta PortfolioRiskMetric `json:"theta"`
	Vega  PortfolioRiskMetric `json:"vega"`
}

// PortfolioExposureReport contains mark-based option value and delta-adjusted
// exposure. Delta-adjusted exposure is signed delta * quantity * multiplier *
// underlying spot; gross is the sum of per-position absolute exposure.
type PortfolioExposureReport struct {
	GrossOptionMarketValueUSD           PortfolioRiskMetric `json:"gross_option_market_value_usd"`
	NetOptionMarketValueUSD             PortfolioRiskMetric `json:"net_option_market_value_usd"`
	GrossDeltaAdjustedExposureUSD       PortfolioRiskMetric `json:"gross_delta_adjusted_exposure_usd"`
	NetDeltaAdjustedExposureUSD         PortfolioRiskMetric `json:"net_delta_adjusted_exposure_usd"`
	AbsoluteNetDeltaAdjustedExposureUSD PortfolioRiskMetric `json:"absolute_net_delta_adjusted_exposure_usd"`
}

// PortfolioRiskLimitStatus describes a reporting comparison only; it does not
// grant, deny, or initiate any action.
type PortfolioRiskLimitStatus string

const (
	PortfolioRiskLimitNotConfigured PortfolioRiskLimitStatus = "not_configured"
	PortfolioRiskLimitWithin        PortfolioRiskLimitStatus = "within_limit"
	PortfolioRiskLimitExceeded      PortfolioRiskLimitStatus = "exceeded"
	PortfolioRiskLimitUnavailable   PortfolioRiskLimitStatus = "unavailable"
)

// PortfolioRiskLimitEvaluation compares one available metric with an optional
// configured threshold. Coverage is included even when the value is unavailable.
type PortfolioRiskLimitEvaluation struct {
	Metric   string                   `json:"metric"`
	Value    *float64                 `json:"value"`
	Limit    *float64                 `json:"limit"`
	Status   PortfolioRiskLimitStatus `json:"status"`
	Coverage PortfolioMetricCoverage  `json:"coverage"`
}

// PortfolioRiskReport is a deterministic read-only aggregation of caller-
// supplied values. DataBasis intentionally states that their source and
// completeness have not been independently verified.
type PortfolioRiskReport struct {
	DataBasis        string                         `json:"data_basis"`
	PositionCount    int                            `json:"position_count"`
	NetGreeks        PortfolioNetGreeks             `json:"net_greeks"`
	Exposure         PortfolioExposureReport        `json:"exposure"`
	DrawdownPct      PortfolioRiskMetric            `json:"drawdown_pct"`
	LimitEvaluations []PortfolioRiskLimitEvaluation `json:"limit_evaluations"`
}

// AnalyzePortfolioRisk aggregates supplied option Greeks and exposures and
// reports configurable exposure/drawdown limit states. It performs no network,
// account, strategy, recommendation, circuit-breaker, or execution operation.
// Greeks are per-share inputs scaled by signed quantity and explicit multiplier.
// Missing values make only the affected aggregate unavailable; they are never
// replaced with zero, and coverage names the affected positions.
func AnalyzePortfolioRisk(input PortfolioRiskInput) (PortfolioRiskReport, error) {
	if input.Positions == nil || len(input.Positions) > maxPortfolioRiskPositions {
		return PortfolioRiskReport{}, portfolioRiskInputError("positions must be explicitly supplied with at most %d entries", maxPortfolioRiskPositions)
	}
	if err := validatePortfolioRiskEquity("current_equity_usd", input.CurrentEquityUSD, false); err != nil {
		return PortfolioRiskReport{}, err
	}
	if err := validatePortfolioRiskEquity("peak_equity_usd", input.PeakEquityUSD, true); err != nil {
		return PortfolioRiskReport{}, err
	}
	if input.CurrentEquityUSD != nil && input.PeakEquityUSD != nil && *input.CurrentEquityUSD > *input.PeakEquityUSD {
		return PortfolioRiskReport{}, portfolioRiskInputError("current equity exceeds supplied peak equity")
	}
	if err := validatePortfolioRiskLimits(input.Limits); err != nil {
		return PortfolioRiskReport{}, err
	}

	positions := append([]PortfolioRiskPosition(nil), input.Positions...)
	seen := make(map[string]struct{}, len(positions))
	for i := range positions {
		position := &positions[i]
		if !validPortfolioRiskText(position.ID, maxPortfolioRiskIDLength) || !validPortfolioRiskText(position.Underlying, maxPortfolioRiskNameLength) {
			return PortfolioRiskReport{}, portfolioRiskInputError("position %d has invalid ID or underlying", i)
		}
		if _, exists := seen[position.ID]; exists {
			return PortfolioRiskReport{}, portfolioRiskInputError("duplicate position ID %q", position.ID)
		}
		seen[position.ID] = struct{}{}
		if position.OptionType != pricing.Call && position.OptionType != pricing.Put {
			return PortfolioRiskReport{}, portfolioRiskInputError("position %q option_type must be call or put", position.ID)
		}
		if position.Quantity == 0 || position.Quantity < -maxPortfolioRiskQuantity || position.Quantity > maxPortfolioRiskQuantity {
			return PortfolioRiskReport{}, portfolioRiskInputError("position %q quantity must be nonzero and in [%d, %d]", position.ID, -maxPortfolioRiskQuantity, maxPortfolioRiskQuantity)
		}
		if position.Multiplier <= 0 || position.Multiplier > maxPortfolioRiskMultiplier {
			return PortfolioRiskReport{}, portfolioRiskInputError("position %q multiplier must be in [1, %d]", position.ID, maxPortfolioRiskMultiplier)
		}
		if err := validatePortfolioRiskValue(position.ID, "option_mark_usd", position.OptionMarkUSD, 0, maxPortfolioRiskInputValue); err != nil {
			return PortfolioRiskReport{}, err
		}
		if err := validatePortfolioRiskValue(position.ID, "underlying_spot_usd", position.UnderlyingSpotUSD, 0.01, maxPortfolioRiskInputValue); err != nil {
			return PortfolioRiskReport{}, err
		}
		for _, field := range []struct {
			name  string
			value *float64
		}{{"delta", position.Delta}, {"gamma", position.Gamma}, {"theta", position.Theta}, {"vega", position.Vega}} {
			if err := validatePortfolioRiskValue(position.ID, field.name, field.value, -maxPortfolioRiskInputValue, maxPortfolioRiskInputValue); err != nil {
				return PortfolioRiskReport{}, err
			}
		}
	}
	sort.Slice(positions, func(i, j int) bool { return positions[i].ID < positions[j].ID })

	var delta, gamma, theta, vega portfolioRiskAccumulator
	var grossOptionValue, netOptionValue portfolioRiskAccumulator
	var grossDeltaExposure, netDeltaExposure portfolioRiskAccumulator
	for _, position := range positions {
		scale := float64(position.Quantity) * float64(position.Multiplier)
		if err := delta.add(position.ID, position.Delta, scale); err != nil {
			return PortfolioRiskReport{}, err
		}
		if err := gamma.add(position.ID, position.Gamma, scale); err != nil {
			return PortfolioRiskReport{}, err
		}
		if err := theta.add(position.ID, position.Theta, scale); err != nil {
			return PortfolioRiskReport{}, err
		}
		if err := vega.add(position.ID, position.Vega, scale); err != nil {
			return PortfolioRiskReport{}, err
		}
		if position.OptionMarkUSD == nil {
			grossOptionValue.missing = append(grossOptionValue.missing, position.ID)
			netOptionValue.missing = append(netOptionValue.missing, position.ID)
		} else {
			signedValue := scale * *position.OptionMarkUSD
			if err := grossOptionValue.addContribution(position.ID, math.Abs(signedValue)); err != nil {
				return PortfolioRiskReport{}, err
			}
			if err := netOptionValue.addContribution(position.ID, signedValue); err != nil {
				return PortfolioRiskReport{}, err
			}
		}
		if position.Delta == nil || position.UnderlyingSpotUSD == nil {
			netDeltaExposure.missing = append(netDeltaExposure.missing, position.ID)
			grossDeltaExposure.missing = append(grossDeltaExposure.missing, position.ID)
		} else {
			signedExposure := scale * *position.Delta * *position.UnderlyingSpotUSD
			if err := grossDeltaExposure.addContribution(position.ID, math.Abs(signedExposure)); err != nil {
				return PortfolioRiskReport{}, err
			}
			if err := netDeltaExposure.addContribution(position.ID, signedExposure); err != nil {
				return PortfolioRiskReport{}, err
			}
		}
	}

	greeks := PortfolioNetGreeks{
		Delta: delta.metric(len(positions)), Gamma: gamma.metric(len(positions)),
		Theta: theta.metric(len(positions)), Vega: vega.metric(len(positions)),
	}
	grossValueMetric := grossOptionValue.metric(len(positions))
	netValueMetric := netOptionValue.metric(len(positions))
	grossDeltaMetric := grossDeltaExposure.metric(len(positions))
	netDeltaMetric := netDeltaExposure.metric(len(positions))
	absoluteNetDeltaMetric := absolutePortfolioMetric(netDeltaMetric)
	exposure := PortfolioExposureReport{
		GrossOptionMarketValueUSD:           grossValueMetric,
		NetOptionMarketValueUSD:             netValueMetric,
		GrossDeltaAdjustedExposureUSD:       grossDeltaMetric,
		NetDeltaAdjustedExposureUSD:         netDeltaMetric,
		AbsoluteNetDeltaAdjustedExposureUSD: absoluteNetDeltaMetric,
	}
	drawdown := portfolioDrawdownMetric(input.CurrentEquityUSD, input.PeakEquityUSD)
	if drawdown.Value != nil && !finitePortfolioRisk(*drawdown.Value) {
		return PortfolioRiskReport{}, portfolioRiskInputError("drawdown is nonfinite")
	}
	report := PortfolioRiskReport{
		DataBasis:     "caller_supplied_unverified",
		PositionCount: len(positions),
		NetGreeks:     greeks,
		Exposure:      exposure,
		DrawdownPct:   drawdown,
		LimitEvaluations: []PortfolioRiskLimitEvaluation{
			evaluatePortfolioRiskLimit("gross_option_market_value_usd", input.Limits.MaxGrossOptionMarketValueUSD, grossValueMetric),
			evaluatePortfolioRiskLimit("gross_delta_adjusted_exposure_usd", input.Limits.MaxGrossDeltaAdjustedExposureUSD, grossDeltaMetric),
			evaluatePortfolioRiskLimit("absolute_net_delta_adjusted_exposure_usd", input.Limits.MaxAbsoluteNetDeltaAdjustedExposureUSD, absoluteNetDeltaMetric),
			evaluatePortfolioRiskLimit("drawdown_pct", input.Limits.MaxDrawdownPct, drawdown),
		},
	}
	return report, nil
}

type portfolioRiskAccumulator struct {
	sum          float64
	compensation float64
	available    int
	missing      []string
}

func (a *portfolioRiskAccumulator) add(id string, value *float64, scale float64) error {
	if value == nil {
		a.missing = append(a.missing, id)
		return nil
	}
	return a.addContribution(id, *value*scale)
}

func (a *portfolioRiskAccumulator) addContribution(id string, contribution float64) error {
	if !finitePortfolioRisk(contribution) {
		return portfolioRiskInputError("position %q produces a nonfinite aggregate contribution", id)
	}
	updated := a.sum + contribution
	if !finitePortfolioRisk(updated) {
		return portfolioRiskInputError("aggregate for position %q is nonfinite", id)
	}
	if math.Abs(a.sum) >= math.Abs(contribution) {
		a.compensation += (a.sum - updated) + contribution
	} else {
		a.compensation += (contribution - updated) + a.sum
	}
	if !finitePortfolioRisk(a.compensation) || !finitePortfolioRisk(updated+a.compensation) {
		return portfolioRiskInputError("aggregate for position %q is nonfinite", id)
	}
	a.sum = updated
	a.available++
	return nil
}

func (a portfolioRiskAccumulator) metric(required int) PortfolioRiskMetric {
	coverage := PortfolioMetricCoverage{
		RequiredCount: required, AvailableCount: a.available,
		MissingItems: append([]string{}, a.missing...),
	}
	metric := PortfolioRiskMetric{Coverage: coverage}
	if len(a.missing) == 0 {
		metric.Value = portfolioRiskFloatPointer(a.sum + a.compensation)
	}
	return metric
}

func absolutePortfolioMetric(metric PortfolioRiskMetric) PortfolioRiskMetric {
	metric.Coverage = clonePortfolioRiskCoverage(metric.Coverage)
	if metric.Value != nil {
		metric.Value = portfolioRiskFloatPointer(math.Abs(*metric.Value))
	}
	return metric
}

func portfolioDrawdownMetric(current, peak *float64) PortfolioRiskMetric {
	coverage := PortfolioMetricCoverage{RequiredCount: 2, MissingItems: []string{}}
	if current == nil {
		coverage.MissingItems = append(coverage.MissingItems, "current_equity_usd")
	} else {
		coverage.AvailableCount++
	}
	if peak == nil {
		coverage.MissingItems = append(coverage.MissingItems, "peak_equity_usd")
	} else {
		coverage.AvailableCount++
	}
	metric := PortfolioRiskMetric{Coverage: coverage}
	if current != nil && peak != nil {
		value := (*peak - *current) / *peak * 100
		metric.Value = portfolioRiskFloatPointer(value)
	}
	return metric
}

func evaluatePortfolioRiskLimit(name string, limit *float64, metric PortfolioRiskMetric) PortfolioRiskLimitEvaluation {
	result := PortfolioRiskLimitEvaluation{
		Metric: name, Limit: clonePortfolioRiskFloat(limit),
		Value: clonePortfolioRiskFloat(metric.Value), Coverage: clonePortfolioRiskCoverage(metric.Coverage),
	}
	if limit == nil {
		result.Status = PortfolioRiskLimitNotConfigured
		return result
	}
	if result.Value == nil {
		result.Status = PortfolioRiskLimitUnavailable
		return result
	}
	value := *result.Value
	if value > *limit {
		result.Status = PortfolioRiskLimitExceeded
	} else {
		result.Status = PortfolioRiskLimitWithin
	}
	return result
}

func validatePortfolioRiskLimits(limits PortfolioRiskLimits) error {
	for _, field := range []struct {
		name  string
		value *float64
	}{
		{"max_gross_option_market_value_usd", limits.MaxGrossOptionMarketValueUSD},
		{"max_gross_delta_adjusted_exposure_usd", limits.MaxGrossDeltaAdjustedExposureUSD},
		{"max_absolute_net_delta_adjusted_exposure_usd", limits.MaxAbsoluteNetDeltaAdjustedExposureUSD},
	} {
		if err := validatePortfolioRiskValue("", field.name, field.value, 0, maxPortfolioRiskLimitUSD); err != nil {
			return err
		}
	}
	return validatePortfolioRiskValue("", "max_drawdown_pct", limits.MaxDrawdownPct, 0, maxPortfolioRiskDrawdownPct)
}

func validatePortfolioRiskEquity(name string, value *float64, peak bool) error {
	if value == nil {
		return nil
	}
	if !finitePortfolioRisk(*value) || math.Abs(*value) > maxPortfolioRiskEquity {
		return portfolioRiskInputError("%s must be finite with absolute value at most %g", name, maxPortfolioRiskEquity)
	}
	if peak && *value <= 0 {
		return portfolioRiskInputError("peak_equity_usd must be positive when supplied")
	}
	return nil
}

func validatePortfolioRiskValue(id, name string, value *float64, minimum, maximum float64) error {
	if value == nil {
		return nil
	}
	if !finitePortfolioRisk(*value) || *value < minimum || *value > maximum {
		if id == "" {
			return portfolioRiskInputError("%s must be finite and in [%g, %g]", name, minimum, maximum)
		}
		return portfolioRiskInputError("position %q %s must be finite and in [%g, %g]", id, name, minimum, maximum)
	}
	return nil
}

func validPortfolioRiskText(value string, maximum int) bool {
	if value == "" || len(value) > maximum || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func finitePortfolioRisk(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func portfolioRiskInputError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidPortfolioRiskInput, fmt.Sprintf(format, args...))
}

func portfolioRiskFloatPointer(value float64) *float64 { return &value }

func clonePortfolioRiskFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func clonePortfolioRiskCoverage(coverage PortfolioMetricCoverage) PortfolioMetricCoverage {
	coverage.MissingItems = append([]string{}, coverage.MissingItems...)
	return coverage
}
