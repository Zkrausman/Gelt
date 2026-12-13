package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func openBudgetStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := NewStore("file:" + path)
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
	s, err := NewStore("file:" + path)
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
	if err := s.ReserveAIUsage(context.Background(), "req-1", 10_000_000, now); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAIUsageUnknown(context.Background(), "req-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveAIUsage(context.Background(), "complete-1", 1_000_000, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAIUsage(context.Background(), AIUsageReceipt{ReservationID: "complete-1", SnapshotVersion: "fixture-v1", Model: "gpt-6-luna", Effort: "medium", LatencyMillis: 125, InputTokens: 100, OutputTokens: 20, CachedInputTokens: 10, ReasoningTokens: 5, BilledInputTokens: 90, BilledOutputTokens: 20, EstimatedMicroUSD: 500, ActualMicroUSD: 0}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	reopened, err := NewStore("file:" + path)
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
	if err := reopened.DB().QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, "req-1").Scan(&status, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 10_000_000 {
		t.Fatalf("unknown reservation lost: status=%s reserved=%d", status, reserved)
	}
	var model, effort, version string
	var latency, billedInput, billedOutput, estimate int64
	if err := reopened.DB().QueryRow(`SELECT model, effort, snapshot_version, latency_ms, billed_input_tokens, billed_output_tokens, estimated_microusd FROM ai_usage_receipts WHERE reservation_id = 'complete-1'`).Scan(&model, &effort, &version, &latency, &billedInput, &billedOutput, &estimate); err != nil {
		t.Fatal(err)
	}
	if model != "gpt-6-luna" || effort != "medium" || version != "fixture-v1" || latency != 125 || billedInput != 90 || billedOutput != 20 || estimate != 500 {
		t.Fatalf("persistent AI usage receipt mismatch: %s/%s %s latency=%d billed=%d/%d estimate=%d", model, effort, version, latency, billedInput, billedOutput, estimate)
	}
	for _, actual := range []int64{0, 2_000_000} {
		if err := reopened.ReconcileAIUsage(context.Background(), "req-1", actual, now.Add(time.Minute)); !errors.Is(err, ErrAIUsageEvidenceUnavailable) {
			t.Fatalf("unverified actual %d reconciliation error=%v, want evidence rejection", actual, err)
		}
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "complete-1", 1, now.Add(time.Minute)); !errors.Is(err, ErrAIReservation) {
		t.Fatalf("caller amount differing from persisted receipt was accepted: %v", err)
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "complete-1", 0, now.Add(time.Minute)); err != nil {
		t.Fatalf("persisted receipt actual should reconcile: %v", err)
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "complete-1", 0, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("same reconciliation should be idempotent: %v", err)
	}
	if err := reopened.ReserveAIUsage(context.Background(), "retry-1", 80_000_001, now); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("unresolved request hold should continue blocking admission: %v", err)
	}
	if err := reopened.ReserveAIUsage(context.Background(), "overrun-1", 1_000_000, now); err != nil {
		t.Fatal(err)
	}
	if err := reopened.RecordKnownAIUsageOverrun(context.Background(), "overrun-1", 1_000_000, 2_000_000); err != nil {
		t.Fatalf("persist known overrun evidence: %v", err)
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "overrun-1", 2_000_000, now.Add(3*time.Minute)); !errors.Is(err, ErrAIUsageOverrun) {
		t.Fatalf("over-reservation should be reported after truthful reconciliation: %v", err)
	}
}

func TestReconcileAIUsageRejectsUnverifiedUnknownUsage(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	if err := s.ReserveAIUsage(context.Background(), "lost-response", 500_000, now); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAIUsageUnknown(context.Background(), "lost-response"); err != nil {
		t.Fatal(err)
	}
	unverifiedReceipt := AIUsageReceipt{ReservationID: "lost-response", SnapshotVersion: "unverified", Model: "gpt-6-luna", Effort: "low"}
	if err := s.RecordAIUsage(context.Background(), unverifiedReceipt, now.Add(time.Second)); !errors.Is(err, ErrAIUsageEvidenceUnavailable) {
		t.Fatalf("unverified receipt after unknown outcome error=%v, want evidence rejection", err)
	}
	for _, actual := range []int64{0, 2} {
		if err := s.ReconcileAIUsage(context.Background(), "lost-response", actual, now.Add(time.Minute)); !errors.Is(err, ErrAIUsageEvidenceUnavailable) {
			t.Errorf("caller-supplied actual %d reconciliation error=%v, want evidence rejection", actual, err)
		}
	}
	var status string
	var actual sql.NullInt64
	var spent, reserved int64
	if err := s.DB().QueryRow(`SELECT r.status, r.actual_microusd, b.spent_microusd, b.reserved_microusd FROM ai_budget_reservations r JOIN ai_monthly_budget b ON r.month = b.month WHERE r.id = ?`, "lost-response").Scan(&status, &actual, &spent, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || actual.Valid || spent != 0 || reserved != 500_000 {
		t.Fatalf("unverified reconciliation changed ledger: status=%s actual=%v spent=%d reserved=%d", status, actual, spent, reserved)
	}
	if err := s.ReserveAIUsage(context.Background(), "near-cap", 89_600_000, now); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("unverified reconciliation released the retained hold: %v", err)
	}
}

