package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/risk"
)

func TestTier3FeeSealCLI(t *testing.T) {
	const seal, verify = "-seal-tier3-fee-audit", "-verify-tier3-fee-audit"
	var out bytes.Buffer
	if n, err := execute([]string{seal}, &out); err != nil || n != 0 || risk.VerifyTier3FeeSeal(out.Bytes()) != nil {
		t.Fatal(n, err)
	}
	path := multiFile(t, out.String())
	link := filepath.Join(t.TempDir(), "private-value")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	for _, args := range [][]string{{verify, path}, {"-" + verify + "=" + path}} {
		if _, err := execute(args, &out); err != nil || out.Len() != 0 {
			t.Fatal(err, out.String())
		}
	}
	if _, err := execute([]string{seal}, brokenSequenceWriter{}); err == nil {
		t.Fatal("lost seal output error")
	}
	state := filepath.Join(t.TempDir(), "private-value")
	for _, args := range [][]string{
		{seal, seal}, {seal + "=false"}, {seal, path}, {seal, verify, path}, {verify}, {verify + "="},
		{verify, path, verify, path}, {verify, link}, {verify, filepath.Dir(path)}, {verify, state},
		{verify, multiFile(t, "private-value")}, {verify, multiFile(t, strings.Repeat(" ", risk.Tier3FixtureLimit+1))},
		{seal, "-state", state}, {"-state", state, seal}, {"-sequence-audit", seal}, {"--digest", "--", verify, path},
		{"-op", venueFeeOp, "-input", path, seal}, {verify, path, "-route-plan"},
	} {
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("unsafe command %q: %v %q", args, err, out.String())
		}
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected state", err)
	}
}

func TestTier3FeeSealMain(t *testing.T) {
	if os.Getenv("GELT_FEE_SEAL_TEST_MAIN") == "1" {
		os.Args = append([]string{"gelt-lifecycle"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runCLI := func(code int, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestTier3FeeSealMain$", "--"}, args...)...) // #nosec G204 -- own test binary, synthetic data.
		cmd.Env = []string{"GELT_FEE_SEAL_TEST_MAIN=1"}
		raw, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatal(err, string(raw))
		}
		return string(raw)
	}
	seal := runCLI(0, "-seal-tier3-fee-audit")
	if !strings.HasSuffix(seal, "\n") || risk.VerifyTier3FeeSeal([]byte(seal)) != nil ||
		runCLI(0, "-verify-tier3-fee-audit", multiFile(t, seal)) != "" {
		t.Fatal("invalid CLI round trip")
	}
	bad := strings.Replace(seal, "2500.00", "private-value", 1)
	if strings.Contains(runCLI(1, "-verify-tier3-fee-audit", multiFile(t, bad)), "private-value") {
		t.Fatal("echoed evidence")
	}
}

func TestTier3FeeSealExistingStorePath(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "-seal-tier3-fee-audit"
	if err := os.WriteFile(path, []byte(`{"table":"alerts","ts_utc":"2025-01-02T00:00:00Z","message":"synthetic"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := execute([]string{"-digest", "-period", "daily", "-as-of", "2025-01-02T00:00:00Z", "-store", path}, &out); err != nil || out.Len() == 0 {
		t.Fatal("store path interpreted as a command", err)
	}
}
