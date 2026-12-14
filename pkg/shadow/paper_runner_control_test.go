package shadow

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPaperRunnerControlRoundTripAndLockout(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "shadow.json"), "")
	if _, err := store.LoadPaperRunnerControl(); !errors.Is(err, ErrPaperRunnerControlMissing) {
		t.Fatalf("missing control state: %v", err)
	}
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	state := PaperRunnerControlState{
		SchemaVersion: PaperRunnerControlSchemaVersion, Initialized: true,
		AccountID: "11111111-2222-4333-8444-555555555555", UpdatedAt: now, SessionDate: "2026-12-09",
		DayStartEquityUSD: 10_000, HighWaterEquityUSD: 10_000,
	}
	if err := store.SavePaperRunnerControl(state); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadPaperRunnerControl()
	if err != nil || got != state {
		t.Fatalf("control roundtrip: got=%+v err=%v", got, err)
	}
	if err := store.LatchPaperRunnerLockout(now.Add(time.Minute), "operator_kill_switch"); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadPaperRunnerControl()
	if err != nil || !got.LockoutLatched || got.OperatorKillSwitchLatched == nil || !*got.OperatorKillSwitchLatched || got.LockoutReason != "operator_kill_switch" {
		t.Fatalf("lockout did not persist: got=%+v err=%v", got, err)
	}
	if err := store.ClearPaperRunnerLockout(now.Add(2*time.Minute), false); !errors.Is(err, ErrPaperRunnerControl) {
		t.Fatalf("lockout cleared without open-order check: %v", err)
	}
	if err := store.ClearPaperRunnerLockout(now.Add(2*time.Minute), true); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadPaperRunnerControl()
	if err != nil || got.LockoutLatched || got.LockoutReason != "" || got.OperatorKillSwitchLatched == nil || *got.OperatorKillSwitchLatched {
		t.Fatalf("lockout clear did not persist: got=%+v err=%v", got, err)
	}
	info, err := os.Stat(paperRunnerControlPath(store.filePath))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("control state is not private: info=%v err=%v", info, err)
	}
}

func TestPaperRunnerControlLockoutCannotClearWhileReconciliationPendingAfterStoreReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shadow.json")
	store := NewStore(path, "")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	pending := PaperRunnerControlState{
		SchemaVersion: PaperRunnerControlSchemaVersion, Initialized: true,
		AccountID: "11111111-2222-4333-8444-555555555555", UpdatedAt: now, SessionDate: "2026-12-14",
		DayStartEquityUSD: 10_000, HighWaterEquityUSD: 10_000,
		LockoutLatched: true, LockoutReason: "reconciliation_unhealthy",
		ReconciliationPending: true, PendingClientOrderID: "pending_1",
	}
	if err := store.SavePaperRunnerControl(pending); err != nil {
		t.Fatalf("persist pending reconciliation lockout: %v", err)
	}

	// A fresh Store represents recovery from the same durable control record.
	recovered := NewStore(path, "")
	if err := recovered.ClearPaperRunnerLockout(now.Add(time.Minute), true); !errors.Is(err, ErrPaperRunnerControl) {
		t.Fatalf("lockout clear with unresolved reconciliation error=%v, want fail-closed rejection", err)
	}
	got, err := recovered.LoadPaperRunnerControl()
	if err != nil || !got.LockoutLatched || got.LockoutReason != "reconciliation_unhealthy" ||
		!got.ReconciliationPending || got.PendingClientOrderID != "pending_1" {
		t.Fatalf("rejected clear changed recovered reconciliation state: state=%+v err=%v", got, err)
	}

	// Only a separately persisted healthy reconciliation state permits clearing.
	got.ReconciliationPending = false
	got.PendingClientOrderID = ""
	got.UpdatedAt = now.Add(2 * time.Minute)
	if err := recovered.SavePaperRunnerControl(got); err != nil {
		t.Fatalf("persist healthy reconciliation: %v", err)
	}
	got, err = recovered.LoadPaperRunnerControl()
	if err != nil || !got.LockoutLatched || got.LockoutReason != "reconciliation_unhealthy" ||
		got.ReconciliationPending || got.PendingClientOrderID != "" {
		t.Fatalf("healthy reconciliation changed the lockout before explicit clear: state=%+v err=%v", got, err)
	}
	if err := recovered.ClearPaperRunnerLockout(now.Add(3*time.Minute), true); err != nil {
		t.Fatalf("clear lockout after healthy reconciliation: %v", err)
	}
	got, err = recovered.LoadPaperRunnerControl()
	if err != nil || got.LockoutLatched || got.LockoutReason != "" || got.ReconciliationPending || got.PendingClientOrderID != "" {
		t.Fatalf("healthy reconciliation did not permit an explicit clear: state=%+v err=%v", got, err)
	}
}

