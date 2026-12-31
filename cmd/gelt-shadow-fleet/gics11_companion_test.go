//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"testing"
)

func TestGICS11Universe(t *testing.T) {
	for _, symbol := range []string{
		"XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE",
		"XLU", "XLV", "XLY", "GLD", "IEF", "TLT", "BIL", "SPY",
	} {
		r, err := gics11Forward("synthetic", []string{"2025-09-11,500,275," + symbol + "=225"})
		if err != nil || len(r.Frames) != 1 || r.Frames[0].Targets[symbol] != "225.00" ||
			r.Frames[0].Remaining != "50.00" || r.Frames[0].Halted {
			t.Fatalf("%s: %+v %v", symbol, r, err)
		}
	}
}

func TestGICS11Limits(t *testing.T) {
	for _, bad := range []string{
		"500,275,QQQ=100", "500,275,XLK=100,AAPL=100", "500,275,spy=100", "500,275, SPY=100",
		"500,275,BIL=100,BIL=100", "500,275,BIL=100,TLT=100,XLF=100", "500,275,XLY=99.99",
		"500,300,XLF=225.01", "500,300,XLF=125.01,GLD=100", "500,274.99,XLF=125,GLD=100",
		"500,49.99", "500,500.01", "500,275,GLD=100.001", "500,275,GLD=1e2",
		"500,275,SPY=-100", "500,275,SPY", "500,275,", "NaN,275", "500,Inf", "425.001,100", "500",
	} {
		if _, err := gics11Forward("synthetic", []string{"2025-09-12," + bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, bad := range []string{"2025-02-29", "2025-09-12T00:00:00Z", "2025-09-10", "2025-09-11"} {
		if _, err := gics11Forward("synthetic", []string{"2025-09-11,500,50", bad + ",500,50"}); err == nil {
			t.Errorf("accepted date %s", bad)
		}
	}
}

func TestGICS11Drawdown(t *testing.T) {
	for _, equity := range []string{"425.00", "424.99"} {
		r, err := gics11Forward("synthetic", []string{"2025-09-11," + equity + ",275,SPY=225"})
		if err != nil || len(r.Frames) != 1 || !r.Frames[0].Halted || r.Frames[0].Allocated != "0.00" {
			t.Fatalf("breaker at %s: %+v %v", equity, r, err)
		}
	}
	r, err := gics11Forward("synthetic", []string{
		"2025-09-10,600,50", "2025-09-11,510.01,150,SPY=100", "2025-09-12,510,150,SPY=100",
	})
	if err != nil || len(r.Frames) != 3 {
		t.Fatal(r, err)
	}
	if r.Frames[0].Allocated != "0.00" || r.Frames[1].Halted || r.Frames[1].Remaining != "50.00" ||
		r.Frames[2].Peak != "600.00" || !r.Frames[2].Halted || r.Frames[2].Allocated != "0.00" {
		t.Fatalf("15%% from peak: %+v", r.Frames)
	}
}

func TestGICS11CLI(t *testing.T) {
	args := []string{
		"--op=simulate-gics11-forward", "-source", "synthetic",
		"-frame", "2025-09-10,425.01,275,XLK=112.51,BIL=112.49",
		"-frame", "2025-09-11,425,275,GLD=225",
		"-frame", "2025-09-12,424.99,275,XLV=100",
		"-frame", "2025-09-15,501,275,SPY=225",
	}
	out := runOperatorCLI(t, 0, args...)
	args[4] = "2025-09-10,425.01,275.00,BIL=112.49,XLK=112.51"
	if !bytes.Equal(out, runOperatorCLI(t, 0, args...)) {
		t.Fatal("equivalent targets produced different receipts")
	}
	var r gics11Receipt
	if err := json.Unmarshal(out, &r); err != nil || r.Schema != "gelt.gics11.forward.v1" ||
		r.Route != "ROUTE_SHADOW_ONLY" || !r.Tier3Locked || r.Status != "NOT_QUALIFIED" ||
		r.Source != "synthetic" || r.Cap != "225.00" || r.Reserve != "50.00" ||
		r.Breaker != "425.00" || len(r.Frames) != 4 {
		t.Fatal(string(out), err)
	}
	f := r.Frames[0]
	if f.Halted || f.Date != "2025-09-10" || f.Equity != "425.01" || f.Cash != "275.00" ||
		f.Allocated != "225.00" || f.Remaining != "50.00" ||
		!maps.Equal(f.Targets, map[string]string{"XLK": "112.51", "BIL": "112.49"}) {
		t.Fatal(f)
	}
	for _, f := range r.Frames[1:] {
		if !f.Halted || f.Allocated != "0.00" || len(f.Targets) != 0 || len(f.Requested) != 1 || f.Remaining != f.Cash {
			t.Fatalf("breaker did not stay flat: %+v", f)
		}
	}
}

func TestGICS11JournalRedirect(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	journal, err := root.OpenFile("fixture.jsonl", os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = journal.Close() }()
	const original = "{}\n"
	if _, err := journal.WriteString(original); err != nil {
		t.Fatal(err)
	}
	// Mixed operations must retain verify-journal's regular-file stderr guard.
	cmd := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestReplayCLI$", "--",
		"-op", "verify-journal", "-journal", "fixture.jsonl", "-op", "simulate-gics11-forward")
	cmd.Dir = dir
	cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1"}
	cmd.Stderr = journal
	out, err := cmd.Output()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || len(out) != 0 {
		t.Fatalf("mixed operations: %v %s", err, out)
	}
	if info, err := journal.Stat(); err != nil || info.Size() != int64(len(original)) {
		t.Fatalf("diagnostic appended to journal: %v %v", info, err)
	}
}

func TestGICS11CLIRefusals(t *testing.T) {
	const op = "simulate-gics11-forward"
	const frame = "-frame=2025-09-11,500,275,XLK=225"
	for _, args := range [][]string{
		{frame}, {"-source=historical", frame}, {"-source=forward", frame},
		{"-source=historical", "-source=synthetic", frame}, {"-source=synthetic"},
		{"-source=synthetic", "-frame=2025-09-11,425,275", "-frame=2025-09-12,500,275,AAPL=225"},
		{"-source=synthetic", frame, "-frame=2025-09-12,500,275,SPY=225.01"},
		{"-source=synthetic", frame, "-frame=2025-09-12,500,274.99,SPY=225"},
	} {
		if out := runOperatorCLI(t, 1, append([]string{"-op", op}, args...)...); len(out) != 0 {
			t.Fatalf("partial receipt for %v", args)
		}
	}
	for _, extra := range []string{
		"-op=collect-etf-bars", "--op=" + op, "-mode=live-forward", "-paper", "-spine",
		"-tier3_locked=false", "-route=live", "-tape=fixture", "-env-file=fixture", "-out=fixture", "--", "extra",
	} {
		if out := runOperatorCLI(t, 1, "-op", op, "-source=synthetic", frame, extra); len(out) != 0 {
			t.Fatalf("receipt with %s", extra)
		}
	}
}
