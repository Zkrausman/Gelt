package lifecycle

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func executionTick(t *testing.T, dir string, day int, execution *ExecutionObservation, dd, drift, fresh, target string, want int) Receipt {
	t.Helper()
	price := drift
	if drift == "absent" {
		price = "0"
	}
	f, raw, at := inputs(day, dd, fresh, price)
	var rows []evidence
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if drift == "absent" {
		rows[0].Realized = nil
	}
	rows[0].Execution = execution
	rows[0].Target = target
	extra, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := Run(dir, example(t), f, extra, at); err != nil || n != want {
		t.Fatal(n, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(read(t, filepath.Join(dir, "snapshot.json")), &snap); err != nil || !snap.Locked {
		t.Fatal(err, snap)
	}
	return snap.Recent[len(snap.Recent)-1]
}

func TestExecutionReceiptRecovery(t *testing.T) {
	dir := t.TempDir()
	wide := &ExecutionObservation{WideSpreadDeferred: true}
	partial := &ExecutionObservation{Intended: "225.00", Unfinished: "50.00", Completion: "7777.78"}
	clear := &ExecutionObservation{Intended: "225.00", Unfinished: "0.00", Completion: "10000.00"}
	for i, step := range []struct {
		day           int
		o             *ExecutionObservation
		stage, reason string
	}{
		{0, nil, paper, "POLICY_PASSED"},
		{1, wide, paper, executionWatch},
		{3, wide, paper, executionWatch},
		{4, partial, demoted, ExecutionStarvation},
		{5, clear, demoted, "COOLDOWN"},
		{6, nil, demoted, "INSUFFICIENT_EVIDENCE"},
		{7, clear, demoted, "COOLDOWN"},
		{9, clear, demoted, "COOLDOWN"},
		{10, clear, shadow, "COOLDOWN_COMPLETE"},
	} {
		r := executionTick(t, dir, step.day, step.o, "0", "15", "current", "", 1)
		if r.Reason != step.reason || r.To != step.stage || r.Metrics["slippage_drift_bps"] != "10" {
			t.Fatal(i, r)
		}
		if r.Reason == ExecutionStarvation && (r.Metrics["execution_streak"] != "2" || r.Metrics["unfinished_notional_usd"] != "50") {
			t.Fatal(r)
		}
		if again := executionTick(t, dir, step.day, step.o, "0", "15", "current", "", 0); again.Key != r.Key {
			t.Fatal(again)
		}
	}
}

func TestExecutionRiskPrecedence(t *testing.T) {
	for _, tc := range []struct{ dd, slip, target, want string }{
		{"0.26", "16", "", "DRAWDOWN_BREACH"},
		{"0", "15.000000000000000001", "", "SLIPPAGE_DRIFT"},
		{"0", "15", demoted, "SAFETY_REQUEST"},
	} {
		dir := t.TempDir()
		bad := &ExecutionObservation{WideSpreadDeferred: true}
		executionTick(t, dir, 0, nil, "0", "5", "current", "", 1)
		executionTick(t, dir, 1, bad, "0", "5", "current", "", 1)
		r := executionTick(t, dir, 2, bad, tc.dd, tc.slip, "current", tc.target, 1)
		if r.To != demoted || r.Reason != tc.want {
			t.Fatal(r)
		}
	}
}

func TestExecutionGapInterruptsWatch(t *testing.T) {
	dir := t.TempDir()
	wide := &ExecutionObservation{WideSpreadDeferred: true}
	executionTick(t, dir, 0, nil, "0", "5", "current", "", 1)
	executionTick(t, dir, 1, wide, "0", "5", "current", "", 1)
	if stale := executionTick(t, dir, 2, wide, "0", "5", "gap", "", 1); stale.Reason != frozen || stale.Metrics["execution_streak"] != "0" {
		t.Fatal(stale)
	}
	if next := executionTick(t, dir, 3, wide, "0", "5", "current", "", 1); next.Reason != executionWatch || next.To != paper {
		t.Fatal(next)
	}
}

func TestExecutionDeferralsWithoutFills(t *testing.T) {
	dir := t.TempDir()
	wide := &ExecutionObservation{WideSpreadDeferred: true}
	executionTick(t, dir, 0, nil, "0", "5", "current", "", 1)
	first := executionTick(t, dir, 1, wide, "0", "absent", "current", "", 1)
	second := executionTick(t, dir, 2, wide, "0", "absent", "current", "", 1)
	if first.To != paper || first.Metrics["execution_streak"] != "1" || second.To != demoted ||
		second.Reason != ExecutionStarvation || first.Metrics["slippage_drift_bps"] != "" || second.Metrics["slippage_drift_bps"] != "" {
		t.Fatal(first, second)
	}
}

func TestExecutionWatchRetryReset(t *testing.T) {
	wide := &ExecutionObservation{WideSpreadDeferred: true}
	for _, tc := range []struct {
		name, fresh string
		retry       *ExecutionObservation
	}{
		{"stale", "gap", wide},
		{"missing", "current", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			executionTick(t, dir, 0, nil, "0", "5", "current", "", 1)
			watch := executionTick(t, dir, 1, wide, "0", "5", "current", "", 1)
			if watch.Reason != executionWatch || watch.Metrics["execution_streak"] != "1" {
				t.Fatal(watch)
			}
			executionTick(t, dir, 1, tc.retry, "0", "5", tc.fresh, "", 0)
			resetKey := func() string {
				t.Helper()
				var pin checkpoint
				if err := json.Unmarshal(read(t, filepath.Join(dir, "binding.json")), &pin); err != nil {
					t.Fatal(err)
				}
				return pin.ExecutionResets[watch.ID]
			}
			if key := resetKey(); key != watch.Key {
				t.Fatalf("reset bound to %q, want %q", key, watch.Key)
			}
			// A subsequent valid retry cannot restore credit or rewrite history.
			again := executionTick(t, dir, 1, wide, "0", "5", "current", "", 0)
			if again.Key != watch.Key || again.Metrics["execution_streak"] != "1" || resetKey() != watch.Key {
				t.Fatal(again)
			}
			next := executionTick(t, dir, 2, wide, "0", "5", "current", "", 1)
			if next.To != paper || next.Reason != executionWatch || next.Metrics["execution_streak"] != "1" || resetKey() != "" {
				t.Fatal(next)
			}
			trip := executionTick(t, dir, 3, wide, "0", "5", "current", "", 1)
			if trip.To != demoted || trip.Reason != ExecutionStarvation || trip.Metrics["execution_streak"] != "2" {
				t.Fatal(trip)
			}
		})
	}
}
