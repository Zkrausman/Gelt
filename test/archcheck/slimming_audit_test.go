package archcheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/build"
	"go/parser"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type slimmingCommand struct {
	Packages         int  `json:"packages"`
	GoFiles          int  `json:"go_files"`
	Barbell          bool `json:"barbell500"`
	QuarantinedFiles *int `json:"quarantined_files"`
}

type slimmingProfile struct {
	GraphSHA string                     `json:"graph_sha256"`
	Commands map[string]slimmingCommand `json:"commands"`
}

type slimmingReceipt struct {
	Schema       string              `json:"schema"`
	Locked       bool                `json:"tier3_locked"`
	Debt         *int                `json:"wiring_debt_rows"`
	Inversions   *int                `json:"layer_inversions"`
	Quarantine   map[string][]string `json:"quarantine"`
	Default      slimmingProfile     `json:"default"`
	Legacy       slimmingProfile     `json:"legacy_batches"`
	Architecture struct {
		GraphSHA  string   `json:"graph_sha256"`
		Roots     int      `json:"roots"`
		Libraries int      `json:"libraries"`
		Islands   []string `json:"islands"`
	} `json:"architecture"`
}

func readSlimmingReceipt(t *testing.T) slimmingReceipt {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("python3", "-IS", "ops/fleet/binary_slimming_audit.py", "--out-dir", dir) // #nosec G204 -- fixed script and test-owned output.
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("slimming CLI: %v %s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, "core-binary-slimming.seal.json")) // #nosec G304 -- private test output.
	if err != nil {
		t.Fatal(err)
	}
	var seal struct {
		Receipt json.RawMessage `json:"receipt"`
		SHA     string          `json:"sha256"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&seal); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(seal.Receipt)) != seal.SHA {
		t.Fatal("receipt digest mismatch")
	}
	var result slimmingReceipt
	decoder = json.NewDecoder(bytes.NewReader(seal.Receipt))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

// Derive the actual production file delta with go/build independently
// of the Python inventory and go list. Ignore test-only source selection.
func slimmingDelta(t *testing.T, pkg string) []string {
	t.Helper()
	dir := filepath.Join("../..", strings.TrimPrefix(pkg, "gelt/"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	plain, tagged := build.Default, build.Default
	plain.BuildTags = nil
	tagged.BuildTags = []string{"legacy_batches"}
	var added []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		before, err := plain.MatchFile(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		after, err := tagged.MatchFile(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		if after && !before {
			added = append(added, name)
		}
	}
	return added
}

func TestSlimmingAudit(t *testing.T) {
	result := readSlimmingReceipt(t)
	if result.Schema != "gelt.core-binary-slimming.v1" || !result.Locked ||
		result.Debt == nil || *result.Debt != 0 || result.Inversions == nil || *result.Inversions != 0 {
		t.Fatal("invalid receipt or nonzero guard counts")
	}
	tree := parseTree(t, readSources(t, nil), parser.ImportsOnly)
	if edges, unknown := tree.inversions(); len(edges)+len(unknown) != 0 {
		t.Fatalf("inversions=%v unknown=%v", edges, unknown)
	}
	islands, total, err := tree.islands()
	if err != nil {
		t.Fatal(err)
	}
	a := result.Architecture
	if a.Roots != len(roots) || a.Libraries != total || !slices.Equal(a.Islands, slices.Sorted(maps.Keys(islands))) {
		t.Fatalf("architecture mismatch: %+v", a)
	}
	const barbell = "gelt/internal/barbell500"
	const qualify = "gelt/cmd/gelt-qualify"
	if len(result.Quarantine) != 2 {
		t.Fatal("unexpected quarantine package count")
	}
	for pkg, want := range map[string]int{barbell: 14, qualify: 18} {
		files := slimmingDelta(t, pkg)
		if len(files) != want || !slices.Equal(files, result.Quarantine[pkg]) {
			t.Fatalf("unexpected %s delta: %v", pkg, files)
		}
	}
	commands := []string{"gelt/cmd/gelt-shadow-fleet", "gelt/cmd/gelt-barbell-paper",
		"gelt/cmd/gelt-lifecycle", "gelt/cmd/gelt-execsim", qualify}
	if len(result.Default.Commands) != len(commands) || len(result.Legacy.Commands) != len(commands) ||
		result.Default.GraphSHA == result.Legacy.GraphSHA {
		t.Fatal("missing commands or indistinguishable graphs")
	}
	for _, name := range commands {
		before, after := result.Default.Commands[name], result.Legacy.Commands[name]
		if !before.Barbell || !after.Barbell || before.QuarantinedFiles == nil || *before.QuarantinedFiles != 0 {
			t.Fatalf("%s: missing positive control or default leak", name)
		}
		added, removed := 14, 0
		if name == qualify {
			added, removed = 32, 1 // Replaces the disabled dispatcher.
		}
		if after.QuarantinedFiles == nil || *after.QuarantinedFiles != added ||
			before.Packages == 0 || before.Packages != after.Packages || after.GoFiles-before.GoFiles != added-removed {
			t.Fatalf("%s: inconsistent selection before=%+v after=%+v", name, before, after)
		}
		t.Logf("%s packages=%d source files default=%d legacy=%d", name, before.Packages, before.GoFiles, after.GoFiles)
	}
}

// Run the real CLI in a minimal module. Keep all 32 tagged filenames and
// both default targets selected throughout, including on the clean control.
func TestSlimmingAuditDeclarationRelocation(t *testing.T) {
	dir := t.TempDir()
	fixture, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fixture.Close(); err != nil {
			t.Error(err)
		}
	})
	write := func(name, source string) {
		t.Helper()
		if err := fixture.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := fixture.WriteFile(name, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const script = "ops/fleet/binary_slimming_audit.py"
	for _, name := range []string{script, "test/archcheck/graph_test.go", "cmd/gelt-qualify/legacy_dispatch_disabled.go"} {
		src, err := os.ReadFile(filepath.Join("../..", name)) // #nosec G304 -- fixed repository paths.
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(src))
	}
	write("go.mod", "module gelt\n\ngo 1.26.0\n")
	write("testdata/wiring_debt.txt", "")
	write("pkg/config/core.go", "package config\n")
	const command = "package main\nimport _ \"gelt/internal/barbell500\"\nfunc main() {}\n"
	for root := range roots {
		write(strings.TrimPrefix(root, "gelt/")+"/core.go", command)
	}
	const barbell = "internal/barbell500/"
	const qualify = "cmd/gelt-qualify/"
	const tagged = "//go:build legacy_batches\n\n"
	for pkg, header := range map[string]string{barbell: "package barbell500\n", qualify: "package main\n"} {
		for _, name := range slimmingDelta(t, "gelt/"+strings.TrimSuffix(pkg, "/")) {
			write(pkg+name, tagged+header)
		}
	}
	const safe = `package barbell500
// func CryptoDeadbandScreen() {}
type unrelated struct{ batch45 string }
func (unrelated) signedTiers() {}
func local() { consensus := "type CryptoDeadbandReport struct{}"; _ = consensus }
`
	const screen = "func CryptoDeadbandScreen() {}\n"
	const original = tagged + "package barbell500\n"
	write(barbell+"crypto_deadband.go", original+screen)
	write(barbell+"policy.go", "package barbell500\ntype pathPolicy struct{}\ntype alias = pathPolicy\ntype next = alias\n")
	write(barbell+"core.go", safe)
	write(qualify+"batch45_cmd.go", tagged+"package main\nvar first, freshTagged = 1, 2\n")
	run := func(leak bool) {
		t.Helper()
		out := t.TempDir()
		cmd := exec.Command("python3", "-IS", script, "--out-dir", out) // #nosec G204 -- fixed audit, test-owned directory.
		cmd.Dir = dir
		data, err := cmd.CombinedOutput()
		entries, readErr := os.ReadDir(out)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if leak {
			if err == nil || string(data) != "SYMBOL_LEAK_REFUSED\n" || len(entries) != 0 {
				t.Fatalf("expected refusal without receipt, got %v %q %v", err, data, entries)
			}
		} else if err != nil || len(data) != 0 || len(entries) != 1 {
			t.Fatalf("clean control: %v %q %v", err, data, entries)
		}
	}
	run(false)
	write(barbell+"crypto_deadband.go", original)
	write(barbell+"core.go", safe+screen)
	run(true) // Real move, no duplicate survives on the tagged side.
	write(barbell+"core.go", safe+"func (*next) signedTiers() {}\n")
	run(true) // The receiver aliases pathPolicy through a different default file.
	write(barbell+"core.go", safe)
	write("pkg/config/core.go", "package config\nconst (other, freshTagged = 3, 4)\n")
	run(true) // New tagged name copied into another default package.
}
