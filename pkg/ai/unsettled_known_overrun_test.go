package ai

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A recoverable known-overrun marker must block new admissions after reopening
// the same SQLite file, even when the original reservation belongs to December.
func TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen(t *testing.T) {
	ctx := context.Background()
	dec := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	jan := dec.Add(2 * time.Second)
	path := filepath.Join(t.TempDir(), "double-failure.db")
	original, closeOriginal := openKnownOverrunStore(t, path)
	for _, q := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
	} {
		if _, err := original.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	snap := graderSnapshot(dec)
	session, err := NewSession(snap.PinnedModel, snap.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	if bound, err := EstimateMaxCost(rate); err != nil || bound != 120 {
		t.Fatalf("hold=%d err=%v", bound, err)
	}
	first := budgetTestTransport(t, snap, dec)
	first.actual = 121
	a := newMockAdapter(first, original, rate)
	a.now = func() time.Time { return dec }
	result, err := a.Evaluate(ctx, session, snap, "first")
	if err == nil || !strings.Contains(err.Error(), "mock receipt failed") || !strings.Contains(err.Error(), "mock settlement failed") || errors.Is(err, errAIUsageOverrun) || first.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected failed receipt and rolled-back settlement, got %v", err)
	}
	if err := original.reserveAIUsage(ctx, "december-check", 1, dec); !errors.Is(err, errAIBudgetPaused) {
		t.Error("new December reservation admitted during unresolved known overrun")
	}
	assertKnownOverrunLiability(t, original, "unknown", 121, 120, 0, 0)
	// Remove the persisted fault fixtures before reopening. Do not supply the lost amount.
	for _, name := range []string{"fail_receipt", "fail_pause"} {
		if _, err := original.db.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	if err := closeOriginal(); err != nil {
		t.Fatal(err)
	}
	db, _ := openKnownOverrunStore(t, path)
	fresh := graderSnapshot(jan)
	next := budgetTestTransport(t, fresh, jan)
	b := newMockAdapter(next, db, rate)
	b.now = func() time.Time { return jan }
	if _, err := b.Evaluate(ctx, session, fresh, "january-check"); !errors.Is(err, errAIBudgetPaused) || next.calls.Load() != 0 {
		t.Errorf("expected January admission to stop before mock transport, calls=%d err=%v", next.calls.Load(), err)
	}
	assertKnownOverrunLiability(t, db, "unknown", 121, 120, 0, 0)
	if err := db.reconcileAIUsage(ctx, "first", 121, jan); !errors.Is(err, errAIUsageOverrun) {
		t.Fatalf("explicit settlement did not record the known overrun: %v", err)
	}
	assertKnownOverrunLiability(t, db, "reconciled", 121, 0, 121, 1)
}

// If the liability marker also cannot be written, a cold process must still
// deny new admission without receiving any in-memory pause or actual-usage value.
func TestUnpersistedKnownOverrunBlocksColdProcess(t *testing.T) {
	ctx := context.Background()
	dec := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "triple-failure.db")
	original, closeOriginal := openKnownOverrunStore(t, path)
	for _, q := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
		"CREATE TRIGGER fail_liability BEFORE UPDATE ON main.ai_budget_reservations WHEN NEW.status = 'unknown' BEGIN SELECT RAISE(ABORT,'mock liability write failed'); END",
	} {
		if _, err := original.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	snap := graderSnapshot(dec)
	session, err := NewSession(snap.PinnedModel, snap.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	first := budgetTestTransport(t, snap, dec)
	first.actual = 121
	a := newMockAdapter(first, original, rate)
	a.now = func() time.Time { return dec }
	result, err := a.Evaluate(ctx, session, snap, "first")
	if err == nil || !strings.Contains(err.Error(), "mock liability write failed") || !strings.Contains(err.Error(), "durable global overrun latch persisted") || !errors.Is(err, errAIUsageEvidenceUnavailable) || strings.Contains(err.Error(), "mock settlement failed") || first.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected durable global overrun fallback with no proposal, got %v", err)
	}
	assertKnownOverrunLiability(t, original, "reserved", -1, 120, 0, 0)
	for _, name := range []string{"fail_receipt", "fail_pause", "fail_liability"} {
		if _, err := original.db.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	if err := closeOriginal(); err != nil {
		t.Fatal(err)
	}
	runKnownOverrunColdStartChild(t, path)
	db, _ := openKnownOverrunStore(t, path)
	var januaryRows int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil || januaryRows != 0 {
		t.Fatalf("cold-start rejection left a January budget row: rows=%d err=%v", januaryRows, err)
	}
}

const (
	knownOverrunChildMode = "GELT_TEST_KNOWN_OVERRUN_CHILD"
	knownOverrunChildDB   = "GELT_TEST_KNOWN_OVERRUN_DB"
)

func TestUnpersistedKnownOverrunColdStartChild(t *testing.T) {
	if os.Getenv(knownOverrunChildMode) != "run-fixed-b02-check" {
		return
	}
	path := os.Getenv(knownOverrunChildDB)
	if path == "" {
		t.Fatal("cold-start fixture database path is missing")
	}
	db, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatalf("cold child could not open synthetic budget store: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("cold child could not close synthetic budget store: %v", err)
		}
	}()
	jan := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	if err := db.reserveAIUsage(context.Background(), "january-check", 1, jan); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("cold January admission error=%v, want durable unresolved-overrun denial", err)
	}
	var reservationID string
	var reserved, actual int64
	if err := db.db.QueryRow(`SELECT reservation_id, reserved_microusd, actual_microusd FROM ai_budget_overrun_latches`).Scan(&reservationID, &reserved, &actual); err != nil {
		t.Fatalf("cold child could not recover durable overrun latch: %v", err)
	}
	if reservationID != "first" || reserved != 120 || actual != 121 {
		t.Fatalf("cold child found overrun latch=%s/%d/%d, want first/120/121", reservationID, reserved, actual)
	}
	var januaryRows int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil || januaryRows != 0 {
		t.Fatalf("cold-start rejection left a January budget row: rows=%d err=%v", januaryRows, err)
	}
}

