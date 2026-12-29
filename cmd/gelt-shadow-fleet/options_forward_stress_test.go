//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gelt/internal/money"
	"gelt/internal/options"
)

func forwardStressArgs(dir, path string) []string {
	return []string{"-op", optionsForwardStressOp, "-dir", dir, "-out", path, "-roots", "SPY",
		"-spots", "SPY=101", "-cash", "500", "-fee", "0.65", "-close-dte", "2"}
}

func TestOptionsForwardStressCLI(t *testing.T) {
	first, rest, dest := privateReplayDir(t), privateReplayDir(t), privateReplayDir(t)
	writeReplayDay(t, first, 15, "00:00:00")
	for _, day := range []int{19, 18, 14, 13, 12, 11, 10, 7} {
		writeReplayDay(t, rest, 21-day, "00:00:00")
	}
	path := filepath.Join(dest, "stress.json")
	args := append(forwardStressArgs(first, path), "-dir", rest)
	raw := runOperatorCLI(t, 0, args...)
	var report options.StressReport
	if err := json.Unmarshal(raw, &report); err != nil || report.Sessions != 9 || len(report.Tiers[0].Rolls) != 1 ||
		report.Tiers[0].Realized != money.Int(40) || report.Tiers[0].Closed != 1 || report.Tiers[0].Flattened != 1 ||
		report.Tiers[1].SkippedWide != 1 || report.Tiers[2].SkippedWide != 1 {
		t.Fatal("unexpected stress result", err, string(raw))
	}
	for _, tier := range report.Tiers {
		if !tier.Tier3Locked || tier.Route != "ROUTE_SHADOW_ONLY" || tier.Status != "NOT_QUALIFIED" ||
			tier.OptionsLiveUnlockUSD != "2500.00" || tier.LiveAllocated != "0.00" {
			t.Fatal("unlocked tier", tier)
		}
	}
	before, err := os.Lstat(path)
	if err != nil || before.Mode() != 0600 || len(runOperatorCLI(t, 1, args...)) != 0 {
		t.Fatal("existing file was not protected", err)
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("replaced private file", err)
	}
	data, err := readPrivate(watchTestRoot(t, dest), "stress.json", forwardLimit)
	if err != nil || !bytes.Equal(data, raw) || raw[len(raw)-1] != '\n' {
		t.Fatal("receipt differs from stdout", err)
	}
	args[5] = filepath.Join(dest, "repeat.json")
	if repeat := runOperatorCLI(t, 0, append(args[2:], "--op=options-forward-stress")...); !bytes.Equal(repeat, raw) {
		t.Fatal("nondeterministic receipt")
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 2 {
		t.Fatal("staging leak", files, err)
	}
}

func TestOptionsForwardStressHoldCLI(t *testing.T) {
	dir, dest := privateReplayDir(t), privateReplayDir(t)
	early := writeReplayDay(t, dir, 15, "15:00:00")
	late := writeReplayDay(t, dir, 15, "19:45:00")
	const stamp = "2025-02-07T15:00:00Z"
	raw, err := json.Marshal(chainRecord{"2025-02-07", "indicative", []chainQuote{{"SPY250221C00100000", "3", "4", stamp}}})
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
	clock := observationFile(t, name+"="+stamp+"\n"+filepath.Base(late)+"=2025-02-06T19:45:01Z\n"+
		filepath.Base(early)+"=2025-02-06T15:01:00Z\n")
	args := append(forwardStressArgs(dir, filepath.Join(dest, "held.json")), "-observed-at-file", clock)
	out := runOperatorCLI(t, 1, args...)
	var r options.StressReport
	if err := json.Unmarshal(out, &r); err != nil || r.LedgerHolds != 1 || r.Sessions != 2 ||
		r.FirstAt.Hour() != 19 || r.Tiers[0].GapSessions != 1 || r.Tiers[0].Unresolved != 1 ||
		r.Tiers[0].Unrealized != nil || r.Tiers[0].OpenRisk != money.Int(250) ||
		r.Tiers[0].Rolls[0].Reason != "short_missing" || r.Tiers[0].Rolls[0].ClosedAt != nil {
		t.Fatal("missing locked hold", err, string(out))
	}
	data, err := readPrivate(watchTestRoot(t, dest), "held.json", forwardLimit)
	if err != nil || !bytes.Equal(data, out) {
		t.Fatal("lost hold evidence", err)
	}
}

func TestOptionsForwardStressRefusesUnsafeInputs(t *testing.T) {
	dir, dest := privateReplayDir(t), privateReplayDir(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	writeReplayDay(t, dir, 14, "00:00:00")
	path := filepath.Join(dest, "stress.json")
	args := forwardStressArgs(dir, path)
	reject := func(argv []string) {
		t.Helper()
		var out bytes.Buffer
		if err := optionsForwardStress(argv, &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted unsafe arguments", argv)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("unexpected publication", err)
		}
	}
	for _, extra := range [][]string{{"-fee", "1"}, {"-dir", dir}, {"-env-file", "unused"},
		{"--paper"}, {"-mode", "live-forward"}, {"-op", "collect-options"}, {"--"}, {"extra"}} {
		reject(append(slices.Clone(args), extra...))
	}
	for key, value := range map[string]string{"-cash": "1e3", "-spots": "SPY=0", "-fee": "-1", "-close-dte": "1",
		"-out": filepath.Join(dir, "inside.json"), "-roots": "XYZ"} {
		bad := slices.Clone(args)
		bad[slices.Index(args, key)+1] = value
		reject(bad)
	}
	for _, component := range []string{".env", "foo.env.json", "sealed-HOLDOUT-test", "gelt-datalake", ".git", ".ssh", "x/.."} {
		bad := dest + "/" + component + "/test.json"
		reject(forwardStressArgs(bad, path))
		reject(forwardStressArgs(dir, bad))
		reject(append(slices.Clone(args), "-observed-at-file", bad))
		if forwardLedgerPath(bad) {
			t.Fatal("sensitive path reached the filesystem")
		}
	}
	for _, target := range []string{dir, dest} {
		link := filepath.Join(privateReplayDir(t), "alias")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if target == dir {
			reject(forwardStressArgs(link, path))
		} else {
			reject(forwardStressArgs(dir, filepath.Join(link, "stress.json")))
		}
	}
	link := filepath.Join(dest, "alias.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject(forwardStressArgs(dir, link))
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("replaced symlink")
	}
	if out := runOperatorCLI(t, 1, append(args, "--op=collect-options")...); len(out) != 0 {
		t.Fatal("mixed operations")
	}
}
