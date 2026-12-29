//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gelt/internal/money"
	"gelt/internal/options"
)

func forwardLedgerArgs(dir, path string) []string {
	return []string{"-op", "options-forward-ledger", "-dir", dir, "-out", path, "-roots", "SPY", "-spots", "SPY=101",
		"-cash", "2499.99", "-fee", "0.65", "-close-dte", "2"}
}

func TestOptionsForwardLedgerCLI(t *testing.T) {
	first, rest, dest := privateReplayDir(t), privateReplayDir(t), privateReplayDir(t)
	writeReplayDay(t, first, 15, "00:00:00")
	for _, day := range []int{19, 18, 14, 13, 12, 11, 10, 7} {
		writeReplayDay(t, rest, 21-day, "00:00:00")
	}
	path := filepath.Join(dest, "report.json")
	args := append(forwardLedgerArgs(first, path), "-dir", rest)
	raw := runOperatorCLI(t, 0, args...)
	var r options.ForwardLedger
	if err := json.Unmarshal(raw, &r); err != nil || r.Realized != money.Int(40) || r.LiveAllocated != "0.00" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.Status != "NOT_QUALIFIED" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Open != 0 || r.Closed != 1 || r.FlattenedAtDTE2 != 1 || len(r.Sessions) != 9 {
		t.Fatal(err, string(raw))
	}
	data, err := readPrivate(watchTestRoot(t, dest), "report.json", forwardLimit)
	if err != nil || !bytes.Equal(data, raw) {
		t.Fatal("artifact differs from stdout", err)
	}
	before, err := os.Lstat(path)
	if err != nil || before.Mode() != 0600 {
		t.Fatal(before, err)
	}
	if out := runOperatorCLI(t, 1, args...); len(out) != 0 {
		t.Fatal("published over an existing receipt")
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("receipt replaced", err)
	}
	args[5] = filepath.Join(dest, "repeat.json")
	var repeat bytes.Buffer
	trap := collectTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("network attempted")
		return nil, errOperator
	})
	if err := operatorWithTransport(append(args[2:], "--op=options-forward-ledger"), &repeat, trap); err != nil || !bytes.Equal(raw, repeat.Bytes()) {
		t.Fatal("nondeterministic report", err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 2 {
		t.Fatal("staging leak", files, err)
	}
}

func TestOptionsForwardLedgerHoldReceipt(t *testing.T) {
	dir, dest := privateReplayDir(t), privateReplayDir(t)
	a := writeReplayDay(t, dir, 15, "15:00:00")
	const stamp = "2025-02-07T15:00:00Z"
	data, err := json.Marshal(chainRecord{"2025-02-07", "indicative", []chainQuote{{"SPY250221C00100000", "3", "4", stamp}}})
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%x.json", sha256.Sum256(data))
	if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
		t.Fatal(err)
	}
	clocks := observationFile(t, filepath.Base(a)+"=2025-02-06T15:01:00Z\n"+name+"="+stamp+"\n")
	path := filepath.Join(dest, "hold.json")
	raw := runOperatorCLI(t, 1, append(forwardLedgerArgs(dir, path), "-observed-at-file", clocks)...)
	var r options.ForwardLedger
	if err := json.Unmarshal(raw, &r); err != nil || r.Reconciliation != "UNRESOLVED_HOLD" || r.Unresolved != 1 ||
		r.Equity != nil || r.Unrealized != nil || r.OpenRisk != money.Int(250) || r.Closed != 0 ||
		r.Sessions[1].Events[0].Reason != "short_missing" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Status != "NOT_QUALIFIED" || r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" {
		t.Fatal(err, string(raw))
	}
	if artifact, err := readPrivate(watchTestRoot(t, dest), "hold.json", forwardLimit); err != nil || !bytes.Equal(artifact, raw) {
		t.Fatal("missing hold receipt", err)
	}
}

