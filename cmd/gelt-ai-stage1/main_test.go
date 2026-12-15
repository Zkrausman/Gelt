package main

import (
	"bytes"
	"context"
	"testing"
)

const disabledReceipt = `{"status":"disabled","provider_hard_cap_verified":false,"transport_attempts":0}` + "\n"
const disabledDiagnostic = "Stage 1 operation disabled in this release\n"

func TestStage1Command(t *testing.T) {
	const usage = "usage: gelt-ai-stage1 [--provider-smoke | --prepare-ledger]\n"
	for _, tc := range []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"default", nil, 0, disabledReceipt, ""},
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
