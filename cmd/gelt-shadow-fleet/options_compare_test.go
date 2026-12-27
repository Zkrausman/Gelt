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

func compareFlags(t *testing.T) ([]string, string) {
	t.Helper()
	return compareQuoteFlags(t, "1", "1.05", "0.6", "0.7")
}

func compareQuoteFlags(t *testing.T, bid, ask, wingBid, wingAsk string) ([]string, string) {
	t.Helper()
	dir := privateReplayDir(t)
	const lower, upper = "SPY250221C00100000", "SPY250221C00101000"
	for _, day := range []string{"2025-02-07", "2025-02-06"} {
		at := day + "T00:00:00Z"
		record := chainRecord{day, "indicative", []chainQuote{
			{lower, bid, ask, at}, {upper, wingBid, wingAsk, at},
		}}
		raw, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw))), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(privateReplayDir(t), "terms.json")
	const row = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	if err := os.WriteFile(path, fmt.Appendf(nil, `{"%s":%s,"%s":%s}`, lower, row, upper, row), 0600); err != nil {
		t.Fatal(err)
	}
	return []string{"--op=compare-options-strategies", "-dir", dir, "-roots=SPY", "-spots=SPY=100", "-cash=250", "-fee=0.65", "-close-dte=14"}, path
}

func TestCompareOptionsCLI(t *testing.T) {
	args, terms := compareFlags(t)
	var report options.StrategyComparison
	data := runOperatorCLI(t, 0, args...)
	if json.Unmarshal(data, &report) != nil || report.ContractTermsStatus != "UNVERIFIED_CONTRACT_TERMS" ||
		len(report.FeeStress) != 3 || report.FeeStress[0].Credit != nil || report.FeeStress[0].Debit.Cycles["SPY"] != 1 ||
		report.CooldownSessions != 1 || bytes.Count(data, []byte(`"credit":null`)) != 3 {
		t.Fatal(string(data))
	}
	args = append(args, "-contract-terms-file", terms, "-cooldown-sessions=2")
	data = runOperatorCLI(t, 0, args...)
	if json.Unmarshal(data, &report) != nil || report.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" ||
		!report.Tier3Locked || report.Route != "ROUTE_SHADOW_ONLY" || report.OptionsLiveUnlockUSD != "2500.00" ||
		report.Feed != "indicative" || report.Disclaimer != "Indicative != OPRA" || report.Qualification != "NOT_QUALIFIED" ||
		report.CooldownSessions != 2 || report.CloseDTE != 14 || len(report.Observations) != 2 ||
		report.Observations[0].At.Day() != 6 || report.Observations[1].At.Day() != 7 ||
		len(report.FeeStress) != 3 || report.FeeStress[2].Credit == nil ||
		report.FeeStress[2].Credit.FinalEquity != money.MustParse("227.2") ||
		report.FeeStress[2].Debit.FinalEquity != money.MustParse("227.2") {
		t.Fatal(string(data))
	}
	single := slices.Concat([]string{"-op", optionsCompareOp, "-root", "SPY", "-spot", "100"}, args[1:3], args[5:])
	var out bytes.Buffer
	if err := replayOptionsSnapshots(single, &out); err != nil || !bytes.Equal(data, out.Bytes()) {
		t.Fatal(err, out.String())
	}
	for _, flag := range []string{"-rolling", "-kind=credit", "-op=collect-options", "-mode=live-forward", "-watch-file=x",
		"-env-file=x", "-contract-terms-file=x", "-fee=1", "-cooldown-sessions=1", "-spot=1", "--", "extra"} {
		refuseOptionsReplay(t, append(args, flag)...)
	}
	if got := runOperatorCLI(t, 1, append(args, "-op=replay-options-snapshots")...); len(got) != 0 {
		t.Fatal(string(got))
	}
	for i, flag := range map[int]string{3: "-roots=SPY,SPY", 4: "-spots=SPY=1e2", 5: "-cash=250.00000000000001",
		6: "-fee=1e-3", 7: "-close-dte=1", 9: "relative.json", 10: "-cooldown-sessions=0"} {
		bad := slices.Clone(args)
		bad[i] = flag
		refuseOptionsReplay(t, bad...)
	}
}

