package books

import (
	"testing"
	"time"
)

func TestMatchedAdverseSlippage(t *testing.T) {
	for _, side := range []string{"buy", "sell"} {
		var m Metrics
		x := Execution{USD: 10050000, Qty: 200000}
		if side == "sell" {
			x.USD = 9950000
		}
		m.match(Decision{Close: 50000}, side, x)
		if m.MaxSlipBP != 50 || m.Incomplete {
			t.Fatal(m)
		}
		m.match(Decision{}, side, x)
		if !m.Incomplete {
			t.Fatal("missing price treated as zero slippage")
		}
	}
}

func TestAdmissionRequiresQualifiedFreshness(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a := Allocation{Policy: Policy{Start: start, End: start.Add(120 * time.Hour), MaxAge: 72 * time.Hour, MinTrips: 2},
		Stage: Allocated, Reserved: Ticket, QualifiedAt: start, Paper: Metrics{Trips: 1, LastClosed: start.Add(73 * time.Hour)}}
	at := start.Add(74 * time.Hour)
	if a.admit(at, "buy") {
		t.Fatal("undersampled Paper extended expired admission")
	}
	a.Paper.Trips++
	if !a.admit(at, "buy") {
		t.Fatal("fresh qualifying Paper evidence ignored")
	}
}

func TestPartialExitOnlyAffectsRealizedDrawdown(t *testing.T) {
	p := Policy{Capital: 50_000_000, MinTrips: 1, ReferenceReturnBP: 50, MaxDriftBP: 20, MinReturnBP: 30, MaxDrawdownBP: 200}
	m := Metrics{Trips: 1, ClosedNet: 200000, Net: 100000, Peak: 200000, Drawdown: 100000}
	if reason := m.breach(p); reason != "" {
		t.Fatal("partial sale changed completed return", reason)
	}
	p.MaxDriftBP = 50
	if reason := m.breach(p); reason != "" {
		t.Fatal("partial sale changed minimum return", reason)
	}
	p.MaxDrawdownBP = 10
	if reason := m.breach(p); reason != "drawdown" {
		t.Fatal("partial drawdown missed", reason)
	}
}
