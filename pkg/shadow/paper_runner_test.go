package shadow

import (
	"sync"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestEvaluatePaperRunnerGate(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	state := PaperRunnerRiskState{
		ObservedAt: now.Add(-time.Minute), Healthy: true,
		EquityUSD: money.Int(1000), DayStartEquityUSD: money.Int(1000), HighWaterEquityUSD: money.Int(1000),
		OpenOptionOrders: 1, ExistingPositionRiskUSD: money.Int(100),
	}
	limits := PaperRunnerRiskLimits{
		MaxOpenOrders: 5, MaxDailyLossUSD: money.Int(50), MaxDrawdownPercent: money.Int(10),
		MaxPositionRiskUSD: money.Int(1000), MaxQuoteAge: 15 * time.Minute, MaxStateAge: 5 * time.Minute,
	}
	candidate := PaperRunnerCandidate{StructureValid: true, QuoteAt: now.Add(-time.Minute), MaximumLossUSD: money.Int(200)}

	if got := EvaluatePaperRunnerGate(now, state, limits, candidate); !got.Allowed || got.RiskStatus != "within_limits" || got.CircuitBreakerStatus != "clear" || got.LockoutStatus != "clear" {
		t.Fatalf("valid candidate blocked: %+v", got)
	}

	tests := []struct {
		name       string
		mutate     func(*PaperRunnerRiskState, *PaperRunnerRiskLimits, *PaperRunnerCandidate)
		wantRisk   string
		wantBreak  string
		wantLock   string
		wantReason string
	}{
		{"unhealthy", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) { s.Healthy = false }, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"stale state", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.ObservedAt = now.Add(-6 * time.Minute)
		}, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"future state", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.ObservedAt = now.Add(time.Second)
		}, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"high water below current equity", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.HighWaterEquityUSD = s.EquityUSD.Sub(money.Int(1))
		}, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"high water below day start", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.HighWaterEquityUSD = s.DayStartEquityUSD.Sub(money.Int(1))
		}, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"lockout", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) { s.LockedOut = true }, "limit_exceeded", "halted", "halted", "lockout_halted"},
		{"stale quote", func(_ *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, c *PaperRunnerCandidate) {
			c.QuoteAt = now.Add(-16 * time.Minute)
		}, "limit_exceeded", "clear", "clear", "quote_stale_or_unavailable"},
		{"crossed quote", func(_ *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, c *PaperRunnerCandidate) {
			c.QuoteCrossed = true
		}, "limit_exceeded", "clear", "clear", "quote_crossed"},
		{"invalid structure", func(_ *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, c *PaperRunnerCandidate) {
			c.StructureValid = false
		}, "limit_exceeded", "clear", "clear", "structure_invalid_or_unavailable"},
		{"open order cap", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.OpenOptionOrders = 5
		}, "limit_exceeded", "clear", "clear", "max_open_orders_reached"},
		{"position cap", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.ExistingPositionRiskUSD = money.Int(900)
		}, "limit_exceeded", "clear", "clear", "position_risk_cap_exceeded"},
		{"daily loss", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.EquityUSD = money.Int(900)
		}, "limit_exceeded", "halted", "clear", "daily_loss_breaker_tripped"},
		{"drawdown", func(s *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) {
			s.EquityUSD = money.Int(890)
			s.DayStartEquityUSD = money.Int(1000)
		}, "limit_exceeded", "halted", "clear", "drawdown_breaker_tripped"},
		{"invalid limit", func(_ *PaperRunnerRiskState, l *PaperRunnerRiskLimits, _ *PaperRunnerCandidate) { l.MaxOpenOrders = 0 }, "unavailable", "unavailable", "unavailable", "risk_state_unavailable_or_stale"},
		{"invalid candidate loss", func(_ *PaperRunnerRiskState, _ *PaperRunnerRiskLimits, c *PaperRunnerCandidate) {
			c.MaximumLossUSD = money.Int(0)
		}, "limit_exceeded", "clear", "clear", "candidate_risk_unavailable"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stateCopy, limitsCopy, candidateCopy := state, limits, candidate
			test.mutate(&stateCopy, &limitsCopy, &candidateCopy)
			got := EvaluatePaperRunnerGate(now, stateCopy, limitsCopy, candidateCopy)
			if got.Allowed || got.RiskStatus != test.wantRisk || got.CircuitBreakerStatus != test.wantBreak || got.LockoutStatus != test.wantLock {
				t.Fatalf("unexpected gate: %+v", got)
			}
			for _, reason := range got.Reasons {
				if reason == test.wantReason {
					return
				}
			}
			t.Fatalf("reason %q missing: %+v", test.wantReason, got.Reasons)
		})
	}
}

