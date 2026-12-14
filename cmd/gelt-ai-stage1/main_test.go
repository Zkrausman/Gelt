package main

import (
	"bytes"
	"context"
	"testing"
)

func TestStage1Command(t *testing.T) {
	const off = `{"status":"disabled","provider_hard_cap_verified":false,"transport_attempts":0}` + "\n"
	const usage = "usage: gelt-ai-stage1 [--provider-smoke | --prepare-ledger]\n"
	for _, tc := range []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"default", nil, 0, off, ""},
		{"disabled provisioning", []string{"--prepare-ledger"}, 2, off, "Stage 1 operation disabled in this release\n"},
		{"no combined bootstrap", []string{"--prepare-ledger", "--provider-smoke"}, 2, "", usage},
		{"requires released authority", []string{"--provider-smoke"}, 2, off, "Stage 1 operation disabled in this release\n"},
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
