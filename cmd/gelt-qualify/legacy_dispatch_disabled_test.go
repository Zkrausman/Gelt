//go:build !legacy_batches

package main

import (
	"bytes"
	"os/exec"
	"testing"
)

func TestDefaultQualifyCLI(t *testing.T) {
	exe, err := manifestBinary()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func(code int, args ...string) (string, string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, args...) // #nosec G204 -- test-built CLI and fixed synthetic arguments.
		cmd.Dir, cmd.Env = dir, []string{"GOMAXPROCS=1"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("%q: want exit %d, got %v, stderr=%q", args, code, err, stderr.String())
		}
		return string(out), stderr.String()
	}
	for _, flag := range []string{"-version", "--version"} {
		if out, diag := run(0, flag); out != "gelt-qualify dev (commit unknown)\n" || diag != "" {
			t.Fatalf("%s: stdout=%q stderr=%q", flag, out, diag)
		}
	}
	refused := func(args ...string) {
		t.Helper()
		out, diag := run(2, args...)
		if out != "" || diag != "gelt-qualify: legacy batch unavailable; rebuild with -tags legacy_batches\n" {
			t.Errorf("%q: stdout=%q stderr=%q", args, out, diag)
		}
	}
	for _, flag := range []string{
		"-batch45-efficiency-veto", "-batch46-dd-scale", "-batch48-rank-buffer",
		"-batch49-crypto-deadband", "-batch50-washout", "-plateau",
		"-crypto-sizing-screen", "-veto-crisis-overlay-screen", "-crypto-compression-screen",
		"-weekly-cadence-screen", "-shy-carry-screen", "-crisis-convexity-screen",
		"-crisis-etf-tape", "-crypto-washout-screen", "-capped-core-ablation",
		"-voltarget-stress", "-plateau-120d", "-plateau-signedvar", "-plateau-conjunction",
	} {
		refused(flag, "-etf-tape", "missing", "-coinbase-crypto-tape", "cb", "-alpaca-crypto-tape", "ap")
		refused("-" + flag + "=true")
	}
	refused("-op", "replay-combined-overlay")
	refused("packet", "--op=replay-combined-overlay", "pin", "tape")
	refused("packet", "replay-combined-overlay", "pin", "tape")
	refused("packet", "plan", "-batch45-efficiency-veto", "tape")
	if out, diag := run(2, "packet", "-plateau-120d", "pin", "tape"); out != "" || diag != "cannot read packet or plan\n" {
		t.Fatalf("positional filename: stdout=%q stderr=%q", out, diag)
	}
}