func TestEvaluatePaperRunnerGateAllowsExactRiskLimitBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	baseState := PaperRunnerRiskState{
		ObservedAt: now, Healthy: true, EquityUSD: money.Int(1000),
		DayStartEquityUSD: money.Int(1000), HighWaterEquityUSD: money.Int(1000),
	}
	baseLimits := PaperRunnerRiskLimits{
		MaxOpenOrders: 5, MaxDailyLossUSD: money.Int(1000), MaxDrawdownPercent: money.Int(50),
		MaxPositionRiskUSD: money.Int(1000), MaxQuoteAge: time.Minute, MaxStateAge: time.Minute,
	}
	baseCandidate := PaperRunnerCandidate{StructureValid: true, QuoteAt: now, MaximumLossUSD: money.Int(200)}
	tests := []struct {
		name             string
		mutate           func(*PaperRunnerRiskState, *PaperRunnerRiskLimits)
		wantDailyLoss    float64
		wantDrawdown     float64
		wantPositionRisk float64
	}{
		{
			name: "daily loss equals its cap",
			mutate: func(state *PaperRunnerRiskState, limits *PaperRunnerRiskLimits) {
				state.EquityUSD = money.Int(900)
				limits.MaxDailyLossUSD = money.Int(100)
			},
			wantDailyLoss: 100, wantDrawdown: 10, wantPositionRisk: 200,
		},
		{
			name: "drawdown equals its cap",
			mutate: func(state *PaperRunnerRiskState, limits *PaperRunnerRiskLimits) {
				state.EquityUSD = money.Int(900)
				limits.MaxDailyLossUSD = money.Int(200)
				limits.MaxDrawdownPercent = money.Int(10)
			},
			wantDailyLoss: 100, wantDrawdown: 10, wantPositionRisk: 200,
		},
		{
			name: "projected position risk equals its cap",
			mutate: func(state *PaperRunnerRiskState, limits *PaperRunnerRiskLimits) {
				state.ExistingPositionRiskUSD = money.Int(300)
				limits.MaxPositionRiskUSD = money.Int(500)
			},
			wantDailyLoss: 0, wantDrawdown: 0, wantPositionRisk: 500,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, limits := baseState, baseLimits
			test.mutate(&state, &limits)
			got := EvaluatePaperRunnerGate(now, state, limits, baseCandidate)
			if !got.Allowed || got.RiskStatus != "within_limits" || got.CircuitBreakerStatus != "clear" || got.LockoutStatus != "clear" {
				t.Fatalf("exact inclusive risk boundary was blocked: %+v", got)
			}
			if got.DailyLossUSD != money.Ratio(test.wantDailyLoss) || got.DrawdownPercent != money.Ratio(test.wantDrawdown) || got.ProjectedPositionRiskUSD != money.Ratio(test.wantPositionRisk) {
				t.Fatalf("reported boundary metrics = daily loss %g, drawdown %g, position risk %g; want %g, %g, %g",
					got.DailyLossUSD, got.DrawdownPercent, got.ProjectedPositionRiskUSD,
					test.wantDailyLoss, test.wantDrawdown, test.wantPositionRisk)
			}
			if len(got.Reasons) != 0 {
				t.Fatalf("valid exact-boundary state has rejection reasons: %v", got.Reasons)
			}
		})
	}
}

func TestEvaluatePaperRunnerGateAgeBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	limits := PaperRunnerRiskLimits{
		MaxOpenOrders: 5, MaxDailyLossUSD: money.Int(100), MaxDrawdownPercent: money.Int(10),
		MaxPositionRiskUSD: money.Int(1000), MaxQuoteAge: 15 * time.Minute, MaxStateAge: 5 * time.Minute,
	}
	baseState := PaperRunnerRiskState{
		ObservedAt: now, Healthy: true, EquityUSD: money.Int(1000),
		DayStartEquityUSD: money.Int(1000), HighWaterEquityUSD: money.Int(1000),
	}
	baseCandidate := PaperRunnerCandidate{StructureValid: true, QuoteAt: now, MaximumLossUSD: money.Int(200)}
	tests := []struct {
		name     string
		stateAge time.Duration
		quoteAge time.Duration
		allowed  bool
		risk     string
		breaker  string
		lockout  string
		reason   string
	}{
		{
			name: "quote age equals its limit", stateAge: time.Minute, quoteAge: limits.MaxQuoteAge,
			allowed: true, risk: "within_limits", breaker: "clear", lockout: "clear",
		},
		{
			name: "quote age exceeds its limit by one nanosecond", stateAge: time.Minute, quoteAge: limits.MaxQuoteAge + time.Nanosecond,
			risk: "limit_exceeded", breaker: "clear", lockout: "clear", reason: "quote_stale_or_unavailable",
		},
		{
			name: "state age equals its limit", stateAge: limits.MaxStateAge, quoteAge: time.Minute,
			allowed: true, risk: "within_limits", breaker: "clear", lockout: "clear",
		},
		{
			name: "state age exceeds its limit by one nanosecond", stateAge: limits.MaxStateAge + time.Nanosecond, quoteAge: time.Minute,
			risk: "unavailable", breaker: "unavailable", lockout: "unavailable", reason: "risk_state_unavailable_or_stale",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, candidate := baseState, baseCandidate
			state.ObservedAt = now.Add(-test.stateAge)
			candidate.QuoteAt = now.Add(-test.quoteAge)
			got := EvaluatePaperRunnerGate(now, state, limits, candidate)
			if got.Allowed != test.allowed || got.RiskStatus != test.risk || got.CircuitBreakerStatus != test.breaker || got.LockoutStatus != test.lockout {
				t.Fatalf("unexpected freshness boundary result: %+v", got)
			}
			if test.reason == "" {
				if len(got.Reasons) != 0 {
					t.Fatalf("fresh inclusive boundary has rejection reasons: %v", got.Reasons)
				}
				return
			}
			if len(got.Reasons) != 1 || got.Reasons[0] != test.reason {
				t.Fatalf("rejection reasons = %v; want [%s]", got.Reasons, test.reason)
			}
		})
	}
}

func TestEvaluatePaperRunnerGateConcurrent(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	state := PaperRunnerRiskState{ObservedAt: now, Healthy: true, EquityUSD: money.Int(1000), DayStartEquityUSD: money.Int(1000), HighWaterEquityUSD: money.Int(1000)}
	limits := PaperRunnerRiskLimits{MaxOpenOrders: 5, MaxDailyLossUSD: money.Int(50), MaxDrawdownPercent: money.Int(10), MaxPositionRiskUSD: money.Int(1000), MaxQuoteAge: time.Minute, MaxStateAge: time.Minute}
	candidate := PaperRunnerCandidate{StructureValid: true, QuoteAt: now, MaximumLossUSD: money.Int(100)}
	const workers = 32
	var wait sync.WaitGroup
	wait.Add(workers)
	for range workers {
		go func() {
			defer wait.Done()
			if got := EvaluatePaperRunnerGate(now, state, limits, candidate); !got.Allowed {
				t.Errorf("concurrent valid candidate blocked: %+v", got)
			}
		}()
	}
	wait.Wait()
}
