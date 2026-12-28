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

	"gelt/internal/money"
	"gelt/internal/options"
)

func viabilityArgs(t *testing.T) []string {
	t.Helper()
	dir := privateReplayDir(t)
	const near, wing = "QQQ250221C00100000", "QQQ250221C00100500"
	const standard = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	terms := observationFile(t, `{"`+near+`":`+standard+`,"`+wing+`":`+standard+`}`)
	capture := func(date, bid, ask string) string {
		t.Helper()
		at := date + "T19:45:09.123Z"
		raw, err := json.Marshal(chainRecord{date, "indicative", []chainQuote{
			{near, bid, ask, at}, {wing, "0.99", "1.01", at},
		}})
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return name + "=" + at + "\n"
	}
	clocks := observationFile(t, capture("2025-02-14", "1.39", "1.41")+capture("2025-02-07", "1.19", "1.21"))
	path := filepath.Join(privateReplayDir(t), "viability.json")
	return []string{"-op", optionsViabilityOp, "-dir", dir, "-observed-at-file", clocks,
		"-contract-terms-file", terms, "-close-dte", "7", "-fee", "0.50", "-out", path}
}

func TestOptionsViabilityCLI(t *testing.T) {
	args := viabilityArgs(t)
	path := args[13]
	raw := runOperatorCLI(t, 0, args...)
	var r options.ViabilityReport
	if err := json.Unmarshal(raw, &r); err != nil || r.MaxCollateralUSD != money.Int(75) || len(r.Observations) != 2 ||
		!r.Observations[0].At.Before(r.Observations[1].At) || r.Observations[0].At.Nanosecond() != 123000000 ||
		r.Roots["QQQ"].SmallAccountVerdict != "SHADOW_BENCH_ELIGIBLE" ||
		r.Roots["QQQ"].FeeStress[0].Debit.MedianDragPctMaxProfit.String() != "33.333333333333333333" ||
		!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Qualification != "NOT_QUALIFIED" {
		t.Fatal(string(raw), err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		t.Fatal(info, err)
	}
	if out := runOperatorCLI(t, 1, args...); len(out) != 0 {
		t.Fatal(string(out))
	}
	saved, err := os.ReadFile(path) // #nosec G304 -- this test's private fixture
	if err != nil || !bytes.Equal(saved, raw) {
		t.Fatal("existing receipt changed", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatal("staging leak", err)
	}
	args[13] = path + ".second"
	if !bytes.Equal(raw, runOperatorCLI(t, 0, append(args[2:], "--op="+optionsViabilityOp)...)) {
		t.Fatal("nondeterministic report")
	}
	args[13] = path + ".small"
	raw = runOperatorCLI(t, 0, append(args, "-max-collateral-usd", "50.00")...)
	if json.Unmarshal(raw, &r) != nil || r.MaxCollateralUSD != money.Int(50) || r.Roots["QQQ"].FeeStress[0].Credit.Status != "UNAVAILABLE" {
		t.Fatal(string(raw))
	}
}

func TestOptionsViabilityIsolation(t *testing.T) {
	args := viabilityArgs(t)
	for _, extra := range [][]string{
		{"-op", "collect-options"}, {"--op=replay-options-snapshots"}, {"-op", optionsAuditOp}, {"-watch-file", "unused"},
		{"-env-file", "unused"}, {"-paper"}, {"-spine"}, {"-mode", "live-forward"},
	} {
		if raw := runOperatorCLI(t, 1, append(args, extra...)...); len(raw) != 0 {
			t.Fatal(extra, string(raw))
		}
	}
	reject := func(a []string) {
		t.Helper()
		var out bytes.Buffer
		if err := evaluateOptionsViability(a, &out); err == nil || out.Len() != 0 {
			t.Fatal(a, out.String())
		}
	}
	for i := 0; i < len(args); i += 2 {
		reject(slices.Delete(slices.Clone(args), i, i+2))
		reject(append(args, args[i:i+2]...))
	}
	for _, extra := range []string{"--", "extra", "-json", "-max-collateral-usd=0", "-max-collateral-usd=50.01", "-max-collateral-usd=1e2"} {
		reject(append(args, extra))
	}
	for idx, values := range map[int][]string{
		3:  {args[3] + "/.", "relative"},
		5:  {observationFile(t, "invalid"), args[7]},
		7:  {observationFile(t, "{}"), args[5], "relative"},
		9:  {"07", "4", "15"},
		11: {"0", "-1", "1e0", "0.12345678901234567"},
		13: {args[5], args[7], args[3] + "/receipt.json", "report.json", filepath.Dir(args[13]) + "/.env", filepath.Dir(args[13]) + "/" + strings.Repeat("a", 64) + ".json"},
	} {
		for _, v := range values {
			a := slices.Clone(args)
			a[idx] = v
			reject(a)
		}
	}
	if _, err := os.Lstat(args[13]); !os.IsNotExist(err) {
		t.Fatal("unexpected output", err)
	}
}

func TestOptionsViabilityConfinement(t *testing.T) {
	args := viabilityArgs(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	reject := func(a []string) {
		t.Helper()
		var out bytes.Buffer
		if err := evaluateOptionsViability(a, &out); err == nil || out.Len() != 0 {
			t.Fatal(a, out.String())
		}
	}
	for _, i := range []int{3, 5, 7, 13} {
		a := slices.Clone(args)
		a[i] += ".link"
		must(os.Symlink(args[i], a[i]))
		reject(a)
	}
	dir := filepath.Dir(args[13])
	must(os.Symlink(dir, dir+".link"))
	a := slices.Clone(args)
	a[13] = dir + ".link/report.json"
	reject(a)
	entries, err := os.ReadDir(args[3])
	must(err)
	for _, p := range []string{args[5], args[7], filepath.Join(args[3], entries[0].Name())} {
		must(os.Chmod(p, 0644)) // #nosec G302 -- deliberately public synthetic input
		reject(args)
		must(os.Chmod(p, 0600))
		alias := filepath.Join(privateReplayDir(t), "alias")
		must(os.Link(p, alias))
		reject(args)
		must(os.Remove(alias))
	}
	must(os.Chmod(dir, 0755)) // #nosec G302 -- deliberately public synthetic output directory
	reject(args)
	must(os.Chmod(dir, 0700)) // #nosec G302 -- restore private directory mode
	must(os.WriteFile(args[13], []byte("private"), 0600))
	reject(args)
	if data, err := os.ReadFile(args[13]); err != nil || string(data) != "private" {
		t.Fatal("unrelated file changed", err)
	}
}

func TestOptionsViabilityWire(t *testing.T) {
	raw := runOperatorCLI(t, 0, viabilityArgs(t)...)
	var report struct {
		Roots map[string]struct {
			Stress []struct {
				Debit struct {
					Drag *money.WireDecimal `json:"median_drag_pct_max_profit"`
				} `json:"debit"`
			} `json:"fee_stress"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if drag := report.Roots["QQQ"].Stress[0].Debit.Drag.String(); drag != "33.333333333333333333" {
		t.Fatal(drag)
	}
}
