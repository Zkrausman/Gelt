package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gelt/internal/lifecycle"
)

func TestLifecycleEdges(t *testing.T) {
	if os.Getenv("GELT_LIFECYCLE_TEST_CHILD") == "1" {
		os.Args = append([]string{"gelt-lifecycle"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	runCLI := func(t *testing.T, code int, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestLifecycleEdges$", "--"}, args...)...) // #nosec G204 -- current test executable with fixture arguments
		cmd.Dir = dir
		cmd.Env = []string{"GELT_LIFECYCLE_TEST_CHILD=1"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || stderr.Len() != 0 {
			t.Fatalf("%v: want exit %d and quiet stderr, got %v %s", args, code, err, stderr.Bytes())
		}
		return out
	}
	missing := filepath.Join(dir, "missing.json")
	_, missingErr := os.ReadFile(missing)
	if !errors.Is(missingErr, os.ErrNotExist) {
		t.Fatalf("expected missing policy fixture, got %v", missingErr)
	}
	const at = "2025-01-08T00:00:00Z"
	if err := os.WriteFile(filepath.Join(dir, "store.jsonl"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"unknown flag", "invalid digest options", []string{"-digest", "-unknown"}},
		{"unknown period", "digest requires daily or weekly period and as-of", []string{"-digest", "-as-of", at, "-period", "monthly"}},
		{"missing policy", missingErr.Error(), []string{"-as-of", at, "-policy", missing}},
		{"corrupt store", "Store window: invalid offline digest export", []string{"-digest", "-as-of", at, "-period", "weekly", "-store", "store.jsonl"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := runCLI(t, 1, tc.args...)
			var log struct{ Level, Msg, Error string }
			if json.Unmarshal(out, &log) != nil || log.Level != "ERROR" || log.Msg != "offline lifecycle failed" || log.Error != tc.want {
				t.Fatalf("unexpected diagnostic: %s", out)
			}
		})
	}
	t.Run("weekly digest", func(t *testing.T) {
		const rows = `{"table":"alerts","message":"start boundary","ts_utc":"2025-01-01T00:00:00Z"}
{"table":"fills","bar_ts":"2025-01-08T00:00:00Z"}
`
		if err := os.WriteFile(filepath.Join(dir, "store.jsonl"), []byte(rows), 0600); err != nil {
			t.Fatal(err)
		}
		args := []string{"-digest", "-period", "weekly", "-as-of", at, "-store", "store.jsonl", "-fleet", "absent.json"}
		out := runCLI(t, 0, args...)
		var report lifecycle.DigestReport
		if !bytes.Equal(out, runCLI(t, 0, args...)) || json.Unmarshal(out, &report) != nil {
			t.Fatalf("invalid or unstable digest: %s", out)
		}
		if report.Period != "weekly" || report.Fleet.Status != "unavailable" || report.Store.Counts["fills"] != 1 || report.Store.Counts["alerts"] != 0 {
			t.Fatalf("unexpected weekly window: %s", out)
		}
		if report.Markdown == "" || report.Markdown != string(runCLI(t, 0, append(args, "-format", "markdown")...)) {
			t.Fatalf("unexpected weekly digest: %s", out)
		}
	})
}
