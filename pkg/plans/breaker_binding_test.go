package plans

import (
	"context"
	"testing"
	"time"

	"gelt/pkg/risk"
	"gelt/pkg/strategies"
)

type fixedSignalPlan struct {
	MockPlan
	signal strategies.SignalType
}

func (p fixedSignalPlan) Evaluate(context.Context, time.Time, string, []float64, []float64) (PlanEvaluation, error) {
	return PlanEvaluation{ConsensusSignal: p.signal}, nil
}

func TestRegistryFollowsPublicBreaker(t *testing.T) {
	old := risk.GlobalBreaker
	t.Cleanup(func() { risk.GlobalBreaker = old })
	reg := NewPlanRegistry()
	plan := &fixedSignalPlan{MockPlan: MockPlan{name: "fixed"}}
	reg.Register(plan)
	check := func(input, want strategies.SignalType) {
		t.Helper()
		plan.signal = input
		got, err := reg.EvaluateActive(t.Context(), time.Time{}, "SPY", nil, nil)
		if err != nil || got.ConsensusSignal != want {
			t.Fatalf("input %s got %s, %v, want %s", input, got.ConsensusSignal, err, want)
		}
	}
	risk.GlobalBreaker = risk.NewEquityCurveMonitor(100)
	check(strategies.SignalBuy, strategies.SignalBuy)
	risk.GlobalBreaker.CheckDrawdown(89, 10)
	check(strategies.SignalBuy, strategies.SignalHold)
	check(strategies.SignalSell, strategies.SignalSell)
	risk.GlobalBreaker.ResetHalt(100)
	check(strategies.SignalBuy, strategies.SignalBuy)
}
