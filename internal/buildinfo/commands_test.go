//go:build linux && gelt_btc_paper && gelt_openai_costs

package buildinfo_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercise the real entry points, including both opt-in command trees.
// No credentials, stdin pipe, state directory or operator flags are supplied.
func TestCommandVersions(t *testing.T) {
	bin, work := t.TempDir(), t.TempDir()
	const stamps = "-X gelt/internal/buildinfo.Version=v0.1.0-test -X gelt/internal/buildinfo.Commit=abc123def456"
	build := exec.CommandContext(t.Context(), "go", "build", "-p", "1", "-buildvcs=false", // #nosec G204 -- fixed targets, test-owned output directory.
		"-tags=gelt_btc_paper,gelt_openai_costs", "-ldflags="+stamps, "-o", bin, "./cmd/...")
	build.Dir = "../.."
	build.Env = append(os.Environ(), "GOPROXY=off", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("command build: %v %s", err, out)
	}
	for _, name := range []string{"gelt-shadow-fleet", "gelt-barbell-paper", "gelt-qualify", "gelt-execsim",
		"gelt-lifecycle", "gelt-attended", "gelt-books-fixture", "gelt-btc-paper", "gelt-openai-costs"} {
		for _, flag := range []string{"-version", "--version"} {
			cmd := exec.CommandContext(t.Context(), filepath.Join(bin, name), flag) // #nosec G204 -- test-built binaries and fixed flags only.
			cmd.Dir, cmd.Env = work, []string{"HOME=" + work}
			out, err := cmd.CombinedOutput()
			if err != nil || string(out) != name+" v0.1.0-test (commit abc123def456)\n" {
				t.Fatalf("%s %s: %v %q", name, flag, err, out)
			}
		}
	}
	// A version-shaped filename still belongs to its original flag.
	digest := exec.CommandContext(t.Context(), filepath.Join(bin, "gelt-lifecycle"), // #nosec G204 -- test-built offline command.
		"-digest", "-period", "daily", "-as-of", "2025-01-01T00:00:00Z", "-fleet", "--version")
	digest.Dir, digest.Env = work, []string{"HOME=" + work}
	if out, err := digest.CombinedOutput(); err != nil || !json.Valid(out) {
		t.Fatalf("expected digest JSON, got %v %q", err, out)
	}
	if files, err := os.ReadDir(work); err != nil || len(files) != 0 {
		t.Fatalf("unexpected state: %v %v", files, err)
	}
}
