package store

import (
	"context"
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

func TestAIBudgetPersistentUnknownAndReconcile(t *testing.T) {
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
	if err := s.RecordAIUsage(context.Background(), AIUsageReceipt{ReservationID: "complete-1", SnapshotVersion: "fixture-v1", Model: "gpt-6-luna", Effort: "medium", LatencyMillis: 125, InputTokens: 100, OutputTokens: 20, CachedInputTokens: 10, ReasoningTokens: 5, BilledInputTokens: 90, BilledOutputTokens: 20, EstimatedMicroUSD: 500}, now); err != nil {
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
	if err := reopened.ReserveAIUsage(context.Background(), "retry-1", 80_000_001, now); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("expected retained reservation to block admission, got %v", err)
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "req-1", 2_000_000, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "req-1", 2_000_000, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("same reconciliation should be idempotent: %v", err)
	}
	if err := reopened.ReserveAIUsage(context.Background(), "retry-1", 80_000_001, now); err != nil {
		t.Fatalf("reconciled actual gross should release unused estimate: %v", err)
	}
	if err := reopened.ReserveAIUsage(context.Background(), "overrun-1", 1_000_000, now); err != nil {
		t.Fatal(err)
	}
	if err := reopened.ReconcileAIUsage(context.Background(), "overrun-1", 2_000_000, now.Add(3*time.Minute)); !errors.Is(err, ErrAIUsageOverrun) {
		t.Fatalf("over-reservation should be reported after truthful reconciliation: %v", err)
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
