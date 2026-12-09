package risk

import (
	"log/slog"
	"math"
	"reflect"
	"sync"
)

// PlanRegistryDemoter is an interface abstracting the DemotePlan method of plans.PlanRegistry
// to avoid an import cycle between pkg/risk and pkg/plans.
type PlanRegistryDemoter interface {
	DemotePlan(name string) error
}

// IntradayDrawdownMonitor tracks the peak value of the active plan/account during a live session.
// It acts as a hard kill switch if the intraday drawdown exceeds a configured limit,
// demoting the active strategy to a defensive baseline and locking it for the session.
type IntradayDrawdownMonitor struct {
	mu           sync.RWMutex
	registry     PlanRegistryDemoter
	peakEquity   float64
	drawdownPct  float64
	fallbackPlan string
	tripped      bool
}

// NewIntradayDrawdownMonitor initializes a new IntradayDrawdownMonitor.
func NewIntradayDrawdownMonitor(registry PlanRegistryDemoter, maxDrawdownPct float64, fallbackPlan string) *IntradayDrawdownMonitor {
	monitor := &IntradayDrawdownMonitor{
		registry:     registry,
		drawdownPct:  maxDrawdownPct,
		fallbackPlan: fallbackPlan,
	}
	if !finiteDrawdownValue(maxDrawdownPct) {
		monitor.tripped = true
		monitor.killSwitchNoLock()
	}
	return monitor
}

// UpdateEquity evaluates the current equity against the peak observed equity.
// If the current drawdown exceeds the configured limit, it triggers the KillSwitch.
func (m *IntradayDrawdownMonitor) UpdateEquity(currentEquity float64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.tripped {
		return // Already demoted
	}

	if !finiteDrawdownValue(currentEquity) || !finiteDrawdownValue(m.peakEquity) || !finiteDrawdownValue(m.drawdownPct) || currentEquity < 0 {
		m.tripped = true
		m.killSwitchNoLock()
		return
	}

	if currentEquity > m.peakEquity {
		m.peakEquity = currentEquity
		return
	}

	if m.peakEquity > 0 {
		currentDrawdownPct := ((m.peakEquity - currentEquity) / m.peakEquity) * 100.0

		// Check against max allowed drawdown (e.g., -1.5%).
		// If provided as negative (e.g. -1.5), flip it to compare.
		limit := m.drawdownPct
		if limit < 0 {
			limit = -limit
		}

		if currentDrawdownPct > limit {
			m.tripped = true
			m.killSwitchNoLock()
		}
	}
}

// killSwitchNoLock handles the demotion. It assumes mu is held.
func (m *IntradayDrawdownMonitor) killSwitchNoLock() {
	slog.Warn("EMERGENCY: Intraday drawdown exceeded limit, triggering kill switch",
		"fallback_plan", m.fallbackPlan,
	)

	if nilPlanRegistryDemoter(m.registry) {
		slog.Error("Failed to demote plan via kill switch", "error", "plan registry is unavailable")
		return
	}
	err := m.registry.DemotePlan(m.fallbackPlan)
	if err != nil {
		slog.Error("Failed to demote plan via kill switch", "error", err)
	}
}

// KillSwitch is an explicit trigger to activate the demotion logic.
func (m *IntradayDrawdownMonitor) KillSwitch() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.tripped {
		return
	}
	m.tripped = true
	m.killSwitchNoLock()
}

// Reset resets the monitor for a new session.
func (m *IntradayDrawdownMonitor) Reset(initialEquity float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.peakEquity = initialEquity
	m.tripped = !finiteDrawdownValue(initialEquity) || initialEquity < 0 || !finiteDrawdownValue(m.drawdownPct)
	if m.tripped {
		m.killSwitchNoLock()
	}
}

func finiteDrawdownValue(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func nilPlanRegistryDemoter(registry PlanRegistryDemoter) bool {
	if registry == nil {
		return true
	}
	value := reflect.ValueOf(registry)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice, reflect.UnsafePointer:
		return value.IsNil()
	case reflect.Invalid, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		reflect.Array, reflect.String, reflect.Struct:
		return false
	}
	return false
}

// IsTripped returns true if the kill switch has been activated during the current session.
func (m *IntradayDrawdownMonitor) IsTripped() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tripped
}
