//go:build legacy_parked

package ai

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"
)

// Preserve the local-only adapter for pre-existing isolated tests.
func newMockAdapter(transport mockTransport, budget *BudgetStore, rateCard RateCard) Adapter {
	return newScopedMockAdapter(transport, budget, rateCard, grossScope{legacy: true})
}

var grossAt = time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)

func grossFixture(t *testing.T, store *BudgetStore, at time.Time, scope grossScope) (*scriptedMockTransport, func(string) error) {
	t.Helper()
	snap := graderSnapshot(at)
	session, _ := NewSession(snap.PinnedModel, snap.PinnedEffort)
	tr := budgetTestTransport(t, snap, at)
	a := newScopedMockAdapter(tr, store, budgetTestRateCard(), scope)
	a.now = func() time.Time { return at }
	return tr, func(id string) error { _, err := a.Evaluate(t.Context(), session, snap, id); return err }
}

func TestGrossScopeAdmission(t *testing.T) {
	for _, outside := range []int64{0, 15_000_000} {
		for _, delta := range []int64{-1, 0, 1} {
			s := openAIBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
			seedSettledAIBudgetAmount(t, s, "spent", 100, grossAt)
			if err := s.reserveAIUsage(t.Context(), "pending", 50, grossAt); err != nil {
				t.Fatal(err)
			}
			prior := min(int64(90_000_000), 100_000_000-outside) - 254096 - 150 + delta
			tr, send := grossFixture(t, s, grossAt, grossScope{identity: "fixture", month: "2026-12", priorLocal: prior, outside: outside, complete: true})
			tr.beforeCall = func() {
				var spent, held int64
				var phase string
				err := s.db.QueryRow("SELECT spent_microusd,reserved_microusd,phase FROM ai_monthly_budget CROSS JOIN ai_budget_dispatches WHERE reservation_id='next'").Scan(&spent, &held, &phase)
				if err != nil || spent != 100 || held != 254146 || phase != "consumed" {
					t.Fatalf("before transport %d %d %s %v", spent, held, phase, err)
				}
			}
			if err := send("next"); (err == nil) != (delta <= 0) || (tr.calls.Load() == 1) != (delta <= 0) {
				t.Fatalf("outside=%d delta=%d calls=%d err=%v", outside, delta, tr.calls.Load(), err)
			}
		}
	}
}

func TestGrossScopeRestart(t *testing.T) {
	for _, mode := range []string{"settled", "timeout", "rollover"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "budget.db")
			scope := grossScope{identity: "fixture", month: "2026-12", complete: true, outside: 15_000_000, priorLocal: 85_000_000 - 254096}
			s := openAIBudgetStore(t, path)
			at := grossAt
			snap := graderSnapshot(at)
			session, _ := NewSession(snap.PinnedModel, snap.PinnedEffort)
			tr := budgetTestTransport(t, snap, at)
			if mode == "timeout" {
				tr.err = context.DeadlineExceeded
			}
			if mode == "rollover" {
				tr.beforeCall = func() { at = at.Add(time.Second) }
			}
			a := newScopedMockAdapter(tr, s, budgetTestRateCard(), scope)
			a.now = func() time.Time { return at }
			if _, err := a.Evaluate(t.Context(), session, snap, "original"); (err == nil) != (mode == "settled") || tr.calls.Load() != 1 {
				t.Fatalf("calls=%d err=%v", tr.calls.Load(), err)
			}
			reopened := openAIBudgetStore(t, path)
			var spent, held int64
			if err := reopened.db.QueryRow("SELECT spent_microusd,reserved_microusd FROM ai_monthly_budget").Scan(&spent, &held); err != nil {
				t.Fatal(err)
			}
			if mode == "settled" && (spent != 2 || held != 0) || mode != "settled" && (spent != 0 || held != 254096) {
				t.Fatalf("spent=%d held=%d", spent, held)
			}
			changed := scope
			changed.outside--
			for _, sc := range []grossScope{scope, changed, {legacy: true}} {
				retry, send := grossFixture(t, reopened, grossAt, sc)
				if send("original") == nil || send("fresh") == nil || retry.calls.Load() != 0 {
					t.Fatal("restart created headroom")
				}
			}
			next := grossAt.Add(time.Second)
			scope.month = "2027-01"
			scope.priorLocal = 0
			other := scope
			other.identity = "different"
			bad, wrong := grossFixture(t, reopened, next, other)
			if wrong("other") == nil || bad.calls.Load() != 0 {
				t.Fatal("identity changed")
			}
			future, send := grossFixture(t, reopened, next, scope)
			if err := send("january"); (err == nil) != (mode == "settled") || (future.calls.Load() == 1) != (mode == "settled") {
				t.Fatalf("January calls=%d err=%v", future.calls.Load(), err)
			}
		})
	}
}

func TestGrossScopeRefusals(t *testing.T) {
	s := openAIBudgetStore(t, filepath.Join(t.TempDir(), "budget.db"))
	for _, sc := range []grossScope{{}, {identity: "fixture", month: "2026-12"}, {identity: "fixture", month: "2026-11", complete: true}, {identity: "fixture", month: "2026-12", complete: true, outside: -1}, {identity: "fixture", month: "2026-12", complete: true, priorLocal: math.MaxInt64}} {
		tr, send := grossFixture(t, s, grossAt, sc)
		if send("bad") == nil || tr.calls.Load() != 0 {
			t.Fatal("accepted missing or invalid coverage")
		}
	}
	p, err := s.reserveScopedDispatch(t.Context(), "bound", 254096, grossAt, graderSnapshot(grossAt), grossScope{identity: "fixture", month: "2026-12", complete: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE ai_mock_scope SET outside=1"); err != nil {
		t.Fatal(err)
	}
	if s.consumeAIDispatch(t.Context(), p, func() time.Time { return grossAt }) == nil {
		t.Fatal("scope changed before consumption")
	}
}

func TestGrossScopeFinalHeadroom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	scope := grossScope{identity: "fixture", month: "2026-12", complete: true, outside: 15_000_000, priorLocal: 85_000_000 - 254096}
	a, sendA := grossFixture(t, openAIBudgetStore(t, path), grossAt, scope)
	b, sendB := grossFixture(t, openAIBudgetStore(t, path), grossAt, scope)
	a.actual, b.actual = 254096, 254096
	start := make(chan struct{})
	finish := make(chan error, 2)
	go func() { <-start; finish <- sendA("first") }()
	go func() { <-start; finish <- sendB("second") }()
	close(start)
	x, y := <-finish, <-finish
	if (x == nil) == (y == nil) || a.calls.Load()+b.calls.Load() != 1 {
		t.Fatalf("results %v %v, calls %d %d", x, y, a.calls.Load(), b.calls.Load())
	}
}