func TestRecordAIUsageRejectsInconsistentBilledTokenCounts(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	if err := s.ReserveAIUsage(context.Background(), "receipt-1", 1_000_000, now); err != nil {
		t.Fatal(err)
	}
	receipt := AIUsageReceipt{
		ReservationID: "receipt-1", SnapshotVersion: "snapshot-v1", Model: "gpt-6-luna", Effort: "low",
		InputTokens: 100, CachedInputTokens: 10, BilledInputTokens: 0,
		OutputTokens: 20, BilledOutputTokens: 19,
	}
	if err := s.RecordAIUsage(context.Background(), receipt, now); err == nil {
		t.Fatal("inconsistent billed input/output token counts were persisted")
	}
	receipt.BilledInputTokens = 90
	receipt.BilledOutputTokens = 20
	if err := s.RecordAIUsage(context.Background(), receipt, now); err != nil {
		t.Fatalf("consistent billed token counts were rejected: %v", err)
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
		go func(i int, s *Store) {
			defer wg.Done()
			err := s.ReserveAIUsage(context.Background(), fmt.Sprintf("req-%02d", i), amount, time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
			if err == nil {
				mu.Lock()
				accepted++
				mu.Unlock()
			} else if !errors.Is(err, ErrAIBudgetExceeded) {
				t.Errorf("reservation %d failed unexpectedly: %v", i, err)
			}
		}(i, store)
	}
	wg.Wait()
	if accepted != 9 {
		t.Fatalf("accepted reservations=%d, want exactly 9 under fixed cap", accepted)
	}
	var reserved int64
	if err := a.DB().QueryRow(`SELECT reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if reserved != AIGrossMonthlyLimitMicroUSD {
		t.Fatalf("reserved=%d, want cap=%d", reserved, AIGrossMonthlyLimitMicroUSD)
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
			if err := a.ReserveAIUsage(context.Background(), "baseline", baseline, now); err != nil {
				t.Fatal(err)
			}
			if tc.markSpent {
				if err := a.RecordAIUsage(context.Background(), AIUsageReceipt{ReservationID: "baseline", SnapshotVersion: "synthetic-baseline", Model: "gpt-6-luna", Effort: "low", EstimatedMicroUSD: baseline, ActualMicroUSD: baseline}, now); err != nil {
					t.Fatalf("record synthetic baseline evidence: %v", err)
				}
				if err := a.ReconcileAIUsage(context.Background(), "baseline", baseline, now.Add(time.Second)); err != nil {
					t.Fatalf("reconcile baseline spend: %v", err)
				}
			}

			results := make(chan error, 2)
			var wg sync.WaitGroup
			for i, s := range []*Store{a, b} {
				wg.Add(1)
				go func(i int, s *Store) {
					defer wg.Done()
					results <- s.ReserveAIUsage(context.Background(), fmt.Sprintf("attempt-%d", i), attempt, now)
				}(i, s)
			}
			wg.Wait()
			close(results)
			accepted := 0
			for err := range results {
				if err == nil {
					accepted++
				} else if !errors.Is(err, ErrAIBudgetExceeded) {
					t.Fatalf("concurrent admission failed unexpectedly: %v", err)
				}
			}
			if accepted != 1 {
				t.Fatalf("accepted concurrent $0.50 attempts=%d, want 1", accepted)
			}
			var spent, reserved int64
			if err := a.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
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
	first, err := NewStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.ReserveAIUsage(context.Background(), "original-request", 89_250_000, now); err != nil {
		t.Fatal(err)
	}
	if err := first.MarkAIUsageUnknown(context.Background(), "original-request"); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openBudgetStore(t, path)
	var status string
	var reserved int64
	if err := restarted.DB().QueryRow(`SELECT status, reserved_microusd FROM ai_budget_reservations WHERE id = 'original-request'`).Scan(&status, &reserved); err != nil {
		t.Fatal(err)
	}
	if status != "unknown" || reserved != 89_250_000 {
		t.Fatalf("lost-response reservation after restart=%s/%d, want unknown/$89.25", status, reserved)
	}
	if err := restarted.ReserveAIUsage(context.Background(), "original-request", 500_000, now.Add(time.Second)); err == nil {
		t.Fatal("reusing an existing request ID implicitly retried or changed its reservation")
	}
	if err := restarted.ReserveAIUsage(context.Background(), "explicit-retry-1", 500_000, now.Add(time.Second)); err != nil {
		t.Fatalf("explicit retry did not reserve its own amount: %v", err)
	}
	if err := restarted.ReserveAIUsage(context.Background(), "explicit-retry-2", 500_000, now.Add(time.Second)); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("second explicit retry should be blocked by shared admission: %v", err)
	}
	var count int
	if err := restarted.DB().QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations WHERE month = '2026-12'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("persisted reservation count=%d, want original plus one explicit retry", count)
	}
}

func TestAIBudgetUsesUTCMonthAndRetriesReserveSeparately(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	localLastMinute := time.Date(2027, 1, 1, 0, 30, 0, 0, time.FixedZone("plus-one", 60*60))
	if err := s.ReserveAIUsage(context.Background(), "first", 3_000_000, localLastMinute); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveAIUsage(context.Background(), "retry", 3_000_000, localLastMinute); err != nil {
		t.Fatal(err)
	}
	var month string
	if err := s.DB().QueryRow(`SELECT month FROM ai_budget_reservations WHERE id = 'first'`).Scan(&month); err != nil {
		t.Fatal(err)
	}
	if month != "2026-12" {
		t.Fatalf("month=%s, want UTC month 2026-12", month)
	}
	if err := s.ReserveAIUsage(context.Background(), "next-month", AIGrossMonthlyLimitMicroUSD, localLastMinute.Add(2*time.Hour)); err != nil {
		t.Fatalf("new UTC month should have a fresh cap: %v", err)
	}
}

func TestAIBudgetOverrunBlocksFreshAndReopenedStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	first, err := NewStore("file:" + path)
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
	if err := first.ReserveAIUsage(context.Background(), "overrun-request", 1_000_000, now); err != nil {
		t.Fatalf("reserve synthetic $1: %v", err)
	}
	if err := first.RecordKnownAIUsageOverrun(context.Background(), "overrun-request", 1_000_000, 2_000_000); err != nil {
		t.Fatalf("persist synthetic overrun evidence: %v", err)
	}
	if err := first.ReconcileAIUsage(context.Background(), "overrun-request", 2_000_000, now.Add(time.Second)); !errors.Is(err, ErrAIUsageOverrun) {
		t.Fatalf("synthetic $2 settlement error=%v, want reservation overrun", err)
	}

	assertOverrunEvidence := func(s *Store, label string) {
		t.Helper()
		var status string
		var actual, spent, reserved int64
		if err := s.DB().QueryRow(`SELECT status, actual_microusd FROM ai_budget_reservations WHERE id = 'overrun-request'`).Scan(&status, &actual); err != nil {
			t.Errorf("%s read actual settlement: %v", label, err)
			return
		}
		if err := s.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&spent, &reserved); err != nil {
			t.Errorf("%s read monthly ledger: %v", label, err)
			return
		}
		if status != "reconciled" || actual != 2_000_000 || spent != 2_000_000 || reserved != 0 || spent >= AIGrossMonthlyLimitMicroUSD {
			t.Errorf("%s overrun evidence status=%s actual=%d spent=%d reserved=%d; want reconciled $2 actual/spend below cap", label, status, actual, spent, reserved)
		}
	}
	assertOverrunEvidence(first, "initial store")

	fresh, err := NewStore("file:" + path)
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
	if err := fresh.ReserveAIUsage(context.Background(), "fresh-admission", 1_000_000, now.Add(2*time.Second)); !errors.Is(err, ErrAIBudgetPaused) {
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

	reopened, err := NewStore("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened store: %v", err)
		}
	})
	if err := reopened.ReserveAIUsage(context.Background(), "reopened-admission", 1_000_000, now.Add(3*time.Second)); !errors.Is(err, ErrAIBudgetPaused) {
		t.Errorf("reopened store admission error=%v, want durable overrun pause", err)
	}
	assertOverrunEvidence(reopened, "reopened store")
}

func TestAIBudgetDuplicateReservationCannotInflateAcrossUTCRollover(t *testing.T) {
	s := openBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	local := time.FixedZone("plus-one", 60*60)
	december := time.Date(2026, 12, 31, 23, 59, 59, 0, local)
	january := time.Date(2027, 1, 1, 1, 0, 1, 0, local)
	if err := s.ReserveAIUsage(context.Background(), "same-request", 89_250_000, december); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveAIUsage(context.Background(), "same-request", AIGrossMonthlyLimitMicroUSD, january); err == nil {
		t.Fatal("duplicate request ID was accepted across the UTC month boundary")
	}
	var decemberReserved int64
	if err := s.DB().QueryRow(`SELECT reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&decemberReserved); err != nil {
		t.Fatal(err)
	}
	if decemberReserved != 89_250_000 {
		t.Fatalf("duplicate changed original month reservation to %d, want 89250000", decemberReserved)
	}
	var januaryRows int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		t.Fatal(err)
	}
	if januaryRows != 0 {
		t.Fatalf("duplicate left %d new-month budget rows, want none", januaryRows)
	}
	var reservations int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM ai_budget_reservations`).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if reservations != 1 {
		t.Fatalf("duplicate wrote %d reservation rows, want original only", reservations)
	}

	if err := s.ReserveAIUsage(context.Background(), "new-january-request", AIGrossMonthlyLimitMicroUSD, january); err != nil {
		t.Fatalf("duplicate inflated January's fresh cap: %v", err)
	}
	var januaryReserved int64
	if err := s.DB().QueryRow(`SELECT reserved_microusd FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryReserved); err != nil {
		t.Fatal(err)
	}
	if januaryReserved != AIGrossMonthlyLimitMicroUSD {
		t.Fatalf("January reserved=%d, want exactly the configured cap %d", januaryReserved, AIGrossMonthlyLimitMicroUSD)
	}
}

