package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gelt/pkg/backtest"
)

func TestQualifyEdges(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runCLI := func(t *testing.T, code int, diagnostic string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestQualifyMain$", "--"}, args...)...) // #nosec G204 -- current test executable with fixture arguments
		cmd.Dir = dir
		cmd.Env = []string{"GELT_TEST_QUALIFY_MAIN=1"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || stderr.String() != diagnostic {
			t.Fatalf("%v: exit %v, stderr %q, want %d %q", args, err, stderr.String(), code, diagnostic)
		}
		return out
	}
	write := func(name, raw string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	}
	pin := write("plan.json", "{}")
	t.Run("missing packet", func(t *testing.T) {
		if out := runCLI(t, 2, "cannot read packet or plan\n", "packet.json", "plan.json", pin, "unused"); len(out) != 0 {
			t.Fatalf("unexpected stdout %q", out)
		}
	})
	t.Run("malformed packet", func(t *testing.T) {
		write("packet.json", "{")
		out := runCLI(t, 1, "", "packet.json", "plan.json", pin, "unused")
		var receipt backtest.QualificationReceipt
		if json.Unmarshal(out, &receipt) != nil || receipt.Status != "NOT_PROVED" || receipt.Reason != "native_config_required" || receipt.PlanSHA256 != pin {
			t.Fatalf("unexpected receipt %s", out)
		}
	})
	for _, tc := range []struct{ name, status string }{{"missing manifest", "MISSING_EVIDENCE"}, {"malformed manifest", "FAIL"}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			manifestPin := pin
			if tc.status == "FAIL" {
				root = dir
				manifestPin = write("manifest.json", "{")
			}
			args := []string{"-dossier", root, manifestPin}
			out := runCLI(t, 1, "", args...)
			var d backtest.Dossier
			if !bytes.Equal(out, runCLI(t, 1, "", args...)) || json.Unmarshal(out, &d) != nil || d.Status != tc.status {
				t.Fatalf("invalid or unstable dossier: %s", out)
			}
			if d.Markdown == "" || d.Markdown != string(runCLI(t, 1, "", append(args, "markdown")...)) {
				t.Fatalf("unexpected dossier %s", out)
			}
		})
	}
}
