//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"gelt/internal/money"
	"gelt/internal/options"
)

func debitCreditInput(t *testing.T, missing bool) string {
	t.Helper()
	path := rollBenchFixtureFile(t, missing)
	raw, err := gateRead(path)
	if err != nil {
		t.Fatal(err)
	}
	// Fit the paired credit collateral under $250.
	raw = bytes.ReplaceAll(raw, []byte("C00105000"), []byte("C00102000"))
	raw = bytes.ReplaceAll(raw, []byte(`"SPY":"101"`), []byte(`"SPY":"100.25"`))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDebitCreditBenchCLI(t *testing.T) {
	dir := privateReplayDir(t)
	input := debitCreditInput(t, false)
	path, md := filepath.Join(dir, "report.json"), filepath.Join(dir, "report.md")
	args := []string{"-op", optionsDebitCreditBenchOp, "-fixture", input, "-out", path, "-markdown", md}
	raw := runOperatorCLI(t, 0, args...)
	var r options.DebitCreditReport
	if err := json.Unmarshal(raw, &r); err != nil || r.Schema != "gelt.options.debit_credit_bench.v1" ||
		r.CloseDTE != 2 || !r.Synthetic || !r.Tier3Locked || r.LiveAllocated != "0.00" || r.OptionsLiveUnlockUSD != "2500.00" ||
		r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Aggregate.Debit.Net != money.MustParse("22.38") || r.Aggregate.Credit.Net != money.MustParse("-67.62") {
		t.Fatal(err, string(raw))
	}
	root := watchTestRoot(t, dir)
	data, err := readPrivate(root, "report.json", snapshotLimit)
	if err != nil || !bytes.Equal(raw, data) || !bytes.HasSuffix(raw, []byte("\n")) ||
		!bytes.Equal(raw, runOperatorCLI(t, 0, "-fixture", input, "--op="+optionsDebitCreditBenchOp, "-close-dte=2")) {
		t.Fatal("unstable or nonprivate JSON", err)
	}
	table, err := readPrivate(root, "report.md", snapshotLimit)
	if err != nil || !bytes.Equal(table, debitCreditMarkdown(r)) || !bytes.Contains(table, []byte("No fill evidence")) ||
		!bytes.Contains(table, []byte("| SPY | Debit | 22.38 | 20 | 2.62 | 52.62 |")) ||
		!bytes.Contains(table, []byte("| ALL | Credit | -67.62 | 20 | 2.62 | 202.62 |")) {
		t.Fatal(err, string(table))
	}
	if len(runOperatorCLI(t, 1, args...)) != 0 || len(runOperatorCLI(t, 1, append(args[:4:4], "-markdown", md)...)) != 0 {
		t.Fatal("overwrote report")
	}
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "blocked"}, {"-mode", "live-forward"}} {
		if len(runOperatorCLI(t, 1, append(args[:4:4], extra...)...)) != 0 {
			t.Fatal(extra)
		}
	}
}

func TestDebitCreditBenchCLIRefusals(t *testing.T) {
	dir := privateReplayDir(t)
	input := debitCreditInput(t, false)
	path := filepath.Join(dir, "out.json")
	args := []string{"-op", optionsDebitCreditBenchOp, "-fixture", input, "-out", path}
	reject := func(a []string) {
		t.Helper()
		var out bytes.Buffer
		if optionsDebitCreditBench(a, &out) == nil || out.Len() != 0 {
			t.Fatal("accepted", a)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("published on refusal", err)
		}
	}
	for _, arg := range []string{"-fee=0", "-close-dte=1", "-close-dte=02", "-close-dte=45", "--", "extra", "-markdown=relative.md", "-fixture=" + input} {
		reject(append(slices.Clone(args), arg))
	}
	link := filepath.Join(dir, "alias.json")
	fifo := filepath.Join(dir, "pipe.json")
	parent := filepath.Join(dir, "parent")
	if os.Symlink(input, link) != nil || os.Symlink(filepath.Dir(input), parent) != nil || syscall.Mkfifo(fifo, 0600) != nil {
		t.Fatal("fixture setup")
	}
	for _, bad := range []string{debitCreditInput(t, true), link, fifo, filepath.Join(parent, filepath.Base(input)), "relative.json"} {
		a := slices.Clone(args)
		a[3] = bad
		reject(a)
	}
	if err := os.Chmod(input, 0644); err != nil { // #nosec G302 -- deliberately invalid fixture mode
		t.Fatal(err)
	}
	reject(args)
	if os.Chmod(input, 0600) != nil || os.Link(input, filepath.Join(dir, "hard.json")) != nil {
		t.Fatal("hardlink setup")
	}
	reject(args)
}
