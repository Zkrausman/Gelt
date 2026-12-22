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

const tapePin = "52aec2744b74dc5849afe172c261b50d33fcbc2dd616689151a0eea3325cd36f"

// Use the existing child entry point so dispatch, exit codes and stdout
// are tested together, including attempts to mix live and operator flags.
func runOperatorCLI(t *testing.T, want int, args ...string) []byte {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	cmd := exec.Command(exe, append([]string{"-test.run=^TestReplayCLI$", "--"}, args...)...) // #nosec G204 -- this test binary
	cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1", "TMPDIR=" + scratch}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
		t.Fatalf("%v: want exit %d, got %v: %s", args, want, err, stderr.Bytes())
	}
	if files, err := os.ReadDir(scratch); err != nil || len(files) != 0 {
		t.Fatalf("scratch not cleaned: %v %v", files, err)
	}
	if len(out) > 0 && !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", out)
	}
	return out
}

func TestOperatorSpine(t *testing.T) {
	const fixture = "../../test/shadow_e2e/testdata/"
	args := []string{"--json", "-manifests", fixture + "manifests", "-tape", fixture + "bars.json", "-sha256", tapePin}
	data := runOperatorCLI(t, 0, append(args, "-op", "status")...)
	var status struct {
		Fleet     []struct{ Mode, Equity string }
		Lifecycle struct {
			Locked bool `json:"tier3_locked"`
		}
	}
	if json.Unmarshal(data, &status) != nil || len(status.Fleet) != 2 || status.Fleet[0].Mode != "REPLAY" || status.Fleet[0].Equity != "11408.00" || !status.Lifecycle.Locked {
		t.Fatalf("unexpected status %s", data)
	}
	data = runOperatorCLI(t, 0, append(args, "--op=verify-invariants")...)
	var summary struct {
		Schema string
		Pin    string `json:"tape_sha256"`
		Books  []json.RawMessage
	}
	if json.Unmarshal(data, &summary) != nil || summary.Schema != "gelt.synthetic.spine.v1" || summary.Pin != tapePin || len(summary.Books) != 2 {
		t.Fatalf("unexpected reconciliation %s", data)
	}
	for _, forbidden := range []string{"-mode=live-forward", "-mode=replay", "-spine", "-spine-summary", "--tier3-unlock", "--submit", "--unknown", "-period=daily", "extra"} {
		if data := runOperatorCLI(t, 1, append(args, "-op", "status", forbidden)...); len(data) != 0 {
			t.Fatalf("accepted %q", forbidden)
		}
	}
	args[len(args)-1] = "wrong"
	if out := runOperatorCLI(t, 1, append(args, "-op", "verify-invariants")...); len(out) != 0 {
		t.Fatal("reported unpinned success")
	}
}

func TestOperatorReports(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.jsonl")
	if err := os.WriteFile(path, []byte(`{"table":"fills","bar_ts":"2025-01-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	data := runOperatorCLI(t, 0, "-op", "digest", "-period", "daily", "-as-of", "2025-01-01T00:00:00Z", "-store", path, "--json")
	if !bytes.Contains(data, []byte(`"fills":1`)) || !bytes.Contains(data, []byte(`"shadowfleet":{"status":"unavailable"}`)) {
		t.Fatal(string(data))
	}
	const pin = "ca3d163bab055381827226140568f3bef7eaac187cebd76878e0b63e9e442356"
	args := []string{"-op", "dossier", "-dir", filepath.Join(dir, "nonexistent"), "-sha256", pin, "--json"}
	if out := runOperatorCLI(t, 1, args...); !bytes.Contains(out, []byte(`"status":"MISSING_EVIDENCE"`)) {
		t.Fatalf("missing directory: %s", out)
	}
	args[3] = dir
	if out := runOperatorCLI(t, 1, args...); !bytes.Contains(out, []byte(`"status":"MISSING_EVIDENCE"`)) {
		t.Fatal(string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out := runOperatorCLI(t, 1, args...); !bytes.Contains(out, []byte(`"status":"FAIL"`)) || !bytes.Contains(out, []byte(pin)) {
		t.Fatal(string(out))
	}
}

func TestOperatorRefusesLegacyAndMutation(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"-mode", "live-forward", "-state", dir, "-op", "status"},
		{"-mode=live-forward", "--", "--op=status"},
		{"-mode=live-forward", "positional", "-op", "digest"},
		{"-op=", "-mode", "live-forward"},
		{"-op", "status", "-spine-summary", "-spine"},
		{"-op", "status", "-op", "dossier"},
		{"-op", "verify-invariants", "--tier3-unlock"},
		{"-op", "activate", "--json"},
		{"-op", "status", "-tape", "missing"},
		{"-op", "digest", "-period", "weekly", "-as-of", "2025-01-01T00:00:00Z"},
		{"-op", "dossier", "-dir", dir},
	} {
		if data := runOperatorCLI(t, 1, args...); len(data) != 0 {
			t.Fatalf("unexpected output for %v: %s", args, data)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("legacy state modified")
	}
}
