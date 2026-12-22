package risk

import (
	"math"
	"testing"
)

func TestEquityCurveMonitor_CheckDrawdown(t *testing.T) {
	monitor := NewEquityCurveMonitor(10000.0)

	// Test 1: Equity increases, HWM updates, no halt
	monitor.CheckDrawdown(10500.0, 2.0)
	if monitor.IsHalted() {
		t.Errorf("Expected not halted, got halted")
	}

	// Test 2: Equity drops, but within threshold
	monitor.CheckDrawdown(10350.0, 2.0) // HWM is 10500, drop is ~1.43%
	if monitor.IsHalted() {
		t.Errorf("Expected not halted after minor drop, got halted")
	}

	// Test 3: Equity drops past threshold, halt triggered
	monitor.CheckDrawdown(10200.0, 2.0) // HWM is 10500, drop is > 2.0%
	if !monitor.IsHalted() {
		t.Errorf("Expected halted after critical drawdown, got not halted")
	}

	// Test 4: Check state remains halted on partial recovery
	monitor.CheckDrawdown(10600.0, 2.0)
	if !monitor.IsHalted() {
		t.Errorf("Expected to remain halted on partial recovery until manually reset")
	}

	// Test 5: Reset
	monitor.ResetHalt(10600.0)
	if monitor.IsHalted() {
		t.Errorf("Expected not halted after reset")
	}
}

func TestEquityCurveMonitorFailsClosedOnInvalidArithmeticInputs(t *testing.T) {
	tests := []struct {
		name    string
		initial float64
		current float64
		limit   float64
	}{
		{name: "NaN current equity", initial: 100, current: math.NaN(), limit: 2},
		{name: "infinite current equity", initial: 100, current: math.Inf(1), limit: 2},
		{name: "NaN threshold", initial: 100, current: 90, limit: math.NaN()},
		{name: "infinite threshold", initial: 100, current: 90, limit: math.Inf(1)},
		{name: "nonfinite high-water mark", initial: math.Inf(1), current: 90, limit: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			monitor := NewEquityCurveMonitor(test.initial)
			monitor.CheckDrawdown(test.current, test.limit)
			if !monitor.IsHalted() {
				t.Fatal("invalid drawdown arithmetic must halt the monitor")
			}
		})
	}
}

func TestEquityCurveMonitorInvalidResetCannotClearHalt(t *testing.T) {
	monitor := NewEquityCurveMonitor(100)
	monitor.CheckDrawdown(80, 2)
	if !monitor.IsHalted() {
		t.Fatal("expected setup drawdown to halt the monitor")
	}

	monitor.ResetHalt(math.NaN())
	if !monitor.IsHalted() {
		t.Fatal("reset with nonfinite equity must not clear the monitor")
	}
}

func TestNewEquityCurveMonitorWithNonfiniteInitialEquityStartsHalted(t *testing.T) {
	for _, test := range []struct {
		name    string
		initial float64
	}{
		{name: "NaN", initial: math.NaN()},
		{name: "positive infinity", initial: math.Inf(1)},
		{name: "negative infinity", initial: math.Inf(-1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			monitor := NewEquityCurveMonitor(test.initial)
			if !monitor.IsHalted() {
				t.Fatal("nonfinite initial equity must start the monitor halted")
			}
		})
	}
}

func TestEquityCurveMonitorExactLimit(t *testing.T) {
	m := NewEquityCurveMonitor(20)
	m.CheckDrawdown(19.7, 1.5)
	if m.IsHalted() {
		t.Fatal("exactly 1.5% must not halt")
	}
	m.CheckDrawdown(math.Nextafter(19.7, 0), 1.5)
	if !m.IsHalted() {
		t.Fatal("one step below the equity boundary must halt")
	}
	m.ResetHalt(20)
	m.CheckDrawdown(20, -1.5)
	if !m.IsHalted() {
		t.Fatal("zero drawdown exceeds a negative global limit")
	}
}
