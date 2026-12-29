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
	"testing"

	"gelt/internal/money"
	"gelt/internal/options"
)

func calibrationArgs(t *testing.T, missing bool) []string {
	t.Helper()
	dir := privateReplayDir(t)
	const long, short = "SPY250221C00100000", "SPY250221C00105000"
	const standard = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	terms := observationFile(t, `{"`+long+`":`+standard+`,"`+short+`":`+standard+`}`)
	var times strings.Builder
	for _, day := range []string{"2025-02-10", "2025-02-07"} {
		stamp := day + "T19:44:00Z"
		rows := []chainQuote{{long, "1.48", "1.50", stamp}, {short, "1", "1.005", stamp}}
		if day == "2025-02-10" {
			rows[0].Bid, rows[0].Ask = "1.8", "2"
			rows[1].Ask = "1.05"
			if missing {
				rows = rows[:1]
			}
		}
		raw, err := json.Marshal(chainRecord{day, "indicative", rows})
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		times.WriteString(name + "=" + day + "T19:45:00Z\n")
	}
	return []string{"-op", optionsLiquidityCalibrationOp, "-dir", dir, "-observed-at-file", observationFile(t, times.String()),
		"-contract-terms-file", terms, "-roots", "SPY", "-spots", "SPY=101", "-cash", "500", "-fee", "0.655",
		"-close-dte", "11", "-out", filepath.Join(privateReplayDir(t), "calibration.json")}
}

func TestLiquidityCalibrationCLI(t *testing.T) {
	for _, missing := range []bool{false, true} {
		args := calibrationArgs(t, missing)
		path := args[len(args)-1]
		exit := 0
		if missing {
			exit = 1
		}
		raw := runOperatorCLI(t, exit, args...)
		var r options.LiquidityReport
		if err := json.Unmarshal(raw, &r); err != nil || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
			r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" || r.Status != "NOT_QUALIFIED" ||
			r.Sessions != 2 || r.CloseDTE != 11 || r.FirstAt.Minute() != 45 {
			t.Fatal(err, string(raw))
		}
		c := r.Grid[0]
		if missing {
			if c.Unresolved != 1 || c.Closed != 0 || c.Unrealized != nil || c.Equity != nil ||
				c.Rolls[0].Reason != "short_missing" || !c.ExitSurvival.IsZero() {
				t.Fatal(c)
			}
		} else if c.Closed != 1 || c.Realized != money.MustParse("22.38") || c.Drag != money.MustParse("13.75") {
			t.Fatal(c)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 || len(runOperatorCLI(t, 1, args...)) != 0 {
			t.Fatal("private create-only receipt", err)
		}
		dir := filepath.Dir(path)
		data, err := readPrivate(watchTestRoot(t, dir), filepath.Base(path), forwardLimit)
		if err != nil || !bytes.Equal(data, raw) || !bytes.HasSuffix(raw, []byte("\n")) {
			t.Fatal("receipt differs from stdout", err)
		}
		args[len(args)-1] = filepath.Join(dir, "repeat.json")
		if repeat := runOperatorCLI(t, exit, append(args[2:], "--op="+optionsLiquidityCalibrationOp)...); !bytes.Equal(raw, repeat) {
			t.Fatal("nondeterministic calibration")
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
			t.Fatal("staging leak", files, err)
		}
	}
}

func TestLiquidityCalibrationRefusals(t *testing.T) {
	args := calibrationArgs(t, false)
	path := args[len(args)-1]
	reject := func(argv []string) {
		t.Helper()
		var out bytes.Buffer
		if err := optionsLiquidityCalibration(argv, &out); err == nil || out.Len() != 0 {
			t.Fatal("unexpected success", argv)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("unexpected publication", err)
		}
	}
	replace := func(key, value string) {
		t.Helper()
		a := slices.Clone(args)
		a[slices.Index(a, key)+1] = value
		reject(a)
	}
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "blocked"}, {"-watch-file", "blocked"},
		{"-mode", "live-forward"}, {"-spine"}} {
		if raw := runOperatorCLI(t, 1, append(args, extra...)...); len(raw) != 0 {
			t.Fatal(extra)
		}
	}
	for i := 0; i < len(args); i += 2 {
		reject(slices.Delete(slices.Clone(args), i, i+2))
		reject(append(slices.Clone(args), args[i:i+2]...))
	}
	for _, extra := range []string{"--", "extra", "-cap=20", "-dte-band=1", "-paper"} {
		reject(append(args, extra))
	}
	for k, v := range map[string]string{"-cash": "1e3", "-fee": "-1", "-spots": "SPY=0", "-roots": "XYZ",
		"-close-dte": "1", "-contract-terms-file": observationFile(t, "{}"), "-observed-at-file": args[7],
		"-out": filepath.Join(args[3], "inside.json")} {
		replace(k, v)
	}
	for _, component := range []string{"SEALED-HoldOut-copy", "Gelt-DataLake", "mock.env.json", "a/../b", ".git"} {
		bad := filepath.Dir(path) + "/" + component + "/report.json"
		if calibrationPaths(bad, args[5], args[7], path) || calibrationPaths(args[3], bad, args[7], path) ||
			calibrationPaths(args[3], args[5], bad, path) || calibrationPaths(args[3], args[5], args[7], bad) {
			t.Fatal(component)
		}
	}
	for _, key := range []string{"-dir", "-contract-terms-file", "-observed-at-file", "-out"} {
		target := args[slices.Index(args, key)+1]
		alias := filepath.Join(privateReplayDir(t), "link.json")
		if err := os.Symlink(target, alias); err != nil {
			t.Fatal(err)
		}
		replace(key, alias)
	}
	parent := filepath.Join(privateReplayDir(t), "link")
	if err := os.Symlink(filepath.Dir(path), parent); err != nil {
		t.Fatal(err)
	}
	replace("-out", filepath.Join(parent, "bad.json"))
	if err := os.Chmod(args[7], 0644); err != nil { // #nosec G302 -- exercise refusal of public synthetic contract terms.
		t.Fatal(err)
	}
	reject(args)
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 0 {
		t.Fatal("output on rejection", files, err)
	}
}

func TestLiquidityCalibrationFeeBoundary(t *testing.T) {
	for _, cash := range []string{"2.63", "2.62", "2.61"} {
		t.Run(cash, func(t *testing.T) {
			args := calibrationArgs(t, false)
			args[slices.Index(args, "-cash")+1] = cash
			raw := runOperatorCLI(t, 0, args...)
			var report options.LiquidityReport
			if err := json.Unmarshal(raw, &report); err != nil {
				t.Fatal(err)
			}
			cell := report.Grid[0]
			if cell.Candidates != 1 || cell.Passed != 1 || cell.FilterSurvival == nil || *cell.FilterSurvival != money.Int(1) ||
				cell.SkippedBudget != 1 || cell.Trades != 0 || cell.ExitSurvival != nil || !cell.Fees.IsZero() ||
				cell.Cash != report.Cash || cell.Equity == nil || *cell.Equity != report.Cash {
				t.Fatal(cell)
			}
		})
	}
}
