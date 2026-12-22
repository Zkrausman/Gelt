package risk

import (
	"math"
	"testing"
)

// MockDemoter implements PlanRegistryDemoter for testing
type MockDemoter struct {
	ActivePlan string
	Locked     bool
	DemoteErr  error
}

func (m *MockDemoter) DemotePlan(name string) error {
	if m.DemoteErr != nil {
		return m.DemoteErr
	}
	m.ActivePlan = name
	m.Locked = true
	return nil
}

func TestIntradayDrawdownMonitor_DrawdownTriggersKillSwitch(t *testing.T) {
	demoter := &MockDemoter{
		ActivePlan: "IntradayAlphaPlan",
		Locked:     false,
	}

	monitor := NewIntradayDrawdownMonitor(demoter, -1.5, "DefensiveCashPlan")

	// Set initial equity
	monitor.Reset(10000.0)

	// Update to a new peak
	monitor.UpdateEquity(10200.0)
	if monitor.peakEquity != 10200.0 {
		t.Fatalf("expected peak to be 10200.0, got %v", monitor.peakEquity)
	}

	// Small drawdown (-1.0%), should not trigger
	monitor.UpdateEquity(10098.0)
	if monitor.IsTripped() {
		t.Fatalf("expected monitor to not be tripped at -1.0%% drawdown")
	}
	if demoter.Locked {
		t.Fatalf("expected demoter not to be locked")
	}

	// -1.51% drawdown, should trigger
	// 10200 * (1 - 0.0151) = 10045.98
	monitor.UpdateEquity(10045.0)

	if !monitor.IsTripped() {
		t.Fatalf("expected monitor to be tripped at >1.5%% drawdown")
	}

	if demoter.ActivePlan != "DefensiveCashPlan" {
		t.Fatalf("expected active plan to be DefensiveCashPlan, got %v", demoter.ActivePlan)
	}

	if !demoter.Locked {
		t.Fatalf("expected plan registry to be locked after demotion")
	}
}

func TestIntradayDrawdownMonitor_KillSwitchExplicit(t *testing.T) {
	demoter := &MockDemoter{
		ActivePlan: "IntradayAlphaPlan",
		Locked:     false,
	}

	monitor := NewIntradayDrawdownMonitor(demoter, 1.5, "RangeBoundDefensivePlan")

	monitor.KillSwitch()

	if !monitor.IsTripped() {
		t.Fatalf("expected monitor to be tripped")
	}

	if demoter.ActivePlan != "RangeBoundDefensivePlan" {
		t.Fatalf("expected active plan to be RangeBoundDefensivePlan, got %v", demoter.ActivePlan)
	}

	if !demoter.Locked {
		t.Fatalf("expected lock to be true")
	}
}

func TestIntradayDrawdownMonitor_InvalidArithmeticTrips(t *testing.T) {
	tests := []struct {
		name      string
		threshold float64
		current   float64
		initial   float64
	}{
		{name: "NaN equity", threshold: 1.5, current: math.NaN(), initial: 100},
		{name: "positive infinite equity", threshold: 1.5, current: math.Inf(1), initial: 100},
		{name: "NaN threshold", threshold: math.NaN(), current: 90, initial: 100},
		{name: "infinite threshold", threshold: math.Inf(1), current: 90, initial: 100},
		{name: "negative equity from zero high water", threshold: 1.5, current: -1, initial: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			demoter := &MockDemoter{}
			monitor := NewIntradayDrawdownMonitor(demoter, test.threshold, "DefensiveCashPlan")
			monitor.Reset(test.initial)
			monitor.UpdateEquity(test.current)
			if !monitor.IsTripped() {
				t.Fatal("invalid equity arithmetic must trip the monitor")
			}
			if demoter.ActivePlan != "DefensiveCashPlan" {
				t.Fatalf("tripped monitor did not demote: %+v", demoter)
			}
		})
	}
}

func TestIntradayDrawdownMonitor_InvalidThresholdStartsTripped(t *testing.T) {
	tests := []struct {
		name      string
		threshold float64
	}{{"NaN", math.NaN()}, {"infinity", math.Inf(1)}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			monitor := NewIntradayDrawdownMonitor(&MockDemoter{}, test.threshold, "DefensiveCashPlan")
			if !monitor.IsTripped() {
				t.Fatal("invalid drawdown threshold must start tripped")
			}
		})
	}
}

func TestIntradayDrawdownMonitor_NilDemoterDoesNotPanic(t *testing.T) {
	var typedNil *MockDemoter
	tests := []struct {
		name    string
		demoter PlanRegistryDemoter
	}{{"nil interface", nil}, {"typed nil", typedNil}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			monitor := NewIntradayDrawdownMonitor(test.demoter, 1.5, "DefensiveCashPlan")
			monitor.KillSwitch()
			if !monitor.IsTripped() {
				t.Fatal("explicit kill switch must remain latched without a demoter")
			}
		})
	}
}

func TestIntradayDrawdownMonitorExactLimit(t *testing.T) {
	for _, limit := range []float64{1.5, -1.5} {
		d := &MockDemoter{}
		m := NewIntradayDrawdownMonitor(d, limit, "cash")
		m.UpdateEquity(20)
		m.UpdateEquity(19.7)
		if m.IsTripped() || d.Locked {
			t.Fatalf("limit %v: exactly 1.5%% must not demote", limit)
		}
		m.UpdateEquity(math.Nextafter(19.7, 0))
		if !m.IsTripped() || d.ActivePlan != "cash" {
			t.Fatalf("limit %v: one step below the boundary must demote", limit)
		}
		d.Locked = false
		m.UpdateEquity(21)
		if !m.IsTripped() || d.Locked {
			t.Fatal("recovery must leave the latch set without another demotion")
		}
		m.Reset(-1)
		if !m.IsTripped() || !d.Locked {
			t.Fatal("negative reset equity must trip and demote")
		}
		m.Reset(20)
		if m.IsTripped() {
			t.Fatal("valid reset must clear the latch")
		}
	}
}
