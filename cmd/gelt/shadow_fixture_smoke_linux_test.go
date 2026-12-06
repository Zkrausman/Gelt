//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The child process has exactly one fixed reader route. No fixture, environment
// or command-line value can select an operational command through this helper.
func TestOfflineShadowFixtureCLIHelper(t *testing.T) {
	if os.Getenv("GELT_OFFLINE_SHADOW_FIXTURE_HELPER") != "1" {
		return
	}
	if len(os.Args) != 4 || os.Args[2] != "--" || os.Args[3] != "offline-shadow-fixture" {
		os.Exit(2)
	}
	home := os.Getenv("HOME")
	cwd, err := os.Getwd()
	if err != nil || !filepath.IsAbs(home) || cwd != home || os.Getenv("USERPROFILE") != home {
		os.Exit(2)
	}
	marker, err := os.ReadFile(filepath.Join(home, "offline-shadow-fixture.marker"))
	if err != nil || string(marker) != "synthetic-only\n" {
		os.Exit(2)
	}
	os.Args = []string{"gelt", "shadow"}
	main()
	os.Exit(0)
}

type shadowFixtureCLIResult struct {
	output []byte
	stderr []byte
	err    error
}

func runShadowFixtureCLI(t *testing.T, home string) shadowFixtureCLIResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOfflineShadowFixtureCLIHelper$", "--", "offline-shadow-fixture")
	cmd.Dir = home
	// Do not inherit provider credentials, proxy settings or a real home.
	cmd.Env = []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"TZ=UTC",
		"LANG=C",
		"GELT_OFFLINE_SHADOW_FIXTURE_HELPER=1",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("fixture reader timed out")
	}
	return shadowFixtureCLIResult{output: stdout.Bytes(), stderr: stderr.Bytes(), err: err}
}

func writeShadowFixture(t *testing.T, data []byte) (home, path string) {
	t.Helper()
	home = t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "offline-shadow-fixture.marker"), []byte("synthetic-only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return home, path
}

func verifyShadowFixtureUnchanged(t *testing.T, path string, original []byte) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatalf("fixture journal changed: %v", err)
	}
	for _, suffix := range []string{".capital-state.json", ".capital-rebaseline.intent"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Fatalf("unexpected fixture state sidecar %s: %v", suffix, err)
		}
	}
}

func TestOfflineShadowFixtureCLISmoke(t *testing.T) {
	assertOfflineShadowFixtureReplay(t, "m4-synthetic-shadow-journal.json.fixture", 4)
}

func TestOfflineM10SnapshotJournalCLIReplay(t *testing.T) {
	assertOfflineShadowFixtureReplay(t, "m10-synthetic-shadow-journal.json.fixture", 2)
}

func assertOfflineShadowFixtureReplay(t *testing.T, filename string, closed int) {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("..", "..", "pkg", "shadow", "testdata", filename))
	if err != nil {
		t.Fatal(err)
	}
	// Replay the same exact synthetic journal in independent fresh homes, then
	// repeat in the first home to detect changes from prior reader execution.
	homeA, pathA := writeShadowFixture(t, fixture)
	homeB, pathB := writeShadowFixture(t, fixture)
	var baseline []byte
	for i, home := range []string{homeA, homeB, homeA} {
		result := runShadowFixtureCLI(t, home)
		if result.err != nil {
			t.Fatalf("fixture reader run %d: %v\n%s", i+1, result.err, result.output)
		}
		if len(result.stderr) != 0 {
			t.Fatalf("unexpected reader diagnostic: %s", result.stderr)
		}
		out := string(result.output)
		if !strings.Contains(out, "GELT PAPER SHADOW PERFORMANCE LEADERBOARD (JOURNAL-DERIVED; NOT LIVE)") ||
			strings.Count(out, "SYNTHETIC-FIXTURE-ONLY") != 1 {
			t.Fatalf("unexpected fixture reader disclosure or plan rows:\n%s", out)
		}
		// A fixed oracle for the selected fixture: zero-valued CLOSED
		// rows. These zeros are placeholders, not returns or live performance.
		var row []string
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "SYNTHETIC-FIXTURE-ONLY") {
				for _, cell := range strings.Split(line, "|") {
					row = append(row, strings.TrimSpace(cell))
				}
			}
		}
		want := []string{"SYNTHETIC-FIXTURE-ONLY", "PAPER", strconv.Itoa(closed), "0.0%", "$0.00", "0.00", "$0.00", "$0.00", "$0.00"}
		if strings.Join(row, "|") != strings.Join(want, "|") {
			t.Fatalf("fixture reader row = %q; want %q", row, want)
		}
		if i == 0 {
			baseline = result.output
		} else if !bytes.Equal(result.output, baseline) {
			t.Fatal("fixture reader replay output changed")
		}
		verifyShadowFixtureUnchanged(t, pathA, fixture)
		verifyShadowFixtureUnchanged(t, pathB, fixture)
	}
	t.Logf("synthetic-only replay: 3 exact successes; input_sha256=%x; output_sha256=%x; journal bytes unchanged; %d CLOSED placeholders; no live claims",
		sha256.Sum256(fixture), sha256.Sum256(baseline), closed)
}

func TestOfflineShadowFixtureCLIRejectsCorruptJournal(t *testing.T) {
	fixture := []byte("[{")
	home, path := writeShadowFixture(t, fixture)
	result := runShadowFixtureCLI(t, home)
	if exitErr, ok := result.err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
		t.Fatalf("corrupt fixture reader must exit 1: %v\n%s", result.err, result.output)
	}
	if len(result.stderr) != 0 {
		t.Fatalf("unexpected malformed-fixture diagnostic: %s", result.stderr)
	}
	out := string(result.output)
	if !strings.Contains(out, "Error loading shadow performance:") ||
		strings.Contains(out, "PERFORMANCE LEADERBOARD") {
		t.Fatalf("corrupt journal produced unexpected output: %s", out)
	}
	verifyShadowFixtureUnchanged(t, path, fixture)
	t.Logf("synthetic-only malformed journal: exit=1; input_sha256=%x; no leaderboard; bytes unchanged", sha256.Sum256(fixture))
}
