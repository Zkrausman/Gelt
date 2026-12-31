package risk

import (
	"fmt"
	"strings"
	"testing"
)

func readinessEvidence(n int) string {
	rows := make([]string, n)
	for i := range rows {
		// Interleave signed observations to distinguish the median of
		// absolute values from the absolute value of the signed median.
		drift := "-12"
		if i%2 == 0 {
			drift = "8"
		}
		rows[i] = fmt.Sprintf(`{"session":%d,"drift_bps":"%s","min_equity_usd":"425.000000000000000001","min_owner_btc":"0.000207247"}`, i+1, drift)
	}
	return `{"schema":"gelt.synthetic.tier3_readiness.v1","tier3_locked":true,
	"breaker_trips":0,"owner_btc_floor_breaches":0,
	"pre_fee_edge_usd":"2.000000000000000001","round_trip_fees_usd":"1",
	"account_equity_usd":"2500.00","completed_stage2_paper_sessions":[` + strings.Join(rows, ",") + `]}`
}

func TestTier3ReadinessThresholds(t *testing.T) {
	for n, median := range map[int]string{20: "10", 21: "8"} {
		raw := []byte(readinessEvidence(n))
		got := EvaluateTier3Readiness(raw)
		if got.Status != "ELIGIBLE_FOR_OWNER_UNLOCK_REVIEW" || got.Reason != "" || !got.Tier3Locked ||
			got.Sessions != n || got.MedianAbsDrift != median || got.StressedHeadroom != "0.000000000000000001" ||
			got != EvaluateTier3Readiness(raw) {
			t.Fatalf("%d sessions: %+v", n, got)
		}
	}

	ok := readinessEvidence(20)
	for _, tc := range []struct{ from, to, reason string }{
		{`"breaker_trips":0`, `"breaker_trips":1`, "soak_incident"},
		{`"owner_btc_floor_breaches":0`, `"owner_btc_floor_breaches":1`, "soak_incident"},
		{"425.000000000000000001", "425.00", "soak_limit_violation"},
		{"0.000207247", "0.000207246999999999999", "soak_limit_violation"},
		{`"8"`, `"8.000000000000000001"`, "excess_drift"},
		{"2.000000000000000001", "2.00", "insufficient_headroom"},
		{"2.000000000000000001", "1.999999999999999999", "insufficient_headroom"},
		{"2500.00", "2499.999999999999999999", "insufficient_equity"},
	} {
		got := EvaluateTier3Readiness([]byte(strings.Replace(ok, tc.from, tc.to, 1)))
		if !got.Tier3Locked || got.Status != "HOLD" || got.Reason != tc.reason {
			t.Fatalf("replace %q with %q: %+v", tc.from, tc.to, got)
		}
	}
	for _, n := range []int{0, 19} {
		got := EvaluateTier3Readiness([]byte(readinessEvidence(n)))
		if got.Status != "HOLD" || !got.Tier3Locked || got.Reason != "insufficient_sessions" {
			t.Fatalf("%d sessions: %+v", n, got)
		}
	}
}

func TestTier3ReadinessStrictEvidence(t *testing.T) {
	ok := readinessEvidence(20)
	bad := []string{"", "null", "[]", "{}", ok[:len(ok)-1], ok + "{}", ok + "!",
		ok + strings.Repeat(" ", Tier3FixtureLimit)}
	for _, change := range [][2]string{
		{"gelt.synthetic", "gelt.actual"},
		{`"tier3_locked":true,`, ""},
		{"true", "false"}, {"true", "null"}, {"true", `"true"`},
		{"true", `false,"tier3_locked":true`},
		{"true", `true,"tier3_locked":false`},
		{"true", `true,"Tier3_Locked":true`},
		{"true", `true,"tier3_\u006cocked":false`},
		{"true", `true,"activation":false`},
		{`"breaker_trips":0,`, ""},
		{`"breaker_trips":0`, `"breaker_trips":null`},
		{`"breaker_trips":0`, `"breaker_trips":-1`},
		{`"owner_btc_floor_breaches":0,`, ""},
		{`"owner_btc_floor_breaches":0`, `"owner_btc_floor_breaches":"0"`},
		{`"session":20`, `"session":19`},
		{`"session":2,`, ""},
		{`"drift_bps":"8",`, ""},
		{`"drift_bps":"8"`, `"drift_bps":"99","drift_bps":"8"`},
		{`"drift_bps"`, `"DRIFT_BPS"`},
		{`"min_owner_btc":"0.000207247"`, `"min_owner_btc":null`},
		{`"round_trip_fees_usd":"1",`, ""},
		{`"1"`, `"0"`}, {`"1"`, `"-1"`}, {`"1"`, `"1/3"`},
		{`"2500.00"`, "2500.00"}, {"2500.00", "2.5e3"}, {"2500.00", "NaN"},
		{"2500.00", strings.Repeat("9", 129)},
	} {
		bad = append(bad, strings.Replace(ok, change[0], change[1], 1))
	}
	for i, s := range bad {
		got := EvaluateTier3Readiness([]byte(s))
		if got.Status != "HOLD" || !got.Tier3Locked || got.Reason != "invalid_evidence" {
			t.Fatalf("input %d: %+v", i, got)
		}
	}
}
