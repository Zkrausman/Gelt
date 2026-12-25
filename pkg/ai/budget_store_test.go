//go:build legacy_parked

package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestBudgetStoreExportsOnlyClose(t *testing.T) {
	typeOf := reflect.TypeOf((*BudgetStore)(nil))
	if typeOf.NumMethod() != 1 || typeOf.Method(0).Name != "Close" {
		names := make([]string, typeOf.NumMethod())
		for i := range names {
			names[i] = typeOf.Method(i).Name
		}
		t.Fatalf("BudgetStore exported methods=%v, want only Close", names)
	}
}

func openBudgetStore(t *testing.T, path string) *BudgetStore {
	t.Helper()
	s, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return s
}

func TestAIBudgetPersistentUnknownRequiresEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.FixedZone("local", -5*60*60))
	s, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			if err := s.Close(); err != nil {
				t.Errorf("close initial store: %v", err)
			}
		}
	}()
	if err := s.reserveAIUsage(context.Background(), "req-1", 10_000_000, now); err != nil {
		t.Fatal(err)
	}
	if err := s.markAIUsageUnknown(context.Background(), "req-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	reopened, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened store: %v", err)
		}
	}()
	var status string
	var reserved int64
	if err := reopened.db.QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, "req-1").Scan(&status, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 10_000_000 {
		t.Fatalf("unknown reservation lost: status=%s reserved=%d", status, reserved)
	}
	for _, actual := range []int64{0, 2_000_000} {
		if err := reopened.reconcileAIUsage(context.Background(), "req-1", actual, now.Add(time.Minute)); !errors.Is(err, errAIUsageEvidenceUnavailable) {
			t.Fatalf("unverified actual %d reconciliation error=%v, want evidence rejection", actual, err)
		}
	}
	if err := reopened.reserveAIUsage(context.Background(), "retry-1", 80_000_001, now); !errors.Is(err, errAIBudgetExceeded) {
		t.Fatalf("unresolved request hold should continue blocking admission: %v", err)
	}
	if err := reopened.reserveAIUsage(context.Background(), "overrun-1", 1_000_000, now); err != nil {
		t.Fatal(err)
	}
	if err := reopened.recordKnownAIUsageOverrun(context.Background(), "overrun-1", 1_000_000, 2_000_000); err != nil {
		t.Fatalf("persist known overrun evidence: %v", err)
	}
	if err := reopened.reconcileAIUsage(context.Background(), "overrun-1", 2_000_000, now.Add(3*time.Minute)); !errors.Is(err, errAIUsageOverrun) {
		t.Fatalf("over-reservation should be reported after truthful reconciliation: %v", err)
	}
}

