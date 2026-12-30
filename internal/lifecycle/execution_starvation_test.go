package lifecycle

import "testing"

func TestExecutionStarvation(t *testing.T) {
	deferWide := &ExecutionObservation{WideSpreadDeferred: true}
	// Both display 8000.00 bps. A sub-cent shortfall is still decisive.
	low := &ExecutionObservation{Intended: "100", Unfinished: "20.00000000000000000001", Completion: "8000.00"}
	at := &ExecutionObservation{Intended: "100", Unfinished: "20.00", Completion: "8000"}
	var state ExecutionState
	for i, step := range []struct {
		o        *ExecutionObservation
		reason   string
		cooldown bool
	}{
		{low, executionWatch, false}, {at, "HOLD", false},
		{deferWide, executionWatch, false}, {nil, "INSUFFICIENT_EVIDENCE", false},
		{deferWide, executionWatch, false}, {low, ExecutionStarvation, true},
		{at, "COOLDOWN", true}, {low, "COOLDOWN_RESET", true},
		{at, "COOLDOWN", true}, {nil, "INSUFFICIENT_EVIDENCE", true},
		{at, "COOLDOWN", true}, {at, "COOLDOWN_COMPLETE", false},
	} {
		next, err := state.Observe(step.o)
		if err != nil || next.Reason != step.reason || next.Cooldown != step.cooldown {
			t.Fatal(i, next, err)
		}
		state = next
	}
}

func TestExecutionBounds(t *testing.T) {
	for _, o := range []ExecutionObservation{
		{}, {WideSpreadDeferred: true, Completion: "0"},
		{Intended: "0", Unfinished: "0", Completion: "10000"},
		{Intended: "100", Unfinished: "101", Completion: "0"},
		{Intended: "100", Unfinished: "-1", Completion: "10000"},
		{Intended: "100", Unfinished: "21", Completion: "8000"},
		{Intended: "100", Unfinished: "0", Completion: "10001"},
		{Intended: "100", Unfinished: "1e-5", Completion: "10000"},
		{Intended: "100", Unfinished: "1/3", Completion: "9966.67"},
	} {
		if _, err := (ExecutionState{}).Observe(&o); err == nil {
			t.Fatal(o)
		}
	}
}
