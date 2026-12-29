// Package archcheck checks repository source without running product programs.
package archcheck

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type sources map[string][]byte
type set map[string]bool

var roots = set{
	"gelt/cmd/gelt-attended": true, "gelt/cmd/gelt-books-fixture": true,
	"gelt/cmd/gelt-execsim": true, "gelt/cmd/gelt-lifecycle": true,
	"gelt/cmd/gelt-qualify": true, "gelt/cmd/gelt-shadow-fleet": true,
	"gelt/cmd/gelt-btc-paper": true, "gelt/cmd/gelt-openai-costs": true,
	"gelt/cmd/gelt-barbell-paper": true,
}

func git(t *testing.T, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", args...) // #nosec G204 -- fixed subcommands and validated object IDs.
	cmd.Dir = "../.."
	b, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v", args[0], err)
	}
	return b
}

func baseRevision(t *testing.T) string {
	left, right := "origin/master", "HEAD"
	// checkout@v5 checks out a synthetic merge on PRs. Do not compare
	// HEAD to itself on a push to master.
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		switch os.Getenv("GITHUB_EVENT_NAME") {
		case "pull_request":
			left, right = "HEAD^1", "HEAD^2"
		case "push":
			var event struct{ Before string }
			data, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH")) // #nosec G304 G703 -- Read-only GitHub-provided event payload path on Actions.
			if err != nil || json.Unmarshal(data, &event) != nil || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(event.Before) {
				t.Fatal("missing push base")
			}
			left = event.Before
		}
	}
	return strings.TrimSpace(string(git(t, "merge-base", left, right)))
}

func accepted(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == "testdata" || part == "vendor" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return false
		}
	}
	return strings.HasSuffix(p, ".go")
}