func TestOptionsForwardLedgerRefusals(t *testing.T) {
	a, b, c, dest := privateReplayDir(t), privateReplayDir(t), privateReplayDir(t), privateReplayDir(t)
	writeReplayDay(t, a, 15, "00:00:00")
	writeReplayDay(t, b, 14, "00:00:00")
	writeReplayDay(t, c, 15, "00:00:00")
	path := filepath.Join(dest, "report.json")
	args := append(forwardLedgerArgs(a, path), "-dir", b)
	reject := func(argv []string) {
		t.Helper()
		var out bytes.Buffer
		if err := operator(argv, &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid input", argv)
		}
		if files, err := os.ReadDir(dest); err != nil || len(files) != 0 {
			t.Fatal("published on rejection", files, err)
		}
	}
	reject(append(forwardLedgerArgs(b, path), "-dir", a))
	reject(append(forwardLedgerArgs(a, path), "-dir", c))
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "unused"}, {"-mode", "live-forward"}, {"-paper"},
		{"-fee", "0"}, {"-observed-at-file", filepath.Join(dest, ".env")}, {"--"}, {"extra"}} {
		reject(append(slices.Clone(args), extra...))
	}
	for flag, value := range map[string]string{"-close-dte": "1", "-cash": "1e3", "-fee": "-1", "-roots": "XYZ", "-spots": "SPY=0", "-out": filepath.Join(a, "report.json")} {
		bad := slices.Clone(args)
		bad[slices.Index(args, flag)+1] = value
		reject(bad)
	}
	link := filepath.Join(dest, "alias")
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	if raw := runOperatorCLI(t, 1, append(forwardLedgerArgs(a, path), "-dir", link)...); len(raw) != 0 {
		t.Fatal("followed symlink")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected output", err)
	}
}

func TestOptionsForwardLedgerStatePaths(t *testing.T) {
	home := privateReplayDir(t)
	base := home + "/.local/state/gelt-shadow/"
	dir, audit := base+"options-snapshots", base+"options-audit"
	for _, path := range []string{dir, audit} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{".ssh", ".git", "key.env", "x/../y", ".local/state/gelt-shadow/x",
		"SEALED-HOLDOUT-test", "gelt-datalake", "x/.secret", "HEAD"} {
		if forwardLedgerPath(base + bad) {
			t.Fatal("accepted", bad)
		}
	}
	for _, bad := range []string{"/.ssh", "/../other", "/.git", "/.local/share", "/gelt-datalake"} {
		if forwardLedgerPath(home + bad + "/.local/state/gelt-shadow/options-snapshots") {
			t.Fatal("accepted unsafe ancestor", bad)
		}
	}
	path := audit + "/options.ledger.json"
	clock := audit + "/observed-at.txt"
	args := append(forwardLedgerArgs(dir, path), "-observed-at-file", clock)
	a := writeReplayDay(t, dir, 15, "15:00:00")
	b := writeReplayDay(t, dir, 14, "15:00:00")
	rows := filepath.Base(a) + "=2025-02-06T15:00:01Z\n" + filepath.Base(b) + "=2025-02-07T15:00:01Z\n"
	if err := os.WriteFile(clock, []byte(rows), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := optionsForwardLedger(args, &out); err != nil || out.Len() == 0 {
		t.Fatal("failed scheduled layout", err)
	}
	if err := os.Link(path, audit+"/alias"); err != nil {
		t.Fatal(err)
	}
	if err := optionsForwardLedger(args, &bytes.Buffer{}); err == nil {
		t.Fatal("replaced multi-link ledger")
	}
	if err := os.Remove(audit + "/alias"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-real", dir); err != nil {
		t.Fatal(err)
	}
	if err := optionsForwardLedger(args, &bytes.Buffer{}); err == nil {
		t.Fatal("followed state symlink")
	}
	if data, err := readPrivate(watchTestRoot(t, audit), "options.ledger.json", forwardLimit); err != nil || !bytes.Equal(data, out.Bytes()) {
		t.Fatal("prior ledger changed", err)
	}
}
