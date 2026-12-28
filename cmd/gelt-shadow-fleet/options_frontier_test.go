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
)

func frontierArgs(t *testing.T) []string {
	t.Helper()
	return []string{"-op", optionsFrontierOp, "-equity", "500", "-fee", "0.50", "-out", filepath.Join(privateReplayDir(t), "frontier.json")}
}

func TestOptionsFrontierCLI(t *testing.T) {
	args := frontierArgs(t)
	raw := runOperatorCLI(t, 0, args...)
	var r frontierReportJSON
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Scenarios) != 12 || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Qualification != "NOT_QUALIFIED" || r.OptionsLiveUnlockUSD != "2500.00" ||
		r.GateStatus != "LOCKED_BELOW_2500_USD" || r.ObservedStatus != "UNAVAILABLE" ||
		r.PremiumPct != nil || len(r.Comparisons) != 0 || r.SleeveUSD.String() != "75.0000" {
		t.Fatal(r)
	}
	s := r.Scenarios[0]
	if s.Kind != "debit" || s.FeeMultiplier != 1 || s.MinWidthUSD.String() != "4.000000000000000000" ||
		s.MinEquityAtGateUSD.String() != "2680.00" || s.MinTestedWidthUSD.String() != "5.00" ||
		s.MinTestedEquityUSD.String() != "3346.67" || s.OneSpreadBPSOfSleeve.String() != "266.666666666666666667" ||
		s.RoundTripDragUSD.String() != "6.0000000000000000" || len(s.Widths) != 4 ||
		r.ThresholdBasis != "BOUND_ONLY" || !s.Widths[3].Meets150BPSBound || s.Widths[3].DragBPSFloor.String() != "120.000000000000000000" ||
		s.Widths[3].MaxLossUSD != nil || s.Widths[3].DragBPSOfMaxLoss != nil || s.Widths[3].Clears150BPSGate || s.Widths[3].Fits15PctCap ||
		r.Scenarios[2].MinTestedWidthUSD != nil || r.Scenarios[2].MinTestedEquityUSD != nil {
		t.Fatal(s)
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) || bytes.Contains(raw, []byte("/")) {
		t.Fatal("wire mismatch", err)
	}
	path := args[7]
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		t.Fatal(info, err)
	}
	if out := runOperatorCLI(t, 1, args...); len(out) != 0 {
		t.Fatal("receipt replaced")
	}
	saved, err := os.ReadFile(path) // #nosec G304 -- synthetic test receipt
	if err != nil || !bytes.Equal(saved, raw) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Fatal("staging leak", err)
	}
	args[7] = filepath.Join(privateReplayDir(t), "again.json")
	if !bytes.Equal(raw, runOperatorCLI(t, 0, append(args[2:], "--op="+optionsFrontierOp)...)) {
		t.Fatal("unstable CLI output")
	}
}

const syntheticFrontier = `[{"evidence":"SYNTHETIC","feed":"indicative","contract_terms_status":"VERIFIED_STANDARD_CONTRACTS","root":"SPY","width_usd":"3.00","pairs":2,"median_natural_combo_usd":"0.035"}]`

func TestOptionsFrontierSummaryCLI(t *testing.T) {
	args := frontierArgs(t)
	args[3], args[5] = "2500.00", "0"
	raw := runOperatorCLI(t, 0, append(args, "-ticks", "0.05,0.02", "-premium-pct", "25", "-summaries", syntheticFrontier)...)
	var r frontierReportJSON
	if err := json.Unmarshal(raw, &r); err != nil || !r.Tier3Locked || r.GateStatus != "TIER3_LOCKED" ||
		r.ObservedStatus != "UNAVAILABLE" || len(r.Comparisons) != 2 || len(r.Scenarios) != 8 ||
		r.Comparisons[0].Evidence != "SYNTHETIC" || r.Comparisons[0].Root != "SPY" ||
		r.Comparisons[0].MedianMinusFloorUSD.String() != "0.0150000000000000" ||
		r.Comparisons[1].MedianMinusFloorUSD.String() != "-0.0150000000000000" ||
		r.ThresholdBasis != "SYNTHETIC_PREMIUM" || r.Scenarios[0].Widths[0].MaxLossUSD.String() != "25.00" ||
		r.Scenarios[0].Widths[0].DragBPSOfMaxLoss.String() != "1600.000000000000000000" ||
		r.Scenarios[0].MinWidthUSD.String() != "10.666666666666666667" ||
		r.Scenarios[0].MinEquityAtGateUSD.String() != "1777.78" || r.Scenarios[1].Widths[0].MinAccountUSDFor15PctCap.String() != "666.67" {
		t.Fatal(r, err)
	}
}

