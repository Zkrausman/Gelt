//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
	"gelt/internal/options"
)

func rollBenchFixtureFile(t *testing.T, missing bool) string {
	t.Helper()
	var rows []string
	for _, day := range []int{7, 10, 11, 12, 13, 14, 18, 19} {
		at := fmt.Sprintf("2025-02-%02dT15:30:00Z", day)
		bid, ask, wing := "1.40", "1.50", "105"
		if day == 19 {
			bid, ask = "1.80", "2.00"
			if missing {
				wing = "110"
			}
		}
		rows = append(rows, fmt.Sprintf(`{"at":%q,"quotes":[
 {"symbol":"SPY250221C00100000","bid":%q,"ask":%q,"timestamp":%q},
 {"symbol":"SPY250221C00%s000","bid":"1","ask":"1.05","timestamp":%q}]}`, at, bid, ask, at, wing, at))
	}
	const terms = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	body := fmt.Sprintf(`{"status":"NOT_QUALIFIED","route":"ROUTE_SHADOW_ONLY","tier3_locked":true,
 "options_live_unlock_usd":"2500.00","live_allocated":"0.00","synthetic":true,
 "initial_cash_usd":"500","spots":{"SPY":"101"},
 "contract_terms":{"SPY250221C00100000":%s,"SPY250221C00105000":%s,"SPY250221C00110000":%s},
 "observations":[%s]}`, terms, terms, terms, strings.Join(rows, ","))
	path := filepath.Join(privateReplayDir(t), "bench.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRollBenchCLI(t *testing.T) {
	dir := privateReplayDir(t)
	input := rollBenchFixtureFile(t, false)
	path, md := filepath.Join(dir, "grid.json"), filepath.Join(dir, "grid.md")
	args := []string{"-op", optionsRollBenchOp, "-fixture", input, "-out", path, "-markdown", md}
	raw := runOperatorCLI(t, 0, args...)
	var r options.RollBenchReport
	if err := json.Unmarshal(raw, &r); err != nil || r.Schema != "gelt.options.roll_bench.v1" || !r.Synthetic ||
		r.Grid[0].Net != money.MustParse("22.38") || r.Grid[1].Net != money.MustParse("-17.62") ||
		r.Grid[8].Availability != nil || !r.Tier3Locked || r.LiveAllocated != "0.00" || r.OptionsLiveUnlockUSD != "2500.00" ||
		r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" {
		t.Fatal(err, string(raw))
	}
	for _, name := range []string{path, md} {
		info, err := os.Lstat(name)
		if err != nil || info.Mode() != 0600 {
			t.Fatal("not private", name, err)
		}
	}
	root := watchTestRoot(t, dir)
	data, err := readPrivate(root, "grid.json", snapshotLimit)
	if err != nil || !bytes.Equal(raw, data) || !bytes.HasSuffix(raw, []byte("\n")) {
		t.Fatal(err)
	}
	summary, err := readPrivate(root, "grid.md", snapshotLimit)
	if err != nil || !bytes.Equal(summary, rollBenchMarkdown(r)) || !bytes.Contains(summary, []byte("No fill evidence")) ||
		!bytes.Contains(summary, []byte("14–21 | 2 | 22.38 | 20 | 2.62 | 3.262000 | 1 | 1 | 0")) ||
		!bytes.Contains(summary, []byte("30–45 | 7 | 0 | 0 | 0 | 0.000000 | — | — | 0")) {
		t.Fatal(err, string(summary))
	}
	if repeat := runOperatorCLI(t, 0, "-fixture", input, "--op="+optionsRollBenchOp); !bytes.Equal(repeat, raw) {
		t.Fatal("unstable stdout")
	}
	if len(runOperatorCLI(t, 1, args...)) != 0 || len(runOperatorCLI(t, 1, append(args[:4:4], "-markdown", md)...)) != 0 {
		t.Fatal("overwrote an existing report")
	}
}

func TestRollBenchCLIRefusals(t *testing.T) {
	dir := privateReplayDir(t)
	input := rollBenchFixtureFile(t, false)
	path := filepath.Join(dir, "out.json")
	base := []string{"-op", optionsRollBenchOp, "-fixture", input, "-out", path}
	reject := func(args []string) {
		t.Helper()
		var out bytes.Buffer
		if optionsRollBench(args, &out) == nil || out.Len() != 0 {
			t.Fatal("accepted", args)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("published on rejection", err)
		}
	}
	for _, bad := range [][]string{{"-op", "collect-options"}, {"-env-file", "blocked"}, {"-watch-file", "blocked"}, {"-mode", "live-forward"}, {"-paper"}} {
		if len(runOperatorCLI(t, 1, append(slices.Clone(base), bad...)...)) != 0 {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"-fee=0", "-close-dte=3", "-entry-dte=10", "--", "extra", "-markdown=relative.md"} {
		reject(append(slices.Clone(base), bad))
	}
	for i := 0; i < len(base); i += 2 {
		reject(append(slices.Clone(base), base[i:i+2]...))
	}
	reject(base[:2])
	badPath := func(name string) {
		a := slices.Clone(base)
		a[3] = name
		reject(a)
	}
	badPath(rollBenchFixtureFile(t, true))
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(input, link); err != nil {
		t.Fatal(err)
	}
	badPath(link)
	parent := filepath.Join(dir, "alias")
	if err := os.Symlink(filepath.Dir(input), parent); err != nil {
		t.Fatal(err)
	}
	badPath(filepath.Join(parent, filepath.Base(input)))
	if err := os.Chmod(input, 0644); err != nil { // #nosec G302 -- intentionally unsafe synthetic fixture
		t.Fatal(err)
	}
	reject(base)
	if err := os.Chmod(input, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(input, filepath.Join(dir, "hard.json")); err != nil {
		t.Fatal(err)
	}
	reject(base)
}
