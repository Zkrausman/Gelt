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