func runKnownOverrunColdStartChild(t *testing.T, path string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("could not resolve test executable for cold recovery: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// #nosec G204 -- executable is this test binary and the test selector is fixed.
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestUnpersistedKnownOverrunColdStartChild$")
	cmd.Env = []string{
		knownOverrunChildMode + "=run-fixed-b02-check",
		knownOverrunChildDB + "=" + path,
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("cold recovery child exceeded its fixed timeout: %s", output)
	}
	if err != nil {
		t.Fatalf("cold recovery child rejected the expected durable fence: %v\n%s", err, output)
	}
}

func TestUnpersistedKnownOverrunLatchFailureWarnsRestart(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "all-fallback-writes-fail.db")
	db, _ := openKnownOverrunStore(t, path)
	for _, query := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
		"CREATE TRIGGER fail_liability BEFORE UPDATE ON main.ai_budget_reservations WHEN NEW.status = 'unknown' BEGIN SELECT RAISE(ABORT,'mock liability write failed'); END",
		"CREATE TRIGGER fail_latch BEFORE INSERT ON main.ai_budget_overrun_latches BEGIN SELECT RAISE(ABORT,'mock latch write failed'); END",
	} {
		if _, err := db.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	transport := budgetTestTransport(t, snapshot, at)
	transport.actual = 121
	adapter := newMockAdapter(transport, db, rate)
	adapter.now = func() time.Time { return at }
	result, err := adapter.Evaluate(ctx, session, snapshot, "first")
	if err == nil || !strings.Contains(err.Error(), "mock liability write failed") || !strings.Contains(err.Error(), "mock latch write failed") || !strings.Contains(err.Error(), "process restart cannot be guaranteed") || !errors.Is(err, errAIUsageEvidenceUnavailable) || transport.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected explicit process-local-only failure with no proposal, got %v", err)
	}
	assertKnownOverrunLiability(t, db, "reserved", -1, 120, 0, 0)
	if err := db.reserveAIUsage(ctx, "same-process-check", 1, at); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("local guard did not deny after every durable fallback failed: %v", err)
	}
}

func assertKnownOverrunLiability(t *testing.T, db *BudgetStore, status string, actual, held, spent, paused int64) {
	t.Helper()
	var gotStatus string
	var gotActual sql.NullInt64
	var gotHeld, gotSpent, gotPaused, receipts int64
	if err := db.db.QueryRow(`SELECT r.status, r.actual_microusd, b.reserved_microusd, b.spent_microusd, p.paused, (SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = 'first') FROM ai_budget_reservations r JOIN ai_monthly_budget b ON r.month = b.month CROSS JOIN ai_budget_admission_state p WHERE r.id = 'first'`).Scan(&gotStatus, &gotActual, &gotHeld, &gotSpent, &gotPaused, &receipts); err != nil {
		t.Fatal(err)
	}
	var actualValue int64 = -1
	if gotActual.Valid {
		actualValue = gotActual.Int64
	}
	if gotStatus != status || actualValue != actual || gotHeld != held || gotSpent != spent || gotPaused != paused || receipts != 0 {
		t.Fatalf("known-overrun liability status=%s actual=%d held=%d spent=%d paused=%d receipts=%d", gotStatus, actualValue, gotHeld, gotSpent, gotPaused, receipts)
	}
}

func openKnownOverrunStore(t *testing.T, path string) (*BudgetStore, func() error) {
	t.Helper()
	db, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatalf("open known-overrun test store: %v", err)
	}
	closed := false
	closeStore := func() error {
		if closed {
			return nil
		}
		closed = true
		return db.Close()
	}
	t.Cleanup(func() {
		if !closed {
			if err := closeStore(); err != nil {
				t.Errorf("close known-overrun test store: %v", err)
			}
		}
	})
	return db, closeStore
}
