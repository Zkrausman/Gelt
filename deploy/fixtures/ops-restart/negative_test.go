package opsrestart

import (
	"strings"
	"testing"
)

// Fail on a stale mutation rather than accidentally testing the original.
func change(t *testing.T, input, old, replacement string) string {
	t.Helper()
	mutated := strings.Replace(input, old, replacement, 1)
	if mutated == input {
		t.Fatal("MUTATION_MISSING")
	}
	return mutated
}

func TestPinsAndReceipt(t *testing.T) {
	// A well-formed, in-window variant passes semantics but fails the byte pin.
	shifted := change(t, example, "15:00:00.000", "14:59:25.001")
	if _, ok := validHalt(shifted); !ok || matchesHalt(shifted, golden) {
		t.Fatal("PIN_OR_WINDOW")
	}
	for _, bad := range []string{
		"", strings.TrimSuffix(golden, "}\n"), strings.Repeat(" ", limit+1),
		change(t, golden, caseSHA, strings.Repeat("0", 64)),
		change(t, golden, "OPERATOR_HALT", "CLEAN_IDLE"),
		change(t, golden, `"observed_in_fixture": "OPERATOR_HALT"`, `"observed_in_fixture": "CRASH_REVIEW"`),
		change(t, golden, "unavailable", "0"),
		change(t, golden, "CLOSED", "OPEN"),
		change(t, golden, `"operator_latched_after": true`, `"operator_latched_after": false`),
		change(t, golden, `"replays": 0`, `"replays": 1`),
		change(t, golden, "{", `{"private":"synthetic-canary",`),
	} {
		if matchesHalt(example, bad) {
			t.Fatal("RECEIPT_SUBSTITUTION")
		}
	}
}

func TestRejectInvalidHalt(t *testing.T) {
	for _, raw := range []string{"", strings.TrimSuffix(example, "}\n"), strings.Repeat(" ", limit+1), "\xff"} {
		if _, ok := validHalt(raw); ok {
			t.Fatal("INVALID_ENVELOPE")
		}
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"duplicate", `"replays": 0`, `"replays": 1, "replays": 0`},
		{"unknown", `"source": "mock-store"`, `"private": "synthetic-canary", "source": "mock-store"`},
		{"missing_false", "    \"pending_intent\": false,\n", ""},
		{"null_zero", `"positions": 0`, `"positions": null`},
		{"nonfinite", `"positions": 0`, `"positions": NaN`},
		{"wrong_build", "NOT_BUILT", "BUILT"},
		{"wrong_tree", tree, strings.Repeat("0", 40)},
		{"wrong_revision", `"revision": "` + revision, `"revision": "` + tree},
		{"wrong_trial", trial, "other"},
		{"execution", "UNEXECUTED", "EXECUTED"},
		{"real_label", "SYNTHETIC_ONLY", "REAL"},
		{"source_reuse", "mock-store", "mock-supervisor"},
		{"foreign_store", "mock-store", "real-store"},
		{"generation_mismatch", `"prior_generation": 7`, `"prior_generation": 6`},
		{"skipped_generation", `"generation": 8`, `"generation": 9`},
		{"ownership", `"exclusive_owner": true`, `"exclusive_owner": false`},
		{"checkpoint", `"checkpoint": "valid"`, `"checkpoint": "corrupt"`},
		{"pending", `"pending_intent": false`, `"pending_intent": true`},
		{"breaker", `"breaker_tripped": false`, `"breaker_tripped": true`},
		{"stale", "15:00:00.000", "14:59:25.000"},
		{"future", "15:00:20.000", "15:00:25.001"},
		{"clock_shift", clock, "2026-12-31T15:00:26.000Z"},
		{"precision", "15:00:00.000", "15:00:00.00"},
		{"early_ack", "15:00:09.000", "15:00:07.000"},
		{"late_ack", "15:00:09.000", "15:00:10.000"},
		{"early_reopen", "15:00:16.000", "15:00:09.000"},
		{"lost_halt", `"operator_latched": true`, `"operator_latched": false`},
		{"implicit_clear", `"operator_latched_after": true`, `"operator_latched_after": false`},
		{"self_authorized", `"decision": "none"`, `"decision": "explicit-mock-clear"`},
		{"persisted", `"persisted": false`, `"persisted": true`},
		{"clear_time", `"at": null`, `"at": "2026-12-31T15:00:21.000Z"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := validHalt(change(t, example, tc.old, tc.replacement)); ok {
				t.Fatal("INVALID_HALT_ACCEPTED")
			}
		})
	}
}

func TestFlatBoundaries(t *testing.T) {
	// Mutate each side independently, keeping the opposite snapshot flat.
	first, last, found := strings.Cut(example, `"after":`)
	if !found {
		t.Fatal("MISSING_BOUNDARY")
	}
	for _, tc := range []struct{ old, replacement string }{
		{`"open_orders": 0`, `"open_orders": 1`},
		{`"positions": 0`, `"positions": 1`},
		{`"reconciliation_pending": false`, `"reconciliation_pending": true`},
		{"    \"equity_usd\": \"10000.00\",\n", ""},
		{"10000.00", "10000.01"},
	} {
		for _, raw := range []string{
			change(t, first, tc.old, tc.replacement) + `"after":` + last,
			first + `"after":` + change(t, last, tc.old, tc.replacement),
		} {
			if _, ok := validHalt(raw); ok {
				t.Fatal("INVALID_BOUNDARY")
			}
		}
	}
	// Equal invalid amounts on both sides must fail even with zero drift.
	for _, amount := range []string{"0.00", "01.00", "10000.0", "1e4", "1000000000000.00", "-1.00"} {
		if _, ok := validHalt(strings.ReplaceAll(example, "10000.00", amount)); ok {
			t.Fatal("INVALID_EQUITY")
		}
	}
}

func TestMonitorRequiresExplicitZeroes(t *testing.T) {
	for _, key := range []string{"external_dispatches", "replays", "implicit_clears", "automatic_resumes", "credential_reads", "paid_micro_usd"} {
		t.Run(key, func(t *testing.T) {
			prefix := ",\n    \"" + key + "\": "
			for _, value := range []string{"", "false", "1", "-1", "null", `"0"`, "0.0"} {
				replacement := ""
				if value != "" {
					replacement = prefix + value
				}
				if _, ok := validHalt(change(t, example, prefix+"0", replacement)); ok {
					t.Fatal("INVALID_COUNTER")
				}
			}
		})
	}
}