func readSources(t *testing.T, archive []byte) sources {
	src := sources{}
	if archive != nil {
		ar := tar.NewReader(bytes.NewReader(archive))
		for {
			h, err := ar.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if !accepted(h.Name) {
				continue
			}
			raw, err := io.ReadAll(ar)
			if err != nil {
				t.Fatal(err)
			}
			src[h.Name] = raw
		}
		return src
	}
	root := os.DirFS("../..")
	for _, tree := range []string{"cmd", "internal", "pkg"} {
		err := fs.WalkDir(root, tree, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !accepted(p) {
				return err
			}
			b, err := fs.ReadFile(root, p)
			src[p] = b
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return src
}

type graph struct {
	edges map[string]set
	main  set
}
type tree struct {
	files map[string]*ast.File
	src   sources
	pos   *token.FileSet
	graph
}

func parseTree(t *testing.T, src sources, mode parser.Mode) *tree {
	g := &tree{map[string]*ast.File{}, src, token.NewFileSet(), graph{map[string]set{}, set{}}}
	ctx := build.Default
	ctx.BuildTags = []string{"gelt_btc_paper", "gelt_openai_costs"}
	ctx.OpenFile = func(name string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(src[filepath.ToSlash(name)])), nil
	}
	for _, name := range slices.Sorted(maps.Keys(src)) {
		dir := path.Dir(name)
		active, err := ctx.MatchFile(dir, path.Base(name))
		if err != nil {
			t.Fatal(err)
		}
		p := "gelt/" + dir
		if active && g.edges[p] == nil {
			g.edges[p] = set{}
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(g.pos, name, src[name], mode|parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		g.files[name] = f
		if !active {
			continue
		}
		if f.Name.Name == "main" {
			g.main[p] = true
		}
		for _, imp := range f.Imports {
			dep, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(dep, "gelt/") {
				g.edges[p][dep] = true
			}
		}
	}
	return g
}

var packageLayers = map[string]int{
	"gelt/internal/alerts": 0, "gelt/internal/quotes": 0, "gelt/internal/journallock": 0,
	"gelt/internal/market": 1, "gelt/internal/btc": 1, "gelt/internal/catalog": 1, "gelt/internal/guard": 1,
	"gelt/internal/simulation": 2, "gelt/internal/audit": 2, "gelt/internal/barbell500": 2,

	"gelt/internal/money": 0, "gelt/internal/metrics": 0, "gelt/pkg/config": 0,
	"gelt/pkg/telemetry": 0, "gelt/pkg/reportdir": 0, "gelt/internal/buildinfo": 0,

	"gelt/pkg/rules": 1, "gelt/pkg/data": 1, "gelt/pkg/signals": 1, "gelt/pkg/pricing": 1,
	"gelt/pkg/options": 1, "gelt/pkg/options/offlinefixture": 1, "gelt/pkg/regime": 1,
	"gelt/pkg/macro": 1, "gelt/pkg/sentiment": 1, "gelt/pkg/plans": 1, "gelt/pkg/thesis": 1,

	"gelt/pkg/store": 2, "gelt/internal/accounting": 2, "gelt/internal/books": 2, "gelt/internal/options": 2,
	"gelt/internal/etfshadow": 2, "gelt/internal/execsim": 2, "gelt/pkg/strategies": 2, "gelt/pkg/strategies/offlinefixture": 2,
	"gelt/pkg/risk": 2, "gelt/pkg/portfolio": 2, "gelt/pkg/backtest": 2,

	"gelt/internal/shadowfleet": 3, "gelt/internal/lifecycle": 3, "gelt/internal/router": 3,
	"gelt/internal/brk150": 3, "gelt/internal/brk150/inventory": 3,
	"gelt/internal/brk150/sampling": 3, "gelt/pkg/shadow": 3,
	"gelt/internal/barbellpaper": 3,

	"gelt/pkg/broker": 4, "gelt/pkg/robinhood": 4, "gelt/pkg/notify": 4, "gelt/pkg/health": 4,
	"gelt/pkg/server": 4, "gelt/pkg/server/auth": 4, "gelt/pkg/ai": 4, "gelt/pkg/agent": 4,
	"gelt/pkg/orchestrator": 4, "gelt/internal/aismoke": 4, "gelt/internal/aistage1": 4,
	"gelt/internal/observer": 4, "gelt/internal/wiring": 4,
}

func layerOf(pkg string) (int, bool) {
	if strings.HasPrefix(pkg, "gelt/cmd/") {
		return 5, true
	}
	rank, ok := packageLayers[pkg]
	return rank, ok
}

// Include isolated packages and dependencies with no source vertex of their own.
func (g graph) inversions() (edges, unknown []string) {
	missing := set{}
	for from, deps := range g.edges {
		a, known := layerOf(from)
		if !known {
			missing[from] = true
		}
		for to := range deps {
			b, ok := layerOf(to)
			if !ok {
				missing[to] = true
			}
			if known && ok && a < b {
				edges = append(edges, from+" -> "+to)
			}
		}
	}
	slices.Sort(edges)
	return edges, slices.Sorted(maps.Keys(missing))
}

func newInversions(base, head []string) []string {
	budget := map[string]int{}
	for _, edge := range base {
		budget[edge]++
	}
	var added []string
	for _, edge := range head {
		budget[edge]--
		if budget[edge] < 0 {
			added = append(added, edge)
		}
	}
	return added
}

func (g graph) reachable(from set) set {
	reached := set{}
	var visit func(string)
	visit = func(p string) {
		if reached[p] {
			return
		}
		reached[p] = true
		for dep := range g.edges[p] {
			visit(dep)
		}
	}
	for r := range from {
		visit(r)
	}
	return reached
}

// TestCommandAdapters checks each tagged command independently. A different
// root linking the adapter must not mask an unbound producer in this binary.
func TestCommandAdapters(t *testing.T) {
	g := parseTree(t, readSources(t, nil), parser.ImportsOnly)
	for root := range roots {
		deps := g.reachable(set{root: true})
		for port, adapter := range map[string]string{
			"gelt/internal/alerts": "gelt/pkg/notify",
			"gelt/internal/quotes": "gelt/pkg/robinhood",
			"gelt/pkg/plans":       "gelt/pkg/risk",
		} {
			if deps[port] && !deps[adapter] {
				t.Errorf("%s uses %s without %s", root, port, adapter)
			}
		}
	}
}

func (g graph) islands() (set, int, error) {
	return g.islandsFrom(roots)
}

func (g graph) islandsFrom(expected set) (set, int, error) {
	if !maps.Equal(g.main, expected) {
		return nil, 0, fmt.Errorf("unexpected or missing command roots: %v", slices.Sorted(maps.Keys(g.main)))
	}
	reached := g.reachable(expected)
	islands := set{}
	total := 0
	for p := range g.edges {
		if strings.HasPrefix(p, "gelt/cmd/") {
			continue
		}
		total++
		if !reached[p] {
			islands[p] = true
		}
	}
	return islands, total, nil
}

func newIslands(base, head set) []string {
	var diff []string
	for p := range head {
		if !base[p] {
			diff = append(diff, p)
		}
	}
	slices.Sort(diff)
	return diff
}

var ticket = regexp.MustCompile(`^FLEET-[1-9][0-9]*$`)

func checkManifest(data string, islands set, now time.Time) error {
	seen := set{}
	for i, line := range strings.Split(data, "\n") {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 3 || !islands[fields[0]] || seen[fields[0]] || !ticket.MatchString(fields[1]) || len(seen) >= 3 {
			return fmt.Errorf("invalid, stale, duplicate or over-cap wiring debt row %d", i+1)
		}
		until, err := time.Parse(time.DateOnly, fields[2])
		if err != nil || !now.Before(until) {
			return fmt.Errorf("invalid or expired wiring debt row %d", i+1)
		}
		seen[fields[0]] = true
	}
	return nil
}

func analyze(g *tree) []finding {
	s := scan{tree: g, Info: resolve(g)}
	return s.check()
}

func TestArchitecture(t *testing.T) {
	base := baseRevision(t)
	// Overlap local parsing and Git object reads. Join before comparing.
	var archive bytes.Buffer
	cmd := exec.Command("git", "archive", "--format=tar", base, "--", "cmd/*.go", "internal/*.go", "pkg/*.go") // #nosec G204 -- base is git merge-base output.
	cmd.Dir = "../.."
	cmd.Stdout = &archive
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	head := readSources(t, nil)
	now := parseTree(t, head, 0)
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	old := readSources(t, archive.Bytes())
	prior := now
	if !maps.EqualFunc(old, head, bytes.Equal) {
		prior = parseTree(t, old, parser.ImportsOnly)
	}
	started := time.Now()
	upward, unknown := now.inversions()
	if len(unknown) > 0 {
		t.Fatalf("LAYER unclassified=%d %v", len(unknown), unknown)
	}
	previous, _ := prior.inversions()
	added := newInversions(previous, upward)
	t.Logf("LAYER base=%s unclassified=0 pre-existing=%v current=%v new=%v elapsed=%s", base, previous, upward, added, time.Since(started))
	for _, edge := range added {
		t.Errorf("NEW LAYER %s", edge)
	}
	// Only the historical tree may predate the new Paper command.
	baseRoots := maps.Clone(roots)
	if _, present := prior.edges["gelt/cmd/gelt-barbell-paper"]; !present {
		delete(baseRoots, "gelt/cmd/gelt-barbell-paper")
	}
	oldDebt, oldTotal, err := prior.islandsFrom(baseRoots)
	if err != nil {
		t.Fatal(err)
	}
	debt, total, err := now.islands()
	if err != nil {
		t.Fatal(err)
	}
	diff := newIslands(oldDebt, debt)
	reached := total - len(debt)
	if total == 0 || reached*100 < total*96 {
		t.Errorf("G reachability %d/%d below 96%% minimum", reached, total)
	}
	t.Logf("G base=%s reached=%d/%d pre-existing=%v current=%d/%d islands=%d new=%v", base, oldTotal-len(oldDebt), oldTotal, slices.Sorted(maps.Keys(oldDebt)), reached, total, len(debt), diff)
	for _, p := range diff {
		testOnly := true
		for name := range now.files {
			if "gelt/"+path.Dir(name) == p {
				testOnly = false
				break
			}
		}
		t.Logf("G %s test-only=%t", p, testOnly)
	}
	if len(diff) > 0 {
		t.Errorf("G new island(s): %v", diff)
	}
	manifest, err := os.ReadFile("../../testdata/wiring_debt.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkManifest(string(manifest), debt, time.Now().UTC()); err != nil {
		t.Error(err)
	}
	current := analyze(now)
	baseline := current
	if !sameProduction(head, old) {
		baseline = analyze(parseTree(t, old, 0))
	}
	counts := map[string]int{}
	budget := map[string]int{}
	for _, f := range baseline {
		budget[f.key()]++
	}
	for _, f := range current {
		counts[f.rule]++
		budget[f.key()]--
		if budget[f.key()] < 0 {
			t.Errorf("NEW %s %s:%d %s %s", f.rule, f.file, f.line, f.scope, f.detail)
		} else {
			t.Logf("debt %s %s:%d %s %s", f.rule, f.file, f.line, f.scope, f.detail)
		}
	}
	for _, r := range []string{"M1", "M2", "W", "17", "L"} {
		t.Logf("%s findings=%d", r, counts[r])
	}
}

func sameProduction(a, b sources) bool {
	for _, pair := range [][2]sources{{a, b}, {b, a}} {
		for p, raw := range pair[0] {
			if !strings.HasSuffix(p, "_test.go") && !bytes.Equal(raw, pair[1][p]) {
				return false
			}
		}
	}
	return true
}
