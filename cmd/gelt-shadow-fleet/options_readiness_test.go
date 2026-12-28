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
	"strings"
	"syscall"
	"testing"

	"gelt/internal/options"
)

func readinessArgs(t *testing.T) ([]string, string) {
	t.Helper()
	dir := privateReplayDir(t)
	const near, wing = "QQQ250221C00100000", "QQQ250221C00101000"
	const standard = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	terms := observationFile(t, `{"`+near+`":`+standard+`,"`+wing+`":`+standard+`}`)
	capture := func(date, bid, ask string) string {
		t.Helper()
		at := date + "T15:00:01Z"
		raw, err := json.Marshal(chainRecord{date, "indicative", []chainQuote{{near, bid, ask, at}, {wing, "1", "1", at}}})
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return name + "=" + at + "\n"
	}
	rows := capture("2025-02-14", "1.599", "1.6") + capture("2025-02-07", "1.499", "1.5")
	clocks := observationFile(t, rows)
	return []string{"-op", optionsReadinessOp, "-dir", dir, "-observed-at-file", clocks, "-contract-terms-file", terms,
		"-close-dte", "7", "-equity", "2499.99", "-fee", "0.01"}, rows
}

func TestOptionsReadinessCLI(t *testing.T) {
	args, _ := readinessArgs(t)
	first := runOperatorCLI(t, 0, args...)
	path := filepath.Join(privateReplayDir(t), "readiness.json")
	second := runOperatorCLI(t, 0, append(args, "-out", path)...)
	saved, err := os.ReadFile(path) // #nosec G304 -- synthetic receipt.
	if err != nil || !bytes.Equal(first, second) || !bytes.Equal(saved, first) || !bytes.HasSuffix(first, []byte("\n")) {
		t.Fatal("unstable report", err)
	}
	t.Logf("readiness stdout SHA-256 %x", sha256.Sum256(first))
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		t.Fatal(info, err)
	}
	var r options.ReadinessReport
	if err := json.Unmarshal(first, &r); err != nil || r.Schema != "gelt.options.readiness.v1" || !r.OptionsLiveLocked ||
		r.OptionsLiveUnlockUSD != "2500.00" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Qualification != "NOT_QUALIFIED" ||
		r.Roots["QQQ"].Verdict != "VIABLE_SHADOW_ONLY" || r.Roots["SPY"].Verdict != "INSUFFICIENT_OBSERVATIONS" ||
		r.Roots["QQQ"].Valid != 1 || *r.Roots["QQQ"].Widths[0].MedianBPS != "40.000000000000000000" {
		t.Fatal(string(first), err)
	}
	args[11] = "2500.00"
	up := runOperatorCLI(t, 0, append(args[2:], "--op="+optionsReadinessOp)...)
	if json.Unmarshal(up, &r) != nil || r.OptionsLiveLocked || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Qualification != "NOT_QUALIFIED" {
		t.Fatal(string(up))
	}
	if raw := runOperatorCLI(t, 1, append(args, "-out", path)...); len(raw) != 0 {
		t.Fatal("replaced")
	}
	after, err := os.ReadFile(path) // #nosec G304 -- synthetic receipt.
	if err != nil || !bytes.Equal(saved, after) {
		t.Fatal("prior changed", err)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func refuseReadiness(t *testing.T, args []string) {
	t.Helper()
	var out bytes.Buffer
	if err := auditOptionsReadiness(args, &out); err == nil || out.Len() != 0 {
		t.Fatal(args, out.String())
	}
}

func TestOptionsReadinessIsolation(t *testing.T) {
	args, _ := readinessArgs(t)
	for _, other := range [][]string{{"-op", "collect-options"}, {"--op=" + optionsViabilityOp}, {"-env-file", "unused"},
		{"-mode", "live-forward"}, {"-watch-file", "unused"}, {"-spine"}, {"-op", optionsAuditOp}} {
		if raw := runOperatorCLI(t, 1, append(args, other...)...); len(raw) != 0 {
			t.Fatal(other)
		}
	}
	for i := 0; i < len(args); i += 2 {
		refuseReadiness(t, slices.Delete(slices.Clone(args), i, i+2))
		refuseReadiness(t, append(args, args[i:i+2]...))
	}
	for _, extra := range []string{"--", "positional", "-ticks=0.02", "-max-collateral-usd=0", "-max-collateral-usd=51", "-out="} {
		refuseReadiness(t, append(args, extra))
	}
	for i, values := range map[int][]string{
		3: {"relative", args[3] + "/.", args[3] + "/SEALED-HOLDOUT"},
		5: {args[7], observationFile(t, ""), observationFile(t, "invalid")},
		7: {observationFile(t, "{}"), "relative"},
		9: {"07", "4", "15"}, 11: {"0", "2499.999", "25e2"}, 13: {"0", "-1", "1e-2"},
	} {
		for _, v := range values {
			a := slices.Clone(args)
			a[i] = v
			refuseReadiness(t, a)
		}
	}
	for _, dest := range []string{args[3] + "/out.json", args[5], args[7], "relative.json", filepath.Join(privateReplayDir(t), strings.Repeat("a", 64)+".json")} {
		refuseReadiness(t, append(args, "-out", dest))
	}
}

func TestOptionsReadinessPrivateCorpus(t *testing.T) {
	for _, change := range []string{"unclocked", "duplicate", "wrong-date", "tampered", "world", "link", "terms", "clock", "hard", "parent", "out-link", "directory"} {
		t.Run(change, func(t *testing.T) {
			args, rows := readinessArgs(t)
			dir, clocks, terms := args[3], args[5], args[7]
			path := filepath.Join(privateReplayDir(t), "report.json")
			var err error
			line, _, _ := strings.Cut(rows, "\n")
			name, _, _ := strings.Cut(line, "=")
			file := filepath.Join(dir, name)
			link := func(target string) error {
				if err := os.Rename(target, target+".saved"); err != nil {
					return err
				}
				return os.Symlink(target+".saved", target)
			}
			switch change {
			case "unclocked":
				args[5] = observationFile(t, line+"\n")
			case "duplicate":
				args[5] = observationFile(t, rows+rows)
			case "wrong-date":
				args[5] = observationFile(t, strings.Replace(rows, "02-14", "02-13", 1))
			case "tampered":
				err = os.WriteFile(file, []byte(`{"utc_date":"2025-02-14"}`), 0600)
			case "world":
				err = os.Chmod(file, 0644) // #nosec G302 -- test rejection.
			case "directory":
				err = os.Chmod(dir, 0755) // #nosec G302 -- test rejection.
			case "terms":
				err = link(terms)
			case "clock":
				err = os.Chmod(clocks, 0644) // #nosec G302 -- test rejection.
			case "hard":
				err = os.Link(file, filepath.Join(privateReplayDir(t), "hard"))
			case "parent":
				err = link(dir)
			case "link":
				target := filepath.Join(privateReplayDir(t), "original")
				if err = os.Rename(file, target); err == nil {
					err = os.Symlink(target, file)
				}
			case "out-link":
				err = os.Symlink(terms, path)
			}
			if err != nil {
				t.Fatal(err)
			}
			refuseReadiness(t, append(args, "-out", path))
			if _, err := os.Lstat(path); change != "out-link" && !os.IsNotExist(err) {
				t.Fatal("partial publication", err)
			}
		})
	}
}
