package shadow

import (
	"math"
	"time"

	"gelt/pkg/risk"
)

// PaperRunnerRiskLimits are explicit, caller supplied limits for a bounded
// paper-runner evaluation. They contain no broker or credential settings.
type PaperRunnerRiskLimits struct {
	MaxOpenOrders      int
	MaxDailyLossUSD    float64
	MaxDrawdownPercent float64
	MaxPositionRiskUSD float64
	MaxQuoteAge        time.Duration
	MaxStateAge        time.Duration
}

// PaperRunnerRiskState is a timestamped account/risk snapshot. Dry-run callers
// must label supplied values as unverified; paper callers must populate it
// from validated paper-only readers and durable breaker state.
type PaperRunnerRiskState struct {
	ObservedAt              time.Time
	Healthy                 bool
	EquityUSD               float64
	DayStartEquityUSD       float64
	HighWaterEquityUSD      float64
	OpenOptionOrders        int
	ExistingPositionRiskUSD float64
	LockedOut               bool
}

// PaperRunnerCandidate contains only prevalidated structure and quote facts.
// MaximumLossUSD is a bounded payoff result, not a fill or P&L observation.
type PaperRunnerCandidate struct {
	StructureValid bool
	QuoteAt        time.Time
	QuoteCrossed   bool
	MaximumLossUSD float64
}

// PaperRunnerGate is an auditable result with stable reason codes.
type PaperRunnerGate struct {
	Allowed                  bool
	RiskStatus               string
	CircuitBreakerStatus     string
	LockoutStatus            string
	Reasons                  []string
	DailyLossUSD             float64
	DrawdownPercent          float64
	ProjectedPositionRiskUSD float64
}

// EvaluatePaperRunnerGate checks one proposed structure without performing
// I/O. Missing, stale, unhealthy, or invalid input fails closed as unavailable.
func EvaluatePaperRunnerGate(now time.Time, state PaperRunnerRiskState, limits PaperRunnerRiskLimits, candidate PaperRunnerCandidate) PaperRunnerGate {
	gate := PaperRunnerGate{
		RiskStatus: "unavailable", CircuitBreakerStatus: "unavailable",
		LockoutStatus: "unavailable", Reasons: []string{},
	}
	if now.IsZero() || !validPaperRunnerLimits(limits) || !state.Healthy || state.ObservedAt.IsZero() ||
		state.ObservedAt.After(now) || now.Sub(state.ObservedAt) > limits.MaxStateAge ||
		!finiteRunnerValue(state.EquityUSD) || state.EquityUSD <= 0 ||
		!finiteRunnerValue(state.DayStartEquityUSD) || state.DayStartEquityUSD <= 0 ||
		!finiteRunnerValue(state.HighWaterEquityUSD) || state.HighWaterEquityUSD <= 0 ||
		state.HighWaterEquityUSD < state.EquityUSD || state.HighWaterEquityUSD < state.DayStartEquityUSD ||
		state.OpenOptionOrders < 0 || state.OpenOptionOrders > 50 ||
		!finiteRunnerValue(state.ExistingPositionRiskUSD) || state.ExistingPositionRiskUSD < 0 {
		gate.Reasons = append(gate.Reasons, "risk_state_unavailable_or_stale")
		return gate
	}
	gate.LockoutStatus = "clear"
	gate.RiskStatus = "within_limits"
	gate.CircuitBreakerStatus = "clear"
	if state.LockedOut {
		gate.LockoutStatus = "halted"
		gate.CircuitBreakerStatus = "halted"
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "lockout_halted")
	}

	if !candidate.StructureValid {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "structure_invalid_or_unavailable")
	}
	if !finiteRunnerValue(candidate.MaximumLossUSD) || candidate.MaximumLossUSD <= 0 {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "candidate_risk_unavailable")
	}
	if candidate.QuoteAt.IsZero() || candidate.QuoteAt.After(now) || now.Sub(candidate.QuoteAt) > limits.MaxQuoteAge {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "quote_stale_or_unavailable")
	}
	if candidate.QuoteCrossed {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "quote_crossed")
	}
	if state.OpenOptionOrders >= limits.MaxOpenOrders {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "max_open_orders_reached")
	}
	gate.ProjectedPositionRiskUSD = state.ExistingPositionRiskUSD + math.Max(0, candidate.MaximumLossUSD)
	if !finiteRunnerValue(gate.ProjectedPositionRiskUSD) || gate.ProjectedPositionRiskUSD > limits.MaxPositionRiskUSD {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "position_risk_cap_exceeded")
	}
	gate.DailyLossUSD = math.Max(0, state.DayStartEquityUSD-state.EquityUSD)
	gate.DrawdownPercent = math.Max(0, (state.HighWaterEquityUSD-state.EquityUSD)/state.HighWaterEquityUSD*100)
	monitor := risk.NewEquityCurveMonitor(state.HighWaterEquityUSD)
	monitor.CheckDrawdown(state.EquityUSD, limits.MaxDrawdownPercent)
	if monitor.IsHalted() || gate.DailyLossUSD > limits.MaxDailyLossUSD {
		gate.CircuitBreakerStatus = "halted"
		gate.RiskStatus = "limit_exceeded"
		if gate.DailyLossUSD > limits.MaxDailyLossUSD {
			gate.Reasons = append(gate.Reasons, "daily_loss_breaker_tripped")
		}
		if monitor.IsHalted() {
			gate.Reasons = append(gate.Reasons, "drawdown_breaker_tripped")
		}
	}
	gate.Allowed = gate.RiskStatus == "within_limits" && gate.CircuitBreakerStatus == "clear" && gate.LockoutStatus == "clear"
	return gate
}

func validPaperRunnerLimits(limits PaperRunnerRiskLimits) bool {
	return limits.MaxOpenOrders > 0 && limits.MaxOpenOrders <= 50 &&
		finiteRunnerValue(limits.MaxDailyLossUSD) && limits.MaxDailyLossUSD > 0 &&
		finiteRunnerValue(limits.MaxDrawdownPercent) && limits.MaxDrawdownPercent >= 0 && limits.MaxDrawdownPercent <= 100 &&
		finiteRunnerValue(limits.MaxPositionRiskUSD) && limits.MaxPositionRiskUSD > 0 &&
		limits.MaxQuoteAge >= 0 && limits.MaxQuoteAge <= 24*time.Hour &&
		limits.MaxStateAge > 0 && limits.MaxStateAge <= 24*time.Hour
}

func finiteRunnerValue(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
