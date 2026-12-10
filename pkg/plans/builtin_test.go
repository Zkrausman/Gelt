package plans

import (
	"context"
	"errors"
	"testing"
	"time"

	"gelt/pkg/data"
)

type builtInInitTestPlan struct {
	name        string
	initErr     error
	initialized bool
}

func (p *builtInInitTestPlan) Name() string        { return p.name }
func (p *builtInInitTestPlan) Description() string { return "test plan" }
func (p *builtInInitTestPlan) Strategies() []WeightedStrategy {
	return nil
}
func (p *builtInInitTestPlan) Init(*data.FeatureRegistry) error {
	p.initialized = true
	return p.initErr
}
func (p *builtInInitTestPlan) Evaluate(context.Context, time.Time, string, []float64, []float64) (PlanEvaluation, error) {
	return PlanEvaluation{}, nil
}

func TestInitAndRegisterBuiltInPlansInitErrorLeavesRegistryEmpty(t *testing.T) {
	wantErr := errors.New("invalid test configuration")
	first := &builtInInitTestPlan{name: "first"}
	failing := &builtInInitTestPlan{name: "failing", initErr: wantErr}
	unreached := &builtInInitTestPlan{name: "unreached"}
	reg := NewPlanRegistry()

	err := initAndRegisterBuiltInPlans(reg, data.NewFeatureRegistry(), first, failing, unreached)
	if !errors.Is(err, wantErr) {
		t.Fatalf("initAndRegisterBuiltInPlans() error = %v, want wrapped %v", err, wantErr)
	}
	if got := len(reg.List()); got != 0 {
		t.Fatalf("registry contains %d plans after initialization failure, want 0", got)
	}
	if !first.initialized || !failing.initialized {
		t.Fatal("expected plans through the failing initializer to be initialized")
	}
	if unreached.initialized {
		t.Fatal("initialized a plan after an earlier initialization failure")
	}
}

func TestInitAndRegisterBuiltInPlansRegistersAfterSuccessfulInitialization(t *testing.T) {
	first := &builtInInitTestPlan{name: "first"}
	second := &builtInInitTestPlan{name: "second"}
	reg := NewPlanRegistry()

	if err := initAndRegisterBuiltInPlans(reg, data.NewFeatureRegistry(), first, second); err != nil {
		t.Fatalf("initAndRegisterBuiltInPlans() error = %v", err)
	}
	if !first.initialized || !second.initialized {
		t.Fatal("expected every plan to initialize before registration")
	}
	if got := len(reg.List()); got != 2 {
		t.Fatalf("registry contains %d plans, want 2", got)
	}
	active, err := reg.Active()
	if err != nil {
		t.Fatalf("Active() error = %v", err)
	}
	if active.Name() != first.name {
		t.Fatalf("active plan = %q, want %q", active.Name(), first.name)
	}
}
