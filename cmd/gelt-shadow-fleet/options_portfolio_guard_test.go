//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"gelt/internal/money"
	"gelt/internal/options"
)

func TestPortfolioGuardCLI(t *testing.T) {
	// A single synthetic observation in collector order. No credentials,
	// market data files or collector calls are needed by the child process.
	const fixture = `{
		"status":"NOT_QUALIFIED","route":"ROUTE_SHADOW_ONLY","tier3_locked":true,
		"options_live_unlock_usd":"2500.00","live_allocated":"0.00","synthetic":true,
		"initial_cash_usd":"500","spots":{"SPY":"100","QQQ":"100"},
		"contract_terms":{
			"QQQ250221C00100000":{"multiplier":"100","deliverable_shares":"100","adjusted":false},
			"QQQ250221C00100500":{"multiplier":"100","deliverable_shares":"100","adjusted":false},
			"SPY250221C00100000":{"multiplier":"100","deliverable_shares":"100","adjusted":false},
			"SPY250221C00100500":{"multiplier":"100","deliverable_shares":"100","adjusted":false}
		},
		"observations":[{"at":"2025-02-07T15:30:00Z","quotes":[
			{"symbol":"QQQ250221C00100000","bid":"1.21","ask":"1.25","timestamp":"2025-02-07T15:30:00Z"},
			{"symbol":"QQQ250221C00100500","bid":"1.00","ask":"1.05","timestamp":"2025-02-07T15:30:00Z"},
			{"symbol":"SPY250221C00100000","bid":"1.21","ask":"1.25","timestamp":"2025-02-07T15:30:00Z"},
			{"symbol":"SPY250221C00100500","bid":"1.00","ask":"1.05","timestamp":"2025-02-07T15:30:00Z"}
		]}]
	}`
	dir := privateReplayDir(t)
	input := filepath.Join(dir, "fixture.json")
	if err := os.WriteFile(input, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	path, md := filepath.Join(dir, "guard.json"), filepath.Join(dir, "guard.md")
	args := []string{"-op", "options-portfolio-guard", "-fixture", input, "-out", path, "-markdown", md}
	out := runOperatorCLI(t, 0, args...)
	var r options.PortfolioGuardReport
	if err := json.Unmarshal(out, &r); err != nil || r.Schema != "gelt.options.portfolio_guard.v1" ||
		r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" || !r.Tier3Locked ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" || !r.Synthetic ||
		r.CloseDTE != 2 || len(r.Snapshots) != 1 {
		t.Fatal(err, string(out))
	}
	s := r.Snapshots[0]
	if s.Cap != money.Int(75) || s.Verdict != "REJECT" || s.Open != 1 || s.Collateral != money.MustParse("52.62") ||
		s.Free != money.MustParse("447.38") || s.MaxLoss != money.MustParse("36.62") ||
		len(s.Candidates) != 2 || s.Candidates[0].Root != "QQQ" || s.Candidates[0].Verdict != "PASS" ||
		s.Candidates[1].Root != "SPY" || s.Candidates[1].Reason != "collateral_cap" {
		t.Fatal(s)
	}
	data, err := gateRead(path)
	if err != nil || !bytes.Equal(data, out) || !bytes.HasSuffix(out, []byte("\n")) ||
		!bytes.Equal(out, runOperatorCLI(t, 0, "-fixture", input, "--op="+optionsPortfolioGuardOp, "-close-dte=2")) {
		t.Fatal("unstable or nonprivate report", err)
	}
	summary, err := gateRead(md)
	if err != nil || !bytes.Equal(summary, portfolioGuardMarkdown(r)) ||
		!bytes.Contains(summary, []byte("| 2025-02-07 | REJECT | 1 | 75 | 52.62 | 36.62 | 447.38 | 0 |")) ||
		!bytes.Contains(summary, []byte("NOT_QUALIFIED · ROUTE_SHADOW_ONLY")) {
		t.Fatal(err, string(summary))
	}
	if len(runOperatorCLI(t, 1, args...)) != 0 || len(runOperatorCLI(t, 1, append(args[:4:4], "-markdown", md)...)) != 0 {
		t.Fatal("overwrote an existing report")
	}
	// Malformed evidence is a command error even without requested files.
	bad := strings.Replace(fixture, "2500.00", "2500", 1)
	if err := os.WriteFile(input, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if len(runOperatorCLI(t, 1, args[:4]...)) != 0 {
		t.Fatal("unlocked output")
	}
}

func TestPortfolioGuardCLIRefusals(t *testing.T) {
	dir := privateReplayDir(t)
	input := debitCreditInput(t, false)
	path := filepath.Join(dir, "out.json")
	base := []string{"-op", optionsPortfolioGuardOp, "-fixture", input, "-out", path}
	reject := func(args []string) {
		t.Helper()
		var out bytes.Buffer
		if optionsPortfolioGuard(args, &out) == nil || out.Len() != 0 {
			t.Fatal("accepted", args)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("published on refusal", err)
		}
	}
	for _, extra := range [][]string{
		{"-op", "collect-options"}, {"-env-file", "blocked"}, {"-mode", "live-forward"}, {"-fee=0"},
		{"-close-dte=1"}, {"-close-dte=02"}, {"-close-dte=45"}, {"-cap=250"}, {"--"}, {"extra"},
		{"-fixture", input}, {"-markdown=relative.md"}, {"-markdown=" + filepath.Join(dir, ".hidden.md")},
	} {
		reject(append(slices.Clone(base), extra...))
	}
	link, fifo, parent := filepath.Join(dir, "link.json"), filepath.Join(dir, "pipe.json"), filepath.Join(dir, "parent")
	if os.Symlink(input, link) != nil || os.Symlink(filepath.Dir(input), parent) != nil || syscall.Mkfifo(fifo, 0600) != nil {
		t.Fatal("setup")
	}
	for _, bad := range []string{link, fifo, filepath.Join(parent, filepath.Base(input)), "relative.json", path, filepath.Join(dir, ".env.json")} {
		a := slices.Clone(base)
		a[3] = bad
		reject(a)
	}
	if err := os.Chmod(input, 0644); err != nil { // #nosec G302 -- deliberately invalid fixture mode
		t.Fatal(err)
	}
	reject(base)
	if os.Chmod(input, 0600) != nil || os.Link(input, filepath.Join(dir, "hard.json")) != nil {
		t.Fatal("hardlink setup")
	}
	reject(base)
}

func TestPortfolioGuardCLIDeadline(t *testing.T) {
	input := debitCreditInput(t, false)
	raw, err := gateRead(input)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"synthetic":true`), []byte(`"synthetic":true,"sides":{"SPY":"debit"}`), 1)
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var r options.PortfolioGuardReport
	out := runOperatorCLI(t, 0, "-op", optionsPortfolioGuardOp, "-fixture", input, "-close-dte", "5")
	if err := json.Unmarshal(out, &r); err != nil || len(r.Snapshots) != 8 || r.CloseDTE != 5 {
		t.Fatal(err, string(out))
	}
	exit := r.Snapshots[5]
	if exit.Cap != money.MustParse("72.357") || exit.Free != money.MustParse("482.38") || exit.Open != 0 || exit.Candidates[0].Reason != "forced_close" ||
		*exit.Candidates[0].CloseDTE != 7 || exit.Candidates[0].Side != "debit" {
		t.Fatal(exit)
	}
}
