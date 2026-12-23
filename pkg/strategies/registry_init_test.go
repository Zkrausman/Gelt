package strategies

import (
	"context"
	"errors"
	"testing"
	"time"

	"gelt/internal/catalog"
	"gelt/pkg/data"
)

type defaultInitTestStrategy struct {
	name        string
	initErr     error
	initialized bool
}

func (s *defaultInitTestStrategy) Name() string        { return s.name }
func (s *defaultInitTestStrategy) Description() string { return "test strategy" }
func (s *defaultInitTestStrategy) Init(*data.FeatureRegistry) error {
	s.initialized = true
	return s.initErr
}
func (s *defaultInitTestStrategy) SetParams(map[string]float64) {}
func (s *defaultInitTestStrategy) CapitalRequirement() float64  { return 0 }
func (s *defaultInitTestStrategy) IsIntradayOnly() bool         { return false }
func (s *defaultInitTestStrategy) Evaluate(context.Context, time.Time, string, []float64, []float64) (StrategySignal, error) {
	return StrategySignal{}, nil
}

func TestInitAndRegisterDefaultStrategiesInitErrorLeavesRegistryEmpty(t *testing.T) {
	wantErr := errors.New("invalid test configuration")
	first := &defaultInitTestStrategy{name: "first"}
	failing := &defaultInitTestStrategy{name: "failing", initErr: wantErr}
	unreached := &defaultInitTestStrategy{name: "unreached"}
	reg := NewRegistry()

	err := catalog.InitAndRegisterDefaultStrategies(reg, data.NewFeatureRegistry(), first, failing, unreached)
	if !errors.Is(err, wantErr) {
		t.Fatalf("initAndRegisterDefaultStrategies() error = %v, want wrapped %v", err, wantErr)
	}
	if got := len(reg.List()); got != 0 {
		t.Fatalf("registry contains %d strategies after initialization failure, want 0", got)
	}
	if !first.initialized || !failing.initialized {
		t.Fatal("expected strategies through the failing initializer to be initialized")
	}
	if unreached.initialized {
		t.Fatal("initialized a strategy after an earlier initialization failure")
	}
}

func TestInitAndRegisterDefaultStrategiesRegistersAfterSuccessfulInitialization(t *testing.T) {
	first := &defaultInitTestStrategy{name: "first"}
	second := &defaultInitTestStrategy{name: "second"}
	reg := NewRegistry()

	if err := catalog.InitAndRegisterDefaultStrategies(reg, data.NewFeatureRegistry(), first, second); err != nil {
		t.Fatalf("initAndRegisterDefaultStrategies() error = %v", err)
	}
	if !first.initialized || !second.initialized {
		t.Fatal("expected every strategy to initialize before registration")
	}
	if got := len(reg.List()); got != 2 {
		t.Fatalf("registry contains %d strategies, want 2", got)
	}
	for _, strategy := range reg.List() {
		if !strategy.(*defaultInitTestStrategy).initialized {
			t.Fatalf("registered uninitialized strategy %q", strategy.Name())
		}
	}
}
