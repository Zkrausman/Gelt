package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

const disabledReceipt = `{"status":"disabled","provider_hard_cap_verified":false,"transport_attempts":0}` + "\n"
const disabledDiagnostic = "Stage 1 operation disabled in this release\n"

func TestStage1OfflineCheck(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), &stdout, &stderr, []string{"--check-offline"})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("offline check exited %d", code)
	}
	var got map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"status": "offline_estimate", "transport_attempts": 0.0,
		"target_path_sha256": "1353df032f3d3c010b208133ffb2584a75677f5aad5b3c37b4951d7e9c838630",
		"required_uid":       1000.0, "required_filesystem": "ext4",
		"provider_hard_cap_verified": false, "billing_verified": false,
		"request_sha256": "11a773891d1e117edce0554dbd7242abf3029797256c70fa9b420e710da89fa5",
		"request_bytes":  485.0, "model": "gpt-6.2-sol", "service_tier": "default",
		"price_version": "2026-12-14/sol-short/v1", "assumed_input_tokens": 50000.0,
		"max_output_tokens": 4096.0, "input_microusd_per_token": 33.0,
		"output_microusd_per_token": 66.0, "estimated_max_microusd": 1920336.0,
		"required_hold_microusd": 2000000.0,
	}
	if len(got) != len(want) {
		t.Fatal("unexpected cost receipt fields")
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("incorrect %s", key)
		}
	}
}

func TestStage1Command(t *testing.T) {
	const usage = "usage: gelt-ai-stage1 [--check-offline | --provider-smoke | --prepare-ledger]\n"
	for _, tc := range []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"default", nil, 0, disabledReceipt, ""},
		{"no cost override", []string{"--check-offline", "1"}, 2, "", usage},
		{"no combined cost and dispatch", []string{"--check-offline", "--provider-smoke"}, 2, "", usage},
		{"no combined cost and preparation", []string{"--check-offline", "--prepare-ledger"}, 2, "", usage},
		{"no combined bootstrap", []string{"--prepare-ledger", "--provider-smoke"}, 2, "", usage},
		{"no repeated bootstrap", []string{"--prepare-ledger", "--prepare-ledger"}, 2, "", usage},
		{"no bootstrap argument", []string{"--prepare-ledger=private-sentinel"}, 2, "", usage},
		{"no bootstrap location", []string{"--prepare-ledger", "--ledger", "private-sentinel"}, 2, "", usage},
		{"no bootstrap identity", []string{"--prepare-ledger", "--ledger-id", "private-sentinel"}, 2, "", usage},
		{"requires released authority", []string{"--provider-smoke"}, 2, disabledReceipt, disabledDiagnostic},
		{"no flag assignment", []string{"--provider-smoke=true"}, 2, "", usage},
		{"no alternate state", []string{"--provider-smoke", "--ledger", "private-sentinel"}, 2, "", usage},
		{"no alternate host", []string{"--endpoint", "private-sentinel"}, 2, "", usage},
		{"no key argument", []string{"--api-key", "private-sentinel"}, 2, "", usage},
		{"no repeated invocation", []string{"--provider-smoke", "--provider-smoke"}, 2, "", usage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), &stdout, &stderr, tc.args)
			if code != tc.code || stdout.String() != tc.stdout || stderr.String() != tc.stderr {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
}