func TestOptionsFrontierCLIRefusals(t *testing.T) {
	args := frontierArgs(t)
	for _, extra := range [][]string{
		{"--op=collect-options"}, {"-op", optionsViabilityOp}, {"-op", optionsAuditOp}, {"-mode", "live-forward"},
		{"-spine"}, {"-paper"}, {"-env-file", "unused"}, {"-watch-file", "unused"}, {"-dir", "unused"},
	} {
		if raw := runOperatorCLI(t, 1, append(args, extra...)...); len(raw) != 0 {
			t.Fatal(extra)
		}
	}
	reject := func(a []string) {
		t.Helper()
		var out bytes.Buffer
		if err := evaluateOptionsFrontier(a, &out); err == nil || out.Len() != 0 {
			t.Fatal(a)
		}
	}
	for i := 0; i < len(args); i += 2 {
		reject(slices.Delete(slices.Clone(args), i, i+2))
		reject(append(args, args[i:i+2]...))
	}
	for _, extra := range []string{"--", "extra", "--json", "-ticks=", "-ticks=0.03", "-ticks=0.02,0.020", "-ticks=0.04,", "-premium-pct=100"} {
		reject(append(args, extra))
	}
	for _, raw := range []string{"[]", "null", "{}", "/missing", "[{}]", syntheticFrontier + "[]", strings.Repeat(" ", 8193),
		strings.Replace(syntheticFrontier, `"root"`, `"root":"SPY","root"`, 1),
		strings.Replace(syntheticFrontier, `"root"`, `"Root"`, 1),
		strings.Replace(syntheticFrontier, `"pairs"`, `"other":1,"pairs"`, 1),
		strings.Replace(syntheticFrontier, `"0.035"`, `0.035`, 1),
		strings.Replace(syntheticFrontier, `"0.035"`, `"1/2"`, 1),
		strings.Replace(syntheticFrontier, "VERIFIED_STANDARD_CONTRACTS", "UNKNOWN", 1),
	} {
		reject(append(args, "-summaries", raw))
	}
	dir := filepath.Dir(args[7])
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Symlink(dir, dir+".link"))
	must(os.Symlink(args[7], dir+"/link.json"))
	must(os.WriteFile(dir+"/other.json", []byte("unchanged"), 0600))
	for i, values := range map[int][]string{
		3: {"0", "-1", "1e2", "500.001"},
		5: {"-0.1", "NaN", "1e-1", "1/2", "0.12345678901234567"},
		7: {"relative.json", dir + "/./x.json", dir + "/.x.json", dir + ".link/out.json", dir + "/link.json", dir + "/other.json", dir + "/" + strings.Repeat("a", 64) + ".json"},
	} {
		for _, v := range values {
			a := slices.Clone(args)
			a[i] = v
			reject(a)
		}
	}
	if b, err := os.ReadFile(dir + "/other.json"); err != nil || string(b) != "unchanged" { // #nosec G304 -- private synthetic refusal target
		t.Fatal("overwrote unrelated output", err)
	}
	must(os.Chmod(dir, 0750)) // #nosec G302 -- deliberate nonprivate directory rejection
	reject(args)
	must(os.Chmod(dir, 0700)) // #nosec G302 -- restore owner-only directory
	if _, err := os.Lstat(args[7]); !os.IsNotExist(err) {
		t.Fatal("unexpected output", err)
	}
}
