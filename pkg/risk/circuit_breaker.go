package risk

import "gelt/internal/guard"

type EquityCurveMonitor = guard.EquityCurveMonitor

func NewEquityCurveMonitor(initialEquity float64) *EquityCurveMonitor {
	return guard.NewEquityCurveMonitor(initialEquity)
}

var GlobalBreaker = guard.InitialBreaker

func init() { guard.BindBreaker(func() *EquityCurveMonitor { return GlobalBreaker }) }