func TestReconcileAIUsageRejectsUnverifiedUnknownUsage(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	if err := s.reserveAIUsage(context.Background(), "lost-response", 500_000, now); err != nil {
		t.Fatal(err)
	}
	if err := s.reconcileAIUsage(context.Background(), "lost-response", 0, now.Add(time.Second)); !errors.Is(err, errAIUsageEvidenceUnavailable) {
		t.Fatalf("uncompleted reservation accepted fabricated zero usage: %v", err)
	}
	if err := s.markAIUsageUnknown(context.Background(), "lost-response"); err != nil {
		t.Fatal(err)
	}
	for _, actual := range []int64{0, 2} {
		if err := s.reconcileAIUsage(context.Background(), "lost-response", actual, now.Add(time.Minute)); !errors.Is(err, errAIUsageEvidenceUnavailable) {
			t.Errorf("caller-supplied actual %d reconciliation error=%v, want evidence rejection", actual, err)
		}
	}
	var status string
	var actual sql.NullInt64
	var spent, reserved int64
	if err := s.db.QueryRow(`SELECT r.status, r.actual_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON r.month = b.month WHERE r.id = ?`, "lost-response").Scan(&status, &actual, &spent, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || actual.Valid || spent != 0 || reserved != 500_000 {
		t.Fatalf("unverified reconciliation changed ledger: status=%s actual=%v spent=%d reserved=%d", status, actual, spent, reserved)
	}
	if err := s.reserveAIUsage(context.Background(), "near-cap", 89_600_000, now); !errors.Is(err, errAIBudgetExceeded) {
		t.Fatalf("unverified reconciliation released the retained hold: %v", err)
	}
}

func TestAIBudgetAtomicAcrossStoreInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	a := openBudgetStore(t, path)
	b := openBudgetStore(t, path)
	const workers = 18
	const amount = 10_000_000
	var accepted int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		store := a
		if i%2 == 1 {
			store = b
		}
		wg.Add(1)
		go func(i int, s *BudgetStore) {
			defer wg.Done()
			err := s.reserveAIUsage(context.Background(), fmt.Sprintf("req-%02d", i), amount, time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
			if err == nil {
				mu.Lock()
				accepted++
				mu.Unlock()
			} else if !errors.Is(err, errAIBudgetExceeded) {
				t.Errorf("reservation %d failed unexpectedly: %v", i, err)
			}
		}(i, store)
	}
	wg.Wait()
	if accepted != 9 {
		t.Fatalf("accepted reservations=%d, want exactly 9 under fixed cap", accepted)
	}
	var reserved int64
	if err := a.db.QueryRow(`SELECT reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if reserved != aiGrossMonthlyLimitMicroUSD {
		t.Fatalf("reserved=%d, want cap=%d", reserved, aiGrossMonthlyLimitMicroUSD)
	}
}

func TestAIBudgetNearCapConcurrentAdmissionsRespectSpentAndReserved(t *testing.T) {
	const baseline = int64(89_250_000)
	const attempt = int64(500_000)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		markSpent bool
		wantSpent int64
		wantHeld  int64
	}{
		{name: "reserved", wantSpent: 0, wantHeld: baseline + attempt},
		{name: "spent", markSpent: true, wantSpent: baseline, wantHeld: attempt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "budget.db")
			a := openBudgetStore(t, path)
			b := openBudgetStore(t, path)
			if err := a.reserveAIUsage(context.Background(), "baseline", baseline, now); err != nil {
				t.Fatal(err)
			}
			if tc.markSpent {
				month := now.UTC().Format("2006-01")
				result, err := a.db.Exec(`UPDATE ai_monthly_budget SET reserved_microusd = reserved_microusd - ?, spent_microusd = spent_microusd + ? WHERE month = ? AND reserved_microusd >= ?`, baseline, baseline, month, baseline)
				if err != nil {
					t.Fatalf("seed synthetic baseline budget: %v", err)
				}
				rows, err := result.RowsAffected()
				if err != nil || rows != 1 {
					t.Fatalf("seed baseline monthly row count=%d err=%v", rows, err)
				}
				result, err = a.db.Exec(`UPDATE ai_budget_reservations SET status = 'reconciled', actual_microusd = ?, reconciled_at = ? WHERE id = 'baseline' AND status = 'reserved'`, baseline, now.Add(time.Second).UTC().Format(time.RFC3339Nano))
				if err != nil {
					t.Fatalf("seed synthetic baseline reservation: %v", err)
				}
				rows, err = result.RowsAffected()
				if err != nil || rows != 1 {
					t.Fatalf("seed baseline reservation row count=%d err=%v", rows, err)
				}
			}

			results := make(chan error, 2)
			var wg sync.WaitGroup
			for i, s := range []*BudgetStore{a, b} {
				wg.Add(1)
				go func(i int, s *BudgetStore) {
					defer wg.Done()
					results <- s.reserveAIUsage(context.Background(), fmt.Sprintf("attempt-%d", i), attempt, now)
				}(i, s)
			}
			wg.Wait()
			close(results)
			accepted := 0
			for err := range results {
				if err == nil {
					accepted++
				} else if !errors.Is(err, errAIBudgetExceeded) {
					t.Fatalf("concurrent admission failed unexpectedly: %v", err)
				}
			}
			if accepted != 1 {
				t.Fatalf("accepted concurrent $0.50 attempts=%d, want 1", accepted)
			}
			var spent, reserved int64
			if err := a.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
				t.Fatal(err)
			}
			if spent != tc.wantSpent || reserved != tc.wantHeld || spent+reserved != 89_750_000 {
				t.Fatalf("spent/reserved=%d/%d, want %d/%d and $89.75 total", spent, reserved, tc.wantSpent, tc.wantHeld)
			}
		})
	}
}

func TestAIBudgetLostResponseRestartRetainsReservationAndRetryIsSeparate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	first, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.reserveAIUsage(context.Background(), "original-request", 89_250_000, now); err != nil {
		t.Fatal(err)
	}
	if err := first.markAIUsageUnknown(context.Background(), "original-request"); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openBudgetStore(t, path)
	var status string
	var reserved int64
	if err := restarted.db.QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = 'original-request'`).Scan(&status, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 89_250_000 {
		t.Fatalf("lost-response reservation after restart=%s/%d, want unknown/$89.25", status, reserved)
	}
	if err := restarted.reserveAIUsage(context.Background(), "original-request", 500_000, now.Add(time.Second)); err == nil {
		t.Fatal("reusing an existing request ID implicitly retried or changed its reservation")
	}
	if err := restarted.reserveAIUsage(context.Background(), "explicit-retry-1", 500_000, now.Add(time.Second)); err != nil {
		t.Fatalf("explicit retry did not reserve its own amount: %v", err)
	}
	if err := restarted.reserveAIUsage(context.Background(), "explicit-retry-2", 500_000, now.Add(time.Second)); !errors.Is(err, errAIBudgetExceeded) {
		t.Fatalf("second explicit retry should be blocked by shared admission: %v", err)
	}
	var count int
	if err := restarted.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE month = '2026-12'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("persisted reservation count=%d, want original plus one explicit retry", count)
	}
}

