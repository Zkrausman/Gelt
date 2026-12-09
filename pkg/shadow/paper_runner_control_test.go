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
	if err != nil || !got.LockoutLatched || got.LockoutReason != "operator_kill_switch" {
		t.Fatalf("lockout did not persist: got=%+v err=%v", got, err)
	}
	if err := store.ClearPaperRunnerLockout(now.Add(2*time.Minute), false); !errors.Is(err, ErrPaperRunnerControl) {
		t.Fatalf("lockout cleared without open-order check: %v", err)
	}
	if err := store.ClearPaperRunnerLockout(now.Add(2*time.Minute), true); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadPaperRunnerControl()
	if err != nil || got.LockoutLatched || got.LockoutReason != "" {
		t.Fatalf("lockout clear did not persist: got=%+v err=%v", got, err)
	}
	info, err := os.Stat(paperRunnerControlPath(store.filePath))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("control state is not private: info=%v err=%v", info, err)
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
