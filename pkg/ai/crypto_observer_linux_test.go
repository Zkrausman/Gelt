package ai

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The superseded fully populated observer file cannot unlock this command.
func TestCryptoShadowRejectsOldRecord(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	const old = `{"authority":"FLEET-467/paper-observation-only","revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","mode":"paper","paper_base":"https://paper-api.alpaca.markets","paper_account":"11111111-2222-4333-8444-555555555555","flat_equity_usd":"100.65","from_utc":"2026-12-14T16:00:00Z","until_utc":"2026-12-15T16:00:00Z","utc_month":"2026-12","evidence_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","feed_approved_no_extra_charge":true,"exclusive_writers":true,"liabilities_complete":true,"enforcement_lag_covered":true,"no_overrun_or_pause":true,"prior_local_microusd":1000000,"outside_microusd":10000000,"aggregate_limit_microusd":100000000}`
	if err := os.WriteFile(f.approvalPath, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	f.command(t, "--prepare", 1, "approval_unavailable", 0)
}

// Simulate out-of-band contamination in a disposable database. Restore
// the exact schema before testing that the rows alone prevent admission.
func contaminateObserver(t *testing.T, s *BudgetStore) func() {
	t.Helper()
	if _, err := s.db.Exec("DROP TRIGGER observer_no_reserve"); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if _, err := s.db.Exec(shadowNoReserve); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCryptoShadowSchemaPin(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	tx, err := f.ledger(t).db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	digest, err := observerSchemaHash(t.Context(), tx)
	if err != nil || fmt.Sprintf("%x", digest) != observerSchemaSHA {
		t.Fatalf("observer schema %x %v", digest, err)
	}
}

func TestCryptoShadowNoSpendingAuthority(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	s := f.ledger(t)
	if err := s.reserveAIUsage(t.Context(), "hold", 1, restartAt); err == nil {
		t.Fatal("observer ledger allowed a hold")
	}
	if _, err := s.reserveAIDispatch(t.Context(), "dispatch", 1, restartAt, graderSnapshot(restartAt)); err == nil {
		t.Fatal("observer ledger granted a dispatch")
	}
	f.command(t, "--paper-observe", 0, "observed", 3)
	var raw string
	if err := s.db.QueryRow("SELECT receipt FROM crypto_observations").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var rec shadowReceipt
	if json.Unmarshal([]byte(raw), &rec) != nil || rec.KnownLocal != f.approvalRecord.Prior || rec.Incremental != 0 || rec.External != "unknown" || strings.Contains(raw, "headroom") || !strings.Contains(raw, `"incremental_spend_microusd":0`) {
		t.Fatal("receipt asserts or omits budget evidence")
	}
}

func TestCryptoShadowBoundWindow(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	f.clock(end.Add(-24*time.Hour + 30*time.Second))
	f.approvalRecord.From = end.Add(-24*time.Hour + time.Nanosecond)
	f.approvalRecord.Until = end.Add(time.Nanosecond)
	f.save(t)
	f.command(t, "--prepare", 1, "approval_unavailable", 0)
	f.approvalRecord.From = end.Add(-24 * time.Hour)
	f.approvalRecord.Until = end
	f.save(t)
	f.command(t, "--prepare", 0, "prepared", 0)
	f.command(t, "--paper-observe", 0, "observed", 3)
	f.clock(end.Add(-cryptoStep + 30*time.Second))
	f.command(t, "--paper-observe", 0, "observed", 3)
	f.clock(end)
	f.command(t, "--paper-observe", 1, "approval_unavailable", 0)
	f.count(t, 2)
}

func TestCryptoShadowReleaseChange(t *testing.T) {
	f := newShadowFixture(t, t.TempDir())
	f.command(t, "--prepare", 0, "prepared", 0)
	// The command owns a value copy. Change the result seen by that copy.
	valid := true
	f.checkRelease = func(string) bool { return valid }
	f.feed.afterBTC = func() { valid = false }
	f.command(t, "--paper-observe", 1, "approval_unavailable", 2)
	f.command(t, "--paper-observe", 1, "approval_unavailable", 0)
	f.count(t, 0)
	f.command(t, "--kill-switch", 0, "halt_latched", 0)
}

func TestCryptoShadowRejectsUntrustedState(t *testing.T) {
	for scenario, change := range map[string]string{
		"deleted veto":    "DROP TRIGGER observer_no_reserve",
		"old month":       "INSERT INTO ai_monthly_budget VALUES('2026-11',0,0)",
		"orphan dispatch": "INSERT INTO ai_budget_dispatches VALUES('test','hold',NULL,NULL)",
		"orphan receipt":  "INSERT INTO ai_usage_receipts VALUES('test','snapshot','model','low',0,0,0,0,0,0,0,0,'2026-12-14T17:00:00Z')",
		"unexpected view": "CREATE VIEW extra AS SELECT * FROM ai_monthly_budget",
		"side effect":     "CREATE TRIGGER contamination AFTER UPDATE ON crypto_stage2 BEGIN UPDATE ai_monthly_budget SET reserved_microusd=5; END",
	} {
		t.Run(scenario, func(t *testing.T) {
			f := newShadowFixture(t, t.TempDir())
			f.command(t, "--prepare", 0, "prepared", 0)
			s := f.ledger(t)
			if _, err := s.db.Exec(change); err != nil {
				t.Fatal(err)
			}
			f.command(t, "--paper-observe", 1, "blocked", 0)
			var reserved, pending int
			if err := s.db.QueryRow("SELECT reserved_microusd,account_pending FROM ai_monthly_budget CROSS JOIN crypto_stage2 WHERE month='2026-12'").Scan(&reserved, &pending); err != nil || reserved != 0 || pending != 0 {
				t.Fatal("unexpected observer write", err)
			}
			f.count(t, 0)
		})
	}
}