func TestAIBudgetUsesUTCMonthAndRetriesReserveSeparately(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	localLastMinute := time.Date(2027, 1, 1, 0, 30, 0, 0, time.FixedZone("plus-one", 60*60))
	if err := s.reserveAIUsage(context.Background(), "first", 3_000_000, localLastMinute); err != nil {
		t.Fatal(err)
	}
	if err := s.reserveAIUsage(context.Background(), "retry", 3_000_000, localLastMinute); err != nil {
		t.Fatal(err)
	}
	var month string
	if err := s.db.QueryRow(`SELECT month FROM ai_budget_reservations WHERE id = 'first'`).Scan(&month); err != nil {
		t.Fatal(err)
	}
	if month != "2026-12" {
		t.Fatalf("month=%s, want UTC month 2026-12", month)
	}
	for _, id := range []string{"first", "retry"} {
		settleAIBudgetReservation(t, s, id, 3_000_000, localLastMinute)
	}
	if err := s.reserveAIUsage(context.Background(), "next-month", aiGrossMonthlyLimitMicroUSD, localLastMinute.Add(2*time.Hour)); err != nil {
		t.Fatalf("new UTC month should have a fresh cap: %v", err)
	}
}

func TestAIBudgetOverrunBlocksFreshAndReopenedStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	first, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	firstOpen := true
	t.Cleanup(func() {
		if firstOpen {
			if err := first.Close(); err != nil {
				t.Errorf("close initial store: %v", err)
			}
		}
	})
	if err := first.reserveAIUsage(context.Background(), "overrun-request", 1_000_000, now); err != nil {
		t.Fatalf("reserve synthetic $1: %v", err)
	}
	if err := first.recordKnownAIUsageOverrun(context.Background(), "overrun-request", 1_000_000, 2_000_000); err != nil {
		t.Fatalf("persist synthetic overrun evidence: %v", err)
	}
	if err := first.reconcileAIUsage(context.Background(), "overrun-request", 2_000_000, now.Add(time.Second)); !errors.Is(err, errAIUsageOverrun) {
		t.Fatalf("synthetic $2 settlement error=%v, want reservation overrun", err)
	}

	assertOverrunEvidence := func(s *BudgetStore, label string) {
		t.Helper()
		var status string
		var actual, spent, reserved int64
		if err := s.db.QueryRow(`SELECT status, actual_microusd FROM ai_budget_reservations WHERE id = 'overrun-request'`).Scan(&status, &actual); err != nil {
			t.Errorf("%s read actual settlement: %v", label, err)
			return
		}
		if err := s.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
			t.Errorf("%s read monthly ledger: %v", label, err)
			return
		}
		if status != "reconciled" || actual != 2_000_000 || spent != 2_000_000 || reserved != 0 || spent >= aiGrossMonthlyLimitMicroUSD {
			t.Errorf("%s overrun evidence status=%s actual=%d spent=%d reserved=%d; want reconciled $2 actual/spend below cap", label, status, actual, spent, reserved)
		}
	}
	assertOverrunEvidence(first, "initial store")

	fresh, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	freshOpen := true
	t.Cleanup(func() {
		if freshOpen {
			if err := fresh.Close(); err != nil {
				t.Errorf("close fresh store: %v", err)
			}
		}
	})
	if err := fresh.reserveAIUsage(context.Background(), "fresh-admission", 1_000_000, now.Add(2*time.Second)); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("fresh store admission error=%v, want durable overrun pause", err)
	}
	assertOverrunEvidence(fresh, "fresh store")
	if err := fresh.Close(); err != nil {
		t.Fatal(err)
	}
	freshOpen = false
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	firstOpen = false

	reopened, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened store: %v", err)
		}
	})
	if err := reopened.reserveAIUsage(context.Background(), "reopened-admission", 1_000_000, now.Add(3*time.Second)); !errors.Is(err, errAIBudgetPaused) {
		t.Errorf("reopened store admission error=%v, want durable overrun pause", err)
	}
	assertOverrunEvidence(reopened, "reopened store")
}

