//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestOperatorEdges(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent")
	// Two distinct files pass the wiring count check and reach manifest parsing.
	for name, raw := range map[string]string{"a.json": "{", "b.json": "["} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "a.json")
	_, missingErr := os.ReadDir(missing)
	_, fileErr := os.ReadDir(file)
	if missingErr == nil || fileErr == nil {
		t.Fatal("expected invalid fixture paths")
	}
	replay := func(op, path string) []string {
		return []string{"-op", op, "--json", "-tape", "../../test/shadow_e2e/testdata/bars.json", "-sha256", tapePin, "-manifests", path}
	}
	for _, tc := range []struct {
		name, want  string
		args        []string
		quarantined []string
	}{
		{"unknown op", "invalid offline operator arguments", []string{"-op", "unknown"}, nil},
		{"missing directory", missingErr.Error(), replay("status", missing), nil},
		{"file as directory", fileErr.Error(), replay("status", file), nil},
		{"malformed manifests", "tick 1: need 1 to 64 valid strategies", replay("verify-invariants", dir), []string{"a.json", "b.json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestReplayCLI$", "--"}, tc.args...)...) // #nosec G204 -- current test executable with offline fixture arguments
			cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "TMPDIR=" + scratch}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()

			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || len(out) != 0 {
				t.Fatalf("exit %v, stdout %q, stderr %q", err, out, stderr.String())
			}
			lines := bytes.Split(bytes.TrimSpace(stderr.Bytes()), []byte("\n"))
			if len(lines) != len(tc.quarantined)+1 {
				t.Fatalf("unexpected stderr %q", stderr.String())
			}
			for i, line := range lines {
				var log struct{ Level, Msg, Error, File string }
				if json.Unmarshal(line, &log) != nil || log.Level != "ERROR" {
					t.Fatalf("invalid diagnostic %s", line)
				}
				if i < len(tc.quarantined) {
					if log.Msg != "manifest quarantined" || log.File != tc.quarantined[i] {
						t.Fatalf("unexpected quarantine %s", line)
					}
				} else if log.Msg != "offline operator stopped" || log.Error != tc.want {
					t.Fatalf("unexpected operator error %s", line)
				}
			}
			if files, err := os.ReadDir(scratch); err != nil || len(files) != 0 {
				t.Fatalf("scratch not cleaned: %v %v", files, err)
			}
		})
	}
}
