package shadow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	paperControlChildScenarioEnv = "GELT_TEST_PAPER_CONTROL_SCENARIO"
	paperControlChildStoreEnv    = "GELT_TEST_PAPER_CONTROL_STORE"
	paperControlChildScenario    = "reject-unresolved-lockout-clear"
	paperControlChildMarker      = ".gelt-paper-control-fixture"
	paperControlChildMarkerValue = "gelt paper control subprocess fixture v1\n"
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

func TestPaperRunnerControlUnresolvedLockoutRejectsClearAcrossProcesses(t *testing.T) {
	root, err := os.MkdirTemp(t.TempDir(), "fixture-")
	if err != nil {
		t.Fatalf("create private child fixture directory: %v", err)
	}
	storePath := filepath.Join(root, "shadow.json")
	if err := os.WriteFile(filepath.Join(root, paperControlChildMarker), []byte(paperControlChildMarkerValue), 0600); err != nil {
		t.Fatalf("write private child fixture marker: %v", err)
	}
	state := unresolvedPaperRunnerControlFixture()
	store := NewStore(storePath, "")
	if err := store.SavePaperRunnerControl(state); err != nil {
		t.Fatalf("persist unresolved reconciliation lockout: %v", err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// #nosec G204 -- executable is this test binary and the test selector is fixed.
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestPaperRunnerControlChildHelper$", "-test.v")
	cmd.Env = replaceTestEnvironment(os.Environ(), paperControlChildScenarioEnv, paperControlChildScenario)
	cmd.Env = replaceTestEnvironment(cmd.Env, paperControlChildStoreEnv, storePath)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("child exceeded its fixed timeout: %s", output)
	}
	if err != nil {
		t.Fatalf("child rejected unresolved lockout clear: err=%v output=%s", err, output)
	}
	if !strings.Contains(string(output), "child rejected unresolved reconciliation lockout clear") {
		t.Fatalf("child did not report the fixed lockout-clear scenario: %s", output)
	}

	recovered := NewStore(storePath, "")
	got, err := recovered.LoadPaperRunnerControl()
	if err != nil || got != state {
		t.Fatalf("child clear attempt changed persisted lockout: got=%+v err=%v", got, err)
	}
}

// TestPaperRunnerControlChildHelper is only active for the one fixed scenario
// launched by TestPaperRunnerControlUnresolvedLockoutRejectsClearAcrossProcesses.
func TestPaperRunnerControlChildHelper(t *testing.T) {
	scenario := os.Getenv(paperControlChildScenarioEnv)
	if scenario == "" {
		return
	}
	if scenario != paperControlChildScenario {
		t.Fatalf("unsupported paper-control child scenario %q", scenario)
	}
	storePath := os.Getenv(paperControlChildStoreEnv)
	if err := validatePaperControlChildFixture(storePath); err != nil {
		t.Fatalf("refuse non-fixture child store: %v", err)
	}

	store := NewStore(storePath, "")
	before, err := store.LoadPaperRunnerControl()
	if err != nil || !before.LockoutLatched || before.LockoutReason != "reconciliation_unhealthy" ||
		!before.ReconciliationPending || before.PendingClientOrderID != "pending_1" {
		t.Fatalf("child fixture is not the expected unresolved lockout: state=%+v err=%v", before, err)
	}
	now := time.Date(2026, 12, 14, 15, 1, 0, 0, time.UTC)
	if err := store.ClearPaperRunnerLockout(now, true); !errors.Is(err, ErrPaperRunnerControl) {
		t.Fatalf("child cleared unresolved reconciliation lockout: %v", err)
	}
	after, err := store.LoadPaperRunnerControl()
	if err != nil || after != before {
		t.Fatalf("rejected child clear changed durable state: before=%+v after=%+v err=%v", before, after, err)
	}
	t.Log("child rejected unresolved reconciliation lockout clear")
}

func unresolvedPaperRunnerControlFixture() PaperRunnerControlState {
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	return PaperRunnerControlState{
		SchemaVersion: PaperRunnerControlSchemaVersion, Initialized: true,
		AccountID: "11111111-2222-4333-8444-555555555555", UpdatedAt: now, SessionDate: "2026-12-14",
		DayStartEquityUSD: 10_000, HighWaterEquityUSD: 10_000,
		LockoutLatched: true, LockoutReason: "reconciliation_unhealthy",
		ReconciliationPending: true, PendingClientOrderID: "pending_1",
	}
}

func replaceTestEnvironment(env []string, key, value string) []string {
	prefix := key + "="
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, prefix+value)
}

func validatePaperControlChildFixture(storePath string) (resultErr error) {
	if !filepath.IsAbs(storePath) || filepath.Clean(storePath) != storePath || filepath.Base(storePath) != "shadow.json" {
		return fmt.Errorf("unexpected test store path")
	}
	tempRoot, err := filepath.Abs(os.TempDir())
	if err != nil {
		return fmt.Errorf("resolve temporary root: %w", err)
	}
	rel, err := filepath.Rel(tempRoot, storePath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("fixture root is outside temporary root")
	}
	relDir := filepath.Dir(rel)
	if relDir == "." {
		return fmt.Errorf("fixture store is not in a private child directory")
	}
	tempRootHandle, err := os.OpenRoot(tempRoot)
	if err != nil {
		return fmt.Errorf("open temporary root: %w", err)
	}
	defer func() {
		if closeErr := tempRootHandle.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close temporary root: %w", closeErr))
		}
	}()
	current := "."
	var fixtureInfo os.FileInfo
	for _, part := range strings.Split(relDir, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("fixture path has an invalid directory component")
		}
		current = filepath.Join(current, part)
		info, err := tempRootHandle.Lstat(current)
		if err != nil {
			return fmt.Errorf("inspect fixture directory: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("fixture path contains a symlink or non-directory component")
		}
		fixtureInfo = info
	}
	if fixtureInfo == nil || fixtureInfo.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("fixture directory is not private")
	}
	markerRel := filepath.Join(relDir, paperControlChildMarker)
	markerInfo, err := tempRootHandle.Lstat(markerRel)
	if err != nil {
		return fmt.Errorf("stat fixture marker: %w", err)
	}
	if !markerInfo.Mode().IsRegular() || markerInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("fixture marker is not a private regular file: mode=%#o", markerInfo.Mode().Perm())
	}
	marker, err := tempRootHandle.ReadFile(markerRel)
	if err != nil {
		return fmt.Errorf("read fixture marker: %w", err)
	}
	if string(marker) != paperControlChildMarkerValue {
		return fmt.Errorf("fixture marker content mismatch")
	}
	controlRel := filepath.Join(relDir, filepath.Base(paperRunnerControlPath(storePath)))
	controlInfo, err := tempRootHandle.Lstat(controlRel)
	if err != nil {
		return fmt.Errorf("stat control state: %w", err)
	}
	if !controlInfo.Mode().IsRegular() || controlInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("control state is not a private regular file: mode=%#o", controlInfo.Mode().Perm())
	}
	return nil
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