func TestPaperRunnerControlPreservesOperatorKillSwitchAlongsideBreaker(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "shadow.json"), "")
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	state := PaperRunnerControlState{
		SchemaVersion: PaperRunnerControlSchemaVersion, Initialized: true,
		AccountID: "11111111-2222-4333-8444-555555555555", UpdatedAt: now, SessionDate: "2026-12-09",
		DayStartEquityUSD: 10_000, HighWaterEquityUSD: 10_000, BreakerTripped: true,
		LockoutLatched: true, LockoutReason: "breaker_tripped",
	}
	if err := store.SavePaperRunnerControl(state); err != nil {
		t.Fatal(err)
	}
	if err := store.LatchPaperRunnerLockout(now.Add(time.Minute), "operator_kill_switch"); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadPaperRunnerControl()
	if err != nil || !got.BreakerTripped || got.OperatorKillSwitchLatched == nil || !*got.OperatorKillSwitchLatched || !got.LockoutLatched || got.LockoutReason != "breaker_tripped" {
		t.Fatalf("operator kill switch was not durably retained beside breaker: state=%+v err=%v", got, err)
	}
	if err := store.ClearPaperRunnerLockout(now.Add(2*time.Minute), true); !errors.Is(err, ErrPaperRunnerControl) {
		t.Fatalf("operator lockout cleared while breaker remained tripped: %v", err)
	}

	got.BreakerTripped = false
	got.LockoutReason = "operator_kill_switch"
	got.UpdatedAt = now.Add(2 * time.Minute)
	if err := store.SavePaperRunnerControl(got); err != nil {
		t.Fatal(err)
	}
	if err := store.ClearPaperRunnerLockout(now.Add(3*time.Minute), true); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadPaperRunnerControl()
	if err != nil || got.BreakerTripped || got.OperatorKillSwitchLatched == nil || *got.OperatorKillSwitchLatched || got.LockoutLatched || got.LockoutReason != "" {
		t.Fatalf("explicit operator clear did not release the independent latch: state=%+v err=%v", got, err)
	}
}

func TestPaperRunnerControlLoadsLegacyOperatorLockout(t *testing.T) {
	data := []byte(`{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-09T15:00:00Z","session_date":"2026-12-09","day_start_equity_usd":10000,"high_water_equity_usd":10000,"breaker_tripped":false,"lockout_latched":true,"lockout_reason":"operator_kill_switch","reconciliation_pending":false}`)
	state, err := decodePaperRunnerControl(data)
	if err != nil || state.OperatorKillSwitchLatched != nil || !state.LockoutLatched || state.LockoutReason != "operator_kill_switch" {
		t.Fatalf("legacy operator lockout failed to load safely: state=%+v err=%v", state, err)
	}
}

func TestPaperRunnerControlLoadsLegacyBreakerWithUnknownOperatorLatch(t *testing.T) {
	data := []byte(`{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-09T15:00:00Z","session_date":"2026-12-09","day_start_equity_usd":10000,"high_water_equity_usd":10000,"breaker_tripped":true,"lockout_latched":true,"lockout_reason":"breaker_tripped","reconciliation_pending":false}`)
	state, err := decodePaperRunnerControl(data)
	if err != nil || !state.BreakerTripped || state.OperatorKillSwitchLatched != nil || !state.LockoutLatched || state.LockoutReason != "breaker_tripped" {
		t.Fatalf("legacy breaker state lost its unknown operator-latch status: state=%+v err=%v", state, err)
	}
}

func TestPaperRunnerControlRejectsCorruptOrUnhealthyState(t *testing.T) {
	for _, data := range [][]byte{
		[]byte(`{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":false}`),
		[]byte(`{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-09T15:00:00Z","breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":false,"pending_client_order_id":"","lockout_latched":true}`),
		[]byte(`{"schema_version":1,"initialized":false,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-09T15:00:00Z","breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":false}`),
		[]byte(`{"schema_version":1,"initialized":true,"account_id":"11111111-2222-4333-8444-555555555555","updated_at":"2026-12-09T15:00:00Z","breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":true}`),
	} {
		if _, err := decodePaperRunnerControl(data); !errors.Is(err, ErrPaperRunnerControl) {
			t.Fatalf("accepted invalid control state %s: %v", data, err)
		}
	}
}

func TestWithPaperRunnerLockSerializesStores(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "shadow.json")
	const workers = 24
	var current, maximum atomic.Int32
	var wait sync.WaitGroup
	wait.Add(workers)
	for range workers {
		go func() {
			defer wait.Done()
			store := NewStore(storePath, "")
			if err := store.WithPaperRunnerLock(func() error {
				active := current.Add(1)
				for observed := maximum.Load(); active > observed && !maximum.CompareAndSwap(observed, active); observed = maximum.Load() {
				}
				time.Sleep(time.Millisecond)
				current.Add(-1)
				return nil
			}); err != nil {
				t.Errorf("paper runner lock: %v", err)
			}
		}()
	}
	wait.Wait()
	if got := maximum.Load(); got != 1 {
		t.Fatalf("paper runner operations overlapped: max=%d", got)
	}
}
