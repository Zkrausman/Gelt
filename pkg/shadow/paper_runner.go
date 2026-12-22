package shadow

import (
	"encoding/json"
	"time"

	"gelt/internal/money"
)

// PaperRunnerRiskLimits are explicit, caller supplied limits for a bounded
// paper-runner evaluation. They contain no broker or credential settings.
type PaperRunnerRiskLimits struct {
	MaxOpenOrders      int
	MaxDailyLossUSD    money.Decimal
	MaxDrawdownPercent money.Decimal
	MaxPositionRiskUSD money.Decimal
	MaxQuoteAge        time.Duration
	MaxStateAge        time.Duration
}

// PaperRunnerRiskState is a timestamped account/risk snapshot. Dry-run callers
// must label supplied values as unverified; paper callers must populate it
// from validated paper-only readers and durable breaker state.
type PaperRunnerRiskState struct {
	ObservedAt              time.Time
	Healthy                 bool
	EquityUSD               money.Decimal
	DayStartEquityUSD       money.Decimal
	HighWaterEquityUSD      money.Decimal
	OpenOptionOrders        int
	ExistingPositionRiskUSD money.Decimal
	LockedOut               bool
}

// PaperRunnerCandidate contains only prevalidated structure and quote facts.
// MaximumLossUSD is a bounded payoff result, not a fill or P&L observation.
type PaperRunnerCandidate struct {
	StructureValid bool
	QuoteAt        time.Time
	QuoteCrossed   bool
	MaximumLossUSD money.Decimal
}

// PaperRunnerGate is an auditable result with stable reason codes.
type PaperRunnerGate struct {
	Allowed                  bool
	RiskStatus               string
	CircuitBreakerStatus     string
	LockoutStatus            string
	Reasons                  []string
	DailyLossUSD             money.Decimal
	DrawdownPercent          money.Decimal
	ProjectedPositionRiskUSD money.Decimal
}

func (g PaperRunnerGate) MarshalJSON() ([]byte, error) {
	type gateFields PaperRunnerGate
	return json.Marshal(struct {
		*gateFields
		DrawdownPercent numericRatio
	}{(*gateFields)(&g), numericRatio(g.DrawdownPercent)})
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
		!state.EquityUSD.Valid() || state.EquityUSD.Sign() <= 0 ||
		!state.DayStartEquityUSD.Valid() || state.DayStartEquityUSD.Sign() <= 0 ||
		!state.HighWaterEquityUSD.Valid() || state.HighWaterEquityUSD.Sign() <= 0 ||
		state.HighWaterEquityUSD.Cmp(state.EquityUSD) < 0 || state.HighWaterEquityUSD.Cmp(state.DayStartEquityUSD) < 0 ||
		state.OpenOptionOrders < 0 || state.OpenOptionOrders > 50 ||
		!state.ExistingPositionRiskUSD.Valid() || state.ExistingPositionRiskUSD.Sign() < 0 {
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
	if !candidate.MaximumLossUSD.Valid() || candidate.MaximumLossUSD.Sign() <= 0 {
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
	gate.ProjectedPositionRiskUSD = state.ExistingPositionRiskUSD
	if candidate.MaximumLossUSD.Valid() && candidate.MaximumLossUSD.Sign() > 0 {
		gate.ProjectedPositionRiskUSD = gate.ProjectedPositionRiskUSD.Add(candidate.MaximumLossUSD)
	}
	if !gate.ProjectedPositionRiskUSD.Valid() || gate.ProjectedPositionRiskUSD.Cmp(limits.MaxPositionRiskUSD) > 0 {
		gate.RiskStatus = "limit_exceeded"
		gate.Reasons = append(gate.Reasons, "position_risk_cap_exceeded")
	}
	if state.DayStartEquityUSD.Cmp(state.EquityUSD) > 0 {
		gate.DailyLossUSD = state.DayStartEquityUSD.Sub(state.EquityUSD)
	}
	drawdown := state.HighWaterEquityUSD.Sub(state.EquityUSD).Mul(money.Int(100)).Quo(state.HighWaterEquityUSD)
	gate.DrawdownPercent = drawdown
	halted := drawdown.Cmp(limits.MaxDrawdownPercent) > 0
	if halted || gate.DailyLossUSD.Cmp(limits.MaxDailyLossUSD) > 0 {
		gate.CircuitBreakerStatus = "halted"
		gate.RiskStatus = "limit_exceeded"
		if gate.DailyLossUSD.Cmp(limits.MaxDailyLossUSD) > 0 {
			gate.Reasons = append(gate.Reasons, "daily_loss_breaker_tripped")
		}
		if halted {
			gate.Reasons = append(gate.Reasons, "drawdown_breaker_tripped")
		}
	}
	gate.Allowed = gate.RiskStatus == "within_limits" && gate.CircuitBreakerStatus == "clear" && gate.LockoutStatus == "clear"
	return gate
}

func validPaperRunnerLimits(limits PaperRunnerRiskLimits) bool {
	return limits.MaxOpenOrders > 0 && limits.MaxOpenOrders <= 50 &&
		limits.MaxDailyLossUSD.Valid() && limits.MaxDailyLossUSD.Sign() > 0 &&
		limits.MaxDrawdownPercent.Valid() && limits.MaxDrawdownPercent.Sign() >= 0 && limits.MaxDrawdownPercent.Cmp(money.Int(100)) <= 0 &&
		limits.MaxPositionRiskUSD.Valid() && limits.MaxPositionRiskUSD.Sign() > 0 &&
		limits.MaxQuoteAge >= 0 && limits.MaxQuoteAge <= 24*time.Hour &&
		limits.MaxStateAge > 0 && limits.MaxStateAge <= 24*time.Hour
}