func TestAIBudgetDuplicateReservationCannotInflateAcrossUTCRollover(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	local := time.FixedZone("plus-one", 60*60)
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, local)
	january := time.Date(2027, 1, 1, 1, 0, 1, 0, local)
	if err := s.reserveAIUsage(context.Background(), "same-request", 89_250_000, december); err != nil {
		t.Fatal(err)
	}
	if err := s.reserveAIUsage(context.Background(), "same-request", aiGrossMonthlyLimitMicroUSD, january); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("January admission with a prior-month reserved row=%v, want quarantine", err)
	}
	var decemberReserved int64
	if err := s.db.QueryRow(`SELECT reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&decemberReserved); err != nil {
		t.Fatal(err)
	}
	if decemberReserved != 89_250_000 {
		t.Fatalf("duplicate changed original month reservation to %d, want 89250000", decemberReserved)
	}
	var januaryRows int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		t.Fatal(err)
	}
	if januaryRows != 0 {
		t.Fatalf("duplicate left %d new-month budget rows, want none", januaryRows)
	}
	var reservations int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations`).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if reservations != 1 {
		t.Fatalf("duplicate wrote %d reservation rows, want original only", reservations)
	}

	settleAIBudgetReservation(t, s, "same-request", 89_250_000, december)
	if err := s.reserveAIUsage(context.Background(), "same-request", aiGrossMonthlyLimitMicroUSD, january); err == nil {
		t.Fatal("duplicate request ID was accepted after December settlement")
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		t.Fatalf("count January rows after duplicate rejection: %v", err)
	}
	if januaryRows != 0 {
		t.Fatalf("duplicate after December settlement left %d January rows, want none", januaryRows)
	}

	if err := s.reserveAIUsage(context.Background(), "new-january-request", aiGrossMonthlyLimitMicroUSD, january); err != nil {
		t.Fatalf("duplicate inflated January's fresh cap: %v", err)
	}
	var januaryReserved int64
	if err := s.db.QueryRow(`SELECT reserved_microusd FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryReserved); err != nil {
		t.Fatal(err)
	}
	if januaryReserved != aiGrossMonthlyLimitMicroUSD {
		t.Fatalf("January reserved=%d, want exactly the configured cap %d", januaryReserved, aiGrossMonthlyLimitMicroUSD)
	}
}

func TestAIBudgetOverrunPausePersistsAcrossUTCRolloverAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	december := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	first, err := NewBudgetStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	firstOpen := true
	t.Cleanup(func() {
		if firstOpen {
			if err := first.Close(); err != nil {
				t.Errorf("close initial store: %v", err)
			}
		}
	})
	if err := first.reserveAIUsage(context.Background(), "unknown-december", 3_000_000, december); err != nil {
		t.Fatalf("reserve unresolved December usage: %v", err)
	}
	if err := first.markAIUsageUnknown(context.Background(), "unknown-december"); err != nil {
		t.Fatalf("mark unresolved December usage: %v", err)
	}
	if err := first.reserveAIUsage(context.Background(), "overrun-december", 1_000_000, december.Add(time.Second)); err != nil {
		t.Fatalf("reserve December overrun request: %v", err)
	}
	if err := first.recordKnownAIUsageOverrun(context.Background(), "overrun-december", 1_000_000, 2_000_000); err != nil {
		t.Fatalf("persist December overrun evidence: %v", err)
	}
	if err := first.reconcileAIUsage(context.Background(), "overrun-december", 2_000_000, january); !errors.Is(err, errAIUsageOverrun) {
		t.Fatalf("January settlement error=%v, want recorded overrun", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	firstOpen = false

	reopened := openBudgetStore(t, path)
	if err := reopened.reserveAIUsage(context.Background(), "fresh-january-request", 1_000_000, january); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("fresh January admission error=%v, want durable overrun pause", err)
	}
	var decemberSpent, decemberReserved int64
	if err := reopened.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&decemberSpent, &decemberReserved); err != nil {
		t.Fatalf("read December ledger after reopen: %v", err)
	}
	if decemberSpent != 2_000_000 || decemberReserved != 3_000_000 {
		t.Fatalf("December spend/hold=%d/%d, want $2 charged and $3 unresolved", decemberSpent, decemberReserved)
	}
	var overrunMonth, overrunStatus string
	var actual int64
	if err := reopened.db.QueryRow(`SELECT month, status, actual_microusd FROM ai_budget_reservations WHERE id = 'overrun-december'`).Scan(&overrunMonth, &overrunStatus, &actual); err != nil {
		t.Fatalf("read December overrun receipt: %v", err)
	}
	if overrunMonth != "2026-12" || overrunStatus != "reconciled" || actual != 2_000_000 {
		t.Fatalf("overrun receipt month/status/actual=%s/%s/%d, want 2026-12/reconciled/$2", overrunMonth, overrunStatus, actual)
	}
	var unknownMonth, unknownStatus string
	var unknownReserved int64
	if err := reopened.db.QueryRow(`SELECT month, status, reserved_microusd FROM ai_budget_reservations WHERE id = 'unknown-december'`).Scan(&unknownMonth, &unknownStatus, &unknownReserved); err != nil {
		t.Fatalf("read unresolved December reservation: %v", err)
	}
	if unknownMonth != "2026-12" || unknownStatus != "unknown" || unknownReserved != 3_000_000 {
		t.Fatalf("unresolved hold month/status/amount=%s/%s/%d, want 2026-12/unknown/$3", unknownMonth, unknownStatus, unknownReserved)
	}
	var januaryRows int
	if err := reopened.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		t.Fatalf("count January ledger rows: %v", err)
	}
	if januaryRows != 0 {
		t.Fatalf("paused January admission left %d budget rows, want none", januaryRows)
	}
}

func seedSettledAIBudgetAmount(t *testing.T, store *BudgetStore, id string, amount int64, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := store.reserveAIUsage(ctx, id, amount, at); err != nil {
		t.Fatalf("reserve synthetic settled baseline: %v", err)
	}
	settleAIBudgetReservation(t, store, id, amount, at)
}

func settleAIBudgetReservation(t *testing.T, store *BudgetStore, id string, amount int64, at time.Time) {
	t.Helper()
	ctx := context.Background()
	receipt := aiUsageReceipt{
		ReservationID: id, SnapshotVersion: "synthetic-settled-budget-seed-v1",
		Model: "gpt-6.1-terra", Effort: "high", InputTokens: amount,
		BilledInputTokens: amount, EstimatedMicroUSD: amount,
	}
	if err := store.recordValidatedAIUsage(ctx, receipt, amount, at); err != nil {
		t.Fatalf("persist synthetic settled baseline usage: %v", err)
	}
	if err := store.reconcileAIUsage(ctx, id, amount, at); err != nil {
		t.Fatalf("settle synthetic baseline: %v", err)
	}
}

func TestAIBudgetAggregateAdmissionAtExactCapAndOneMicroOver(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	if aiGrossMonthlyLimitMicroUSD != 90_000_000 {
		t.Fatalf("local gross monthly cap=%d micro-USD, want fixed 90,000,000", aiGrossMonthlyLimitMicroUSD)
	}
	for _, tc := range []struct {
		name          string
		spent         int64
		priorHeld     int64
		wantAdmission bool
		wantHeld      int64
	}{
		{name: "exact fit", spent: 89_999_880, wantAdmission: true, wantHeld: 120},
		{name: "one micro over", spent: 89_999_881, wantAdmission: false, wantHeld: 0},
		{name: "one micro over with existing hold", spent: 89_999_880, priorHeld: 1, wantAdmission: false, wantHeld: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openAIBudgetStoreWithSafeURI(t, filepath.Join(t.TempDir(), "budget.db"), "rwc")
			seedSettledAIBudgetAmount(t, store, "settled-baseline", tc.spent, at)
			if tc.priorHeld > 0 {
				if err := store.reserveAIUsage(context.Background(), "prior-held", tc.priorHeld, at); err != nil {
					t.Fatalf("seed synthetic outstanding hold: %v", err)
				}
			}
			err := store.reserveAIUsage(context.Background(), "aggregate-attempt", 120, at)
			if tc.wantAdmission && err != nil {
				t.Fatalf("exact aggregate fit was denied: %v", err)
			}
			if !tc.wantAdmission && (!errors.Is(err, errAIBudgetExceeded) || errors.Is(err, errAIBudgetPaused)) {
				t.Fatalf("one-micro aggregate excess error=%v, want cap rejection", err)
			}
			var spent, reserved int64
			if err := store.db.QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
				t.Fatal(err)
			}
			if spent != tc.spent || reserved != tc.wantHeld {
				t.Fatalf("aggregate spend/hold=%d/%d, want %d/%d", spent, reserved, tc.spent, tc.wantHeld)
			}
			var attemptRows, reservationRows int
			if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE id = 'aggregate-attempt'`).Scan(&attemptRows); err != nil {
				t.Fatal(err)
			}
			if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations`).Scan(&reservationRows); err != nil {
				t.Fatal(err)
			}
			wantAttemptRows, wantReservations := 0, 1
			if tc.priorHeld > 0 {
				wantReservations++
			}
			if tc.wantAdmission {
				wantAttemptRows, wantReservations = 1, 2
			}
			if attemptRows != wantAttemptRows || reservationRows != wantReservations {
				t.Fatalf("attempt/total reservation rows=%d/%d, want %d/%d", attemptRows, reservationRows, wantAttemptRows, wantReservations)
			}
		})
	}
}

// testUnquantifiedReservationIdentity runs from the selected boundary smoke
// test so the strict isolated source lists keep exercising these store cases.
func testUnquantifiedReservationIdentity(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	store, _, _, path := newUnquantifiedFixtureStore(t)
	if err := store.reserveAIUsage(ctx, "identity-idempotent", 101, december); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.recordUnquantifiedAIUsage(ctx, "identity-idempotent", 101, aiUnquantifiedReasonCost); err != nil {
			t.Fatalf("same reservation identity should be idempotent: %v", err)
		}
	}
	assertUnquantifiedReservation(t, store, "identity-idempotent", december, 1, aiUnquantifiedReasonCost)
	var latchCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = 'identity-idempotent'`).Scan(&latchCount); err != nil || latchCount != 1 {
		t.Fatalf("idempotent identity produced %d latch rows: %v", latchCount, err)
	}
	otherStore, _ := openKnownOverrunStore(t, path)
	if err := otherStore.reserveAIUsage(ctx, "admission-after-latch", 1, december.Add(time.Minute)); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("second store admission after committed latch=%v, want durable pause", err)
	}
	var rejectedRows int
	if err := otherStore.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE id = 'admission-after-latch'`).Scan(&rejectedRows); err != nil || rejectedRows != 0 {
		t.Fatalf("second store wrote %d reservations after committed latch: %v", rejectedRows, err)
	}

	wrongAmountStore, _, _, _ := newUnquantifiedFixtureStore(t)
	if err := wrongAmountStore.reserveAIUsage(ctx, "identity-amount-conflict", 101, december); err != nil {
		t.Fatal(err)
	}
	if err := wrongAmountStore.recordUnquantifiedAIUsage(ctx, "identity-amount-conflict", 102, aiUnquantifiedReasonCost); !errors.Is(err, errAIReservation) {
		t.Fatalf("conflicting reserved amount error=%v, want reservation identity rejection", err)
	}
	var amountStatus string
	var amountActual sql.NullInt64
	var amountReserved, amountHeld, amountSpent, amountPaused, amountLatches int64
	if err := wrongAmountStore.db.QueryRow(`SELECT r.status, r.actual_microusd, r.reserved_microusd, b.reserved_microusd, b.spent_microusd, s.paused,
		(SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = r.id)
		FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month
		CROSS JOIN ai_budget_admission_state s WHERE r.id = ?`, "identity-amount-conflict").Scan(&amountStatus, &amountActual, &amountReserved, &amountHeld, &amountSpent, &amountPaused, &amountLatches); err != nil {
		t.Fatal(err)
	}
	if amountStatus != "reserved" || amountActual.Valid || amountReserved != 101 || amountHeld != 101 || amountSpent != 0 || amountPaused != 1 || amountLatches != 0 {
		t.Fatalf("amount conflict changed status/actual/reserved/held/spent/paused/latches=%s/%v/%d/%d/%d/%d/%d", amountStatus, amountActual, amountReserved, amountHeld, amountSpent, amountPaused, amountLatches)
	}

	conflictingReasonStore, _, _, _ := newUnquantifiedFixtureStore(t)
	if err := conflictingReasonStore.reserveAIUsage(ctx, "identity-reason-conflict", 101, december); err != nil {
		t.Fatal(err)
	}
	if err := conflictingReasonStore.recordUnquantifiedAIUsage(ctx, "identity-reason-conflict", 101, aiUnquantifiedReasonCost); err != nil {
		t.Fatal(err)
	}
	if _, err := conflictingReasonStore.db.Exec(`UPDATE ai_budget_unquantified_latches SET reason = ? WHERE reservation_id = ?`, aiUnquantifiedReasonUsageCount, "identity-reason-conflict"); err != nil {
		t.Fatal(err)
	}
	if err := conflictingReasonStore.recordUnquantifiedAIUsage(ctx, "identity-reason-conflict", 101, aiUnquantifiedReasonCost); !errors.Is(err, errAIReservation) {
		t.Fatalf("conflicting persisted reason error=%v, want reservation identity rejection", err)
	}
	assertPersistedUnquantifiedIdentityConflict(t, conflictingReasonStore, "identity-reason-conflict", "2026-12", aiUnquantifiedReasonUsageCount)

	conflictingMonthStore, _, _, _ := newUnquantifiedFixtureStore(t)
	if err := conflictingMonthStore.reserveAIUsage(ctx, "identity-month-conflict", 101, december); err != nil {
		t.Fatal(err)
	}
	if err := conflictingMonthStore.recordUnquantifiedAIUsage(ctx, "identity-month-conflict", 101, aiUnquantifiedReasonCost); err != nil {
		t.Fatal(err)
	}
	if _, err := conflictingMonthStore.db.Exec(`UPDATE ai_budget_unquantified_latches SET month = '2027-01' WHERE reservation_id = ?`, "identity-month-conflict"); err != nil {
		t.Fatal(err)
	}
	if err := conflictingMonthStore.recordUnquantifiedAIUsage(ctx, "identity-month-conflict", 101, aiUnquantifiedReasonCost); !errors.Is(err, errAIReservation) {
		t.Fatalf("conflicting persisted month error=%v, want reservation identity rejection", err)
	}
	assertPersistedUnquantifiedIdentityConflict(t, conflictingMonthStore, "identity-month-conflict", "2027-01", aiUnquantifiedReasonCost)
}

func assertPersistedUnquantifiedIdentityConflict(t *testing.T, store *BudgetStore, id, wantMonth, wantReason string) {
	t.Helper()
	var month, reason, status string
	var reserved, reservationReserved int64
	var latchCount, paused int
	if err := store.db.QueryRow(`SELECT month, reason, reserved_microusd FROM ai_budget_unquantified_latches WHERE reservation_id = ?`, id).Scan(&month, &reason, &reserved); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, id).Scan(&status, &reservationReserved); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_unquantified_latches WHERE reservation_id = ?`, id).Scan(&latchCount); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
		t.Fatal(err)
	}
	if month != wantMonth || reason != wantReason || reserved != 101 || status != "unknown" || reservationReserved != 101 || latchCount != 1 || paused != 1 {
		t.Fatalf("conflicting identity persisted month/reason/latch-reserved/status/reservation-reserved/count/paused=%s/%s/%d/%s/%d/%d/%d", month, reason, reserved, status, reservationReserved, latchCount, paused)
	}
}
