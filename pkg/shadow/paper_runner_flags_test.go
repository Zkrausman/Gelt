package shadow

import (
	"strings"
	"testing"
)

// Sanitized schema-v1 controls frozen against #297. Keep these independent
// of the current writer, including pre-operator-latch field omission.
const legacyBaseline = `{
  "breaker_tripped":false, "lockout_latched":false, "reconciliation_pending":false,
  "schema_version":1, "initialized":true,
  "account_id":"11111111-2222-4333-8444-555555555555",
  "updated_at":"2026-12-07T15:00:00Z", "session_date":"2026-12-07",
  "day_start_equity_usd":10000, "high_water_equity_usd":10000
}`
const legacyEmpty = `{
  "pending_client_order_id":"", "lockout_reason":"",
  "reconciliation_pending":false, "lockout_latched":false, "breaker_tripped":false,
  "high_water_equity_usd":10000, "day_start_equity_usd":10000,
  "session_date":"2026-12-07", "updated_at":"2026-12-07T15:00:00Z",
  "account_id":"11111111-2222-4333-8444-555555555555",
  "initialized":true, "schema_version":1
}`
const legacyUninitialized = `{"breaker_tripped":false,"lockout_latched":false,"reconciliation_pending":false,"schema_version":1,"initialized":false,"updated_at":"2026-12-07T15:00:00Z"}`

func TestLegacyFlagCompatibility(t *testing.T) {
	for _, raw := range []string{legacyBaseline, legacyEmpty, legacyUninitialized} {
		s, err := decodePaperRunnerControl([]byte(" \t\n" + raw + "\n"))
		if err != nil || s.Initialized != (raw != legacyUninitialized) || s.BreakerTripped || s.LockoutLatched || s.ReconciliationPending || s.OperatorKillSwitchLatched != nil {
			t.Fatal("legacy clear control did not round trip")
		}
	}
	for _, tc := range []struct {
		flags, reason, id string
		breaker           bool
	}{
		{`"breaker_tripped": true, "lockout_latched": true, "lockout_reason":"breaker_tripped", "reconciliation_pending":false,`, "breaker_tripped", "", true},
		{`"breaker_tripped": false, "lockout_latched": true, "lockout_reason":"operator_kill_switch", "reconciliation_pending":false,`, "operator_kill_switch", "", false},
		{`"breaker_tripped":false, "lockout_latched":false, "reconciliation_pending": true, "pending_client_order_id":"fixture-1",`, "", "fixture-1", false},
	} {
		raw := strings.Replace(legacyBaseline, `"breaker_tripped":false, "lockout_latched":false, "reconciliation_pending":false,`, tc.flags, 1)
		s, err := decodePaperRunnerControl([]byte(raw))
		if err != nil || s.BreakerTripped != tc.breaker || s.LockoutLatched != (tc.reason != "") || s.LockoutReason != tc.reason || s.ReconciliationPending != (tc.id != "") || s.PendingClientOrderID != tc.id || s.OperatorKillSwitchLatched != nil {
			t.Fatal("lost historical dependency")
		}
	}
}