func TestCompareOptionsTermsAndPrivateExport(t *testing.T) {
	args, terms := compareFlags(t)
	args = append(args, "-contract-terms-file", terms)
	parent := privateReplayDir(t)
	root := watchTestRoot(t, parent)
	path := filepath.Join(parent, "comparison.json")
	var want bytes.Buffer
	if err := replayOptionsSnapshots(args, &want); err != nil {
		t.Fatal(err)
	}
	export := append(slices.Clone(args), "-out", path)
	var previous os.FileInfo
	for range 2 {
		var out bytes.Buffer
		if err := replayOptionsSnapshots(export, &out); err != nil || !bytes.Equal(want.Bytes(), out.Bytes()) {
			t.Fatal(err, out.String())
		}
		data, err := root.ReadFile("comparison.json")
		if err != nil || !bytes.Equal(data, want.Bytes()) {
			t.Fatal(err, string(data))
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 ||
			previous != nil && os.SameFile(info, previous) {
			t.Fatal(info, err)
		}
		previous = info
	}
	alias := filepath.Join(privateReplayDir(t), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(parent, "notes")
	if err := os.WriteFile(unrelated, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"relative.json", parent + "/./other", terms, filepath.Join(args[2], "out.json"),
		filepath.Join(alias, "comparison.json"), link, unrelated} {
		refuseOptionsReplay(t, append(args, "-out", target)...)
	}
	if data, err := root.ReadFile("notes"); err != nil || string(data) != "private" {
		t.Fatal(err, string(data))
	}
	hard := filepath.Join(privateReplayDir(t), "hard")
	if err := os.Link(path, hard); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, export...)
	if err := os.Remove(hard); err != nil {
		t.Fatal(err)
	}
	termRoot := watchTestRoot(t, filepath.Dir(terms))
	raw, err := termRoot.ReadFile("terms.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"{}", strings.Replace(string(raw), `"100"`, `"10"`, 1),
		strings.Replace(string(raw), "false", "true", 1), strings.Replace(string(raw), `"adjusted"`, `"cash":"1","adjusted"`, 1)} {
		if err := termRoot.WriteFile("terms.json", []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		refuseOptionsReplay(t, export...)
	}
	if data, err := root.ReadFile("comparison.json"); err != nil || !bytes.Equal(data, want.Bytes()) {
		t.Fatal("prior receipt changed", err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 3 {
		t.Fatal("staging file leaked", entries, err)
	}
}

func TestCompareVerticalSelectorCLI(t *testing.T) {
	args, terms := compareFlags(t)
	refuseOptionsReplay(t, append(slices.Clone(args), "-select-vertical")...)
	args = append(args, "-contract-terms-file", terms)
	var previous bytes.Buffer
	if err := compareOptionsStrategies(args, &previous); err != nil {
		t.Fatal(err)
	}
	var legacy options.StrategyComparison
	if json.Unmarshal(previous.Bytes(), &legacy) != nil {
		t.Fatal(previous.String())
	}
	raw, err := json.Marshal(legacy)
	if err != nil || !bytes.Equal(append(raw, '\n'), previous.Bytes()) {
		t.Fatal("default encoding changed")
	}
	parent := privateReplayDir(t)
	root := watchTestRoot(t, parent)
	path := filepath.Join(parent, "selection.json")
	args = append(args, "-select-vertical", "-out", path)
	for range 2 {
		data := runOperatorCLI(t, 0, args...)
		saved, err := root.ReadFile("selection.json")
		var report options.VerticalComparison
		if err != nil || !bytes.Equal(data, saved) || json.Unmarshal(data, &report) != nil ||
			report.Selector == nil || len(report.Selector.Selections) != 3 || report.Selector.MaxDragBPS != 150 ||
			report.Selector.Cap != money.Int(75) {
			t.Fatal(err, string(data))
		}
		for _, row := range report.Selector.Selections {
			if row.Kind != "NONE" || row.Closed != "" || !row.Committed.IsZero() {
				t.Fatal(row)
			}
		}
		raw, err = json.Marshal(report.StrategyComparison)
		if err != nil || !bytes.Equal(append(raw, '\n'), previous.Bytes()) {
			t.Fatal("control drift")
		}
	}
	for _, arg := range []string{"--select-vertical", "-select-vertical=true", "-select-vertical=false"} {
		refuseOptionsReplay(t, append(slices.Clone(args), arg)...)
	}
}

func TestCompareFundedVerticalCLI(t *testing.T) {
	args, terms := compareQuoteFlags(t, "1.094", "1.1", "0.7", "0.7")
	data := runOperatorCLI(t, 0, append(args, "--select-vertical", "-contract-terms-file", terms)...)
	var report options.VerticalComparison
	if json.Unmarshal(data, &report) != nil || report.Selector == nil || len(report.Selector.Selections) != 3 {
		t.Fatal(string(data))
	}
	for i, s := range report.Selector.Selections {
		if s.Kind != "debit" || s.Drag != money.Int(150) || s.Committed != money.Int(40).Add(s.Fees) ||
			s.Realized != money.MustParse("-0.6").Sub(s.Fees) || s.Multiplier != i+1 {
			t.Fatal(s)
		}
	}
}
