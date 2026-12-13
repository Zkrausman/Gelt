package ai

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/store"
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
		if _, err := aiTestDB(t, original).Exec(q); err != nil {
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
	a := NewMockAdapter(first, original, rate)
	a.now = func() time.Time { return dec }
	result, err := a.Evaluate(ctx, session, snap, "first")
	if err == nil || !strings.Contains(err.Error(), "mock receipt failed") || !strings.Contains(err.Error(), "mock settlement failed") || errors.Is(err, store.ErrAIUsageOverrun) || first.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected failed receipt and rolled-back settlement, got %v", err)
	}
	if err := original.ReserveAIUsage(ctx, "december-check", 1, dec); !errors.Is(err, store.ErrAIBudgetPaused) {
		t.Error("new December reservation admitted during unresolved known overrun")
	}
	assertKnownOverrunLiability(t, original, "unknown", 121, 120, 0, 0)
	if err := closeOriginal(); err != nil {
		t.Fatal(err)
	}
	// Remove the persisted fault fixtures before reopening. Do not supply the lost amount.
	for _, name := range []string{"fail_receipt", "fail_pause"} {
		if _, err := aiTestDB(t, original).Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	db, _ := openKnownOverrunStore(t, path)
	fresh := graderSnapshot(jan)
	next := budgetTestTransport(t, fresh, jan)
	b := NewMockAdapter(next, db, rate)
	b.now = func() time.Time { return jan }
	if _, err := b.Evaluate(ctx, session, fresh, "january-check"); !errors.Is(err, store.ErrAIBudgetPaused) || next.calls.Load() != 0 {
		t.Errorf("expected January admission to stop before mock transport, calls=%d err=%v", next.calls.Load(), err)
	}
	assertKnownOverrunLiability(t, db, "unknown", 121, 120, 0, 0)
	if err := db.ReconcileAIUsage(ctx, "first", 121, jan); !errors.Is(err, store.ErrAIUsageOverrun) {
		t.Fatalf("explicit settlement did not record the known overrun: %v", err)
	}
	assertKnownOverrunLiability(t, db, "reconciled", 121, 0, 121, 1)
}

// If the liability marker also cannot be written, the shared process-local latch
// blocks new Store handles, while the error says that persistence across a process
// restart could not be guaranteed.
func TestUnpersistedKnownOverrunBlocksReopenedStoreInProcess(t *testing.T) {
	ctx := context.Background()
	dec := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	jan := dec.Add(2 * time.Second)
	path := filepath.Join(t.TempDir(), "triple-failure.db")
	original, closeOriginal := openKnownOverrunStore(t, path)
	for _, q := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
		"CREATE TRIGGER fail_liability BEFORE UPDATE ON main.ai_budget_reservations WHEN NEW.status = 'unknown' BEGIN SELECT RAISE(ABORT,'mock liability write failed'); END",
	} {
		if _, err := aiTestDB(t, original).Exec(q); err != nil {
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
	a := NewMockAdapter(first, original, rate)
	a.now = func() time.Time { return dec }
	result, err := a.Evaluate(ctx, session, snap, "first")
	if err == nil || !strings.Contains(err.Error(), "mock liability write failed") || !strings.Contains(err.Error(), "process restart cannot be guaranteed") || !errors.Is(err, store.ErrAIUsageEvidenceUnavailable) || strings.Contains(err.Error(), "mock settlement failed") || first.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected explicit nondurable fallback warning with no proposal, got %v", err)
	}
	assertKnownOverrunLiability(t, original, "reserved", -1, 120, 0, 0)
	if err := closeOriginal(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fail_receipt", "fail_pause", "fail_liability"} {
		if _, err := aiTestDB(t, original).Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	db, _ := openKnownOverrunStore(t, path)
	if err := db.ReserveAIUsage(ctx, "january-check", 1, jan); !errors.Is(err, store.ErrAIBudgetPaused) {
		t.Fatalf("same-process reopened store did not honor its local pause: %v", err)
	}
	var januaryRows int
	if err := aiTestDB(t, db).QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil || januaryRows != 0 {
		t.Fatalf("blocked January reservation left a budget row: rows=%d err=%v", januaryRows, err)
	}
}

func assertKnownOverrunLiability(t *testing.T, db *store.Store, status string, actual, held, spent, paused int64) {
	t.Helper()
	var gotStatus string
	var gotActual sql.NullInt64
	var gotHeld, gotSpent, gotPaused, receipts int64
	if err := aiTestDB(t, db).QueryRow(`SELECT r.status, r.actual_microusd, b.reserved_microusd, b.spent_microusd, p.paused, (SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = 'first') FROM ai_budget_reservations r JOIN ai_monthly_budget b ON r.month = b.month CROSS JOIN ai_budget_admission_state p WHERE r.id = 'first'`).Scan(&gotStatus, &gotActual, &gotHeld, &gotSpent, &gotPaused, &receipts); err != nil {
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

func openKnownOverrunStore(t *testing.T, path string) (*store.Store, func() error) {
	t.Helper()
	db, err := store.NewStore("file:" + path)
	if err != nil {
		t.Fatalf("open known-overrun test store: %v", err)
	}
	registerAIBudgetInspector(t, db, path)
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
