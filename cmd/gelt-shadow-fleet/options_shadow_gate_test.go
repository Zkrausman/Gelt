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

	"gelt/internal/options"
)

func shadowGateArgs(t *testing.T, missing bool) []string {
	t.Helper()
	args := calibrationArgs(t, missing)
	dir := filepath.Dir(args[len(args)-1])
	gate := []string{"-op", optionsShadowGateOp}
	exit := 0
	if missing {
		exit = 1
	}
	for i, op := range []string{optionsLiquidityCalibrationOp, optionsForwardLedgerOp, optionsForwardStressOp} {
		key := []string{"calibration", "ledger", "stress"}[i]
		path := filepath.Join(dir, key+".json")
		args[1], args[len(args)-1] = op, path
		if i == 1 {
			j := slices.Index(args, "-contract-terms-file")
			args = slices.Delete(args, j, j+2)
		}
		if len(runOperatorCLI(t, exit, args...)) == 0 {
			t.Fatal(op)
		}
		gate = append(gate, "-"+key, path)
	}
	return gate
}

func TestShadowGateCLI(t *testing.T) {
	for _, missing := range []bool{false, true} {
		args := shadowGateArgs(t, missing)
		dir := privateReplayDir(t)
		path, md := filepath.Join(dir, "gate.json"), filepath.Join(dir, "gate.md")
		full := append(slices.Clone(args), "-out", path, "-markdown", md)
		raw := runOperatorCLI(t, 1, full...)
		var r options.ShadowGateReport
		if err := json.Unmarshal(raw, &r); err != nil || !r.Bound || r.Natural == nil ||
			!r.Tier3Locked || r.LiveAllocated != "0.00" || r.OptionsLiveUnlockUSD != "2500.00" || r.Route != "ROUTE_SHADOW_ONLY" {
			t.Fatal(err, string(raw))
		}
		want := "HOLD"
		if missing {
			want = "DEMOTE"
		}
		if r.Verdict != want || r.Roots[2].Verdict != want || r.Roots[1].Verdict != "HOLD" ||
			!bytes.Equal(raw, runOperatorCLI(t, 1, append(args[2:], "--op="+optionsShadowGateOp)...)) {
			t.Fatal(string(raw))
		}
		root := watchTestRoot(t, dir)
		data, err := readPrivate(root, "gate.json", forwardLimit)
		summary, me := readPrivate(root, "gate.md", forwardLimit)
		if err != nil || me != nil || !bytes.Equal(raw, data) || !bytes.Contains(summary, []byte("SPY — "+want)) ||
			len(runOperatorCLI(t, 1, full...)) != 0 {
			t.Fatal(err, me, string(summary))
		}
	}
}

func TestShadowGateCLIRefusals(t *testing.T) {
	args := shadowGateArgs(t, false)
	reject := func(a []string) {
		t.Helper()
		if raw := runOperatorCLI(t, 1, a...); len(raw) != 0 {
			t.Fatal("unexpected output", string(raw))
		}
	}
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "blocked"}, {"-spine"}, {"-out", args[3]}, {"-ledger", args[5]}, {"-fill-rate", "1"}} {
		reject(append(slices.Clone(args), extra...))
	}
	for _, flag := range []string{"-ledger", "-stress", "-calibration"} {
		i := slices.Index(args, flag)
		reject(slices.Delete(slices.Clone(args), i, i+2))
		path := args[i+1]
		other := filepath.Join(privateReplayDir(t), "other.json")
		if err := os.Rename(path, other); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, path); err != nil {
			t.Fatal(err)
		}
		reject(args)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0600); err != nil {
			t.Fatal(err)
		}
		reject(args)
		if err := os.Rename(other, path); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0644); err != nil { // #nosec G302 -- verify rejection of a public synthetic receipt
			t.Fatal(err)
		}
		reject(args)
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
	}
	parent := filepath.Join(privateReplayDir(t), "link")
	if err := os.Symlink(filepath.Dir(args[3]), parent); err != nil {
		t.Fatal(err)
	}
	args[3] = filepath.Join(parent, filepath.Base(args[3]))
	reject(args)
}