func TestAIBudgetOverrunPausePersistsAcrossUTCRolloverAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	december := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	january := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	first, err := NewStore("file:" + path)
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
	if err := first.ReserveAIUsage(context.Background(), "unknown-december", 3_000_000, december); err != nil {
		t.Fatalf("reserve unresolved December usage: %v", err)
	}
	if err := first.MarkAIUsageUnknown(context.Background(), "unknown-december"); err != nil {
		t.Fatalf("mark unresolved December usage: %v", err)
	}
	if err := first.ReserveAIUsage(context.Background(), "overrun-december", 1_000_000, december.Add(time.Second)); err != nil {
		t.Fatalf("reserve December overrun request: %v", err)
	}
	if err := first.RecordKnownAIUsageOverrun(context.Background(), "overrun-december", 1_000_000, 2_000_000); err != nil {
		t.Fatalf("persist December overrun evidence: %v", err)
	}
	if err := first.ReconcileAIUsage(context.Background(), "overrun-december", 2_000_000, january); !errors.Is(err, ErrAIUsageOverrun) {
		t.Fatalf("January settlement error=%v, want recorded overrun", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	firstOpen = false

	reopened := openBudgetStore(t, path)
	if err := reopened.ReserveAIUsage(context.Background(), "fresh-january-request", 1_000_000, january); !errors.Is(err, ErrAIBudgetPaused) {
		t.Fatalf("fresh January admission error=%v, want durable overrun pause", err)
	}
	var decemberSpent, decemberReserved int64
	if err := reopened.DB().QueryRow(`SELECT spent_microusd, reserved_microusd FROM ai_monthly_budget WHERE month = '2026-12'`).Scan(&decemberSpent, &decemberReserved); err != nil {
		t.Fatalf("read December ledger after reopen: %v", err)
	}
	if decemberSpent != 2_000_000 || decemberReserved != 3_000_000 {
		t.Fatalf("December spend/hold=%d/%d, want $2 charged and $3 unresolved", decemberSpent, decemberReserved)
	}
	var overrunMonth, overrunStatus string
	var actual int64
	if err := reopened.DB().QueryRow(`SELECT month, status, actual_microusd FROM ai_budget_reservations WHERE id = 'overrun-december'`).Scan(&overrunMonth, &overrunStatus, &actual); err != nil {
		t.Fatalf("read December overrun receipt: %v", err)
	}
	if overrunMonth != "2026-12" || overrunStatus != "reconciled" || actual != 2_000_000 {
		t.Fatalf("overrun receipt month/status/actual=%s/%s/%d, want 2026-12/reconciled/$2", overrunMonth, overrunStatus, actual)
	}
	var unknownMonth, unknownStatus string
	var unknownReserved int64
	if err := reopened.DB().QueryRow(`SELECT month, status, reserved_microusd FROM ai_budget_reservations WHERE id = 'unknown-december'`).Scan(&unknownMonth, &unknownStatus, &unknownReserved); err != nil {
		t.Fatalf("read unresolved December reservation: %v", err)
	}
	if unknownMonth != "2026-12" || unknownStatus != "unknown" || unknownReserved != 3_000_000 {
		t.Fatalf("unresolved hold month/status/amount=%s/%s/%d, want 2026-12/unknown/$3", unknownMonth, unknownStatus, unknownReserved)
	}
	var januaryRows int
	if err := reopened.DB().QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		t.Fatalf("count January ledger rows: %v", err)
	}
	if januaryRows != 0 {
		t.Fatalf("paused January admission left %d budget rows, want none", januaryRows)
	}
}
