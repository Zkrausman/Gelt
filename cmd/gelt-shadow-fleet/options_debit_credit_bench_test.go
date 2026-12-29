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

	"gelt/internal/money"
	"gelt/internal/options"
)

func debitCreditInput(t *testing.T, missing bool) string {
	t.Helper()
	path := rollBenchFixtureFile(t, missing)
	raw, err := gateRead(path)
	if err != nil {
		t.Fatal(err)
	}
	// Fit the paired credit collateral under $250.
	raw = bytes.ReplaceAll(raw, []byte("C00105000"), []byte("C00102000"))
	raw = bytes.ReplaceAll(raw, []byte(`"SPY":"101"`), []byte(`"SPY":"100.25"`))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDebitCreditBenchCLI(t *testing.T) {
	dir := privateReplayDir(t)
	input := debitCreditInput(t, false)
	path, md := filepath.Join(dir, "report.json"), filepath.Join(dir, "report.md")
	args := []string{"-op", optionsVerticalBenchOp, "-fixture", input, "-out", path, "-markdown", md}
	raw := runOperatorCLI(t, 0, args...)
	var r options.DebitCreditReport
	if err := json.Unmarshal(raw, &r); err != nil || r.Schema != "gelt.options.debit_credit_bench.v1" ||
		r.CloseDTE != 2 || !r.Synthetic || !r.Tier3Locked || r.LiveAllocated != "0.00" || r.OptionsLiveUnlockUSD != "2500.00" ||
		r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Aggregate.Debit.Net != money.MustParse("22.38") || r.Aggregate.Credit.Net != money.MustParse("-67.62") {
		t.Fatal(err, string(raw))
	}
	root := watchTestRoot(t, dir)
	data, err := readPrivate(root, "report.json", snapshotLimit)
	if err != nil || !bytes.Equal(raw, data) || !bytes.HasSuffix(raw, []byte("\n")) ||
		!bytes.Equal(raw, runOperatorCLI(t, 0, "-fixture", input, "--op="+optionsVerticalBenchOp, "-close-dte=2")) {
		t.Fatal("unstable or nonprivate JSON", err)
	}
	table, err := readPrivate(root, "report.md", snapshotLimit)
	if err != nil || !bytes.Equal(table, debitCreditMarkdown(r)) || !bytes.Contains(table, []byte("No fill evidence")) ||
		!bytes.Contains(table, []byte("| SPY | Debit | 22.38 | 20 | 2.62 | 52.62 |")) ||
		!bytes.Contains(table, []byte("| ALL | Credit | -67.62 | 20 | 2.62 | 202.62 |")) {
		t.Fatal(err, string(table))
	}
	if len(runOperatorCLI(t, 1, args...)) != 0 || len(runOperatorCLI(t, 1, append(args[:4:4], "-markdown", md)...)) != 0 {
		t.Fatal("overwrote report")
	}
	for _, extra := range [][]string{{"-op", "collect-options"}, {"-env-file", "blocked"}, {"-mode", "live-forward"}} {
		if len(runOperatorCLI(t, 1, append(args[:4:4], extra...)...)) != 0 {
			t.Fatal(extra)
		}
	}
}

func TestDebitCreditBenchCLIRefusals(t *testing.T) {
	dir := privateReplayDir(t)
	input := debitCreditInput(t, false)
	path := filepath.Join(dir, "out.json")
	args := []string{"-op", optionsVerticalBenchOp, "-fixture", input, "-out", path}
	reject := func(a []string) {
		t.Helper()
		var out bytes.Buffer
		if optionsDebitCreditBench(a, &out) == nil || out.Len() != 0 {
			t.Fatal("accepted", a)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("published on refusal", err)
		}
	}
	for _, arg := range []string{"-fee=0", "-close-dte=1", "-close-dte=02", "-close-dte=45", "--", "extra", "-markdown=relative.md", "-fixture=" + input} {
		reject(append(slices.Clone(args), arg))
	}
	link := filepath.Join(dir, "alias.json")
	fifo := filepath.Join(dir, "pipe.json")
	parent := filepath.Join(dir, "parent")
	if os.Symlink(input, link) != nil || os.Symlink(filepath.Dir(input), parent) != nil || syscall.Mkfifo(fifo, 0600) != nil {
		t.Fatal("fixture setup")
	}
	for _, bad := range []string{debitCreditInput(t, true), link, fifo, filepath.Join(parent, filepath.Base(input)), "relative.json"} {
		a := slices.Clone(args)
		a[3] = bad
		reject(a)
	}
	if err := os.Chmod(input, 0644); err != nil { // #nosec G302 -- deliberately invalid fixture mode
		t.Fatal(err)
	}
	reject(args)
	if os.Chmod(input, 0600) != nil || os.Link(input, filepath.Join(dir, "hard.json")) != nil {
		t.Fatal("hardlink setup")
	}
	reject(args)
}

func TestDebitCreditBenchCLIWireRatios(t *testing.T) {
	input := debitCreditInput(t, false)
	raw, err := gateRead(input)
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]json.RawMessage
	var days []json.RawMessage
	if json.Unmarshal(raw, &fixture) != nil || json.Unmarshal(fixture["observations"], &days) != nil {
		t.Fatal("invalid synthetic input")
	}
	// Two unpriceable sessions followed by the original funded pair.
	bad := bytes.Replace(days[0], []byte(`"bid":"1.40"`), []byte(`"bid":"0"`), 1)
	days = slices.Insert(days, 0, bytes.ReplaceAll(bad, []byte("02-07"), []byte("02-05")),
		bytes.ReplaceAll(bad, []byte("02-07"), []byte("02-06")))
	fixture["initial_cash_usd"] = json.RawMessage(`"333"`)
	fixture["observations"], err = json.Marshal(days)
	if err != nil {
		t.Fatal(err)
	}
	run := func() []byte {
		t.Helper()
		data, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
		return runOperatorCLI(t, 0, "-op", optionsVerticalBenchOp, "-fixture", input)
	}
	type metrics struct {
		Availability *money.WireDecimal `json:"fill_availability_ratio"`
		Compliance   *money.WireDecimal `json:"forced_close_compliance"`
		Efficiency   *money.WireDecimal `json:"collateral_efficiency"`
		Drawdown     money.WireDecimal  `json:"max_drawdown_pct"`
		Net          money.Decimal      `json:"net_pnl_usd"`
		Fees         money.Decimal      `json:"fees_usd"`
		Peak         money.Decimal      `json:"peak_collateral_usd"`
	}
	type row struct{ Debit, Credit metrics }
	var report struct {
		Roots     []row
		Aggregate row
	}
	out := run()
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("wire decode: %v\n%s", err, out)
	}
	if len(report.Roots) != 1 || !bytes.Equal(out, run()) {
		t.Fatal("unstable report")
	}
	md := filepath.Join(privateReplayDir(t), "ratios.md")
	if !bytes.Equal(out, runOperatorCLI(t, 0, "-op", optionsVerticalBenchOp, "-fixture", input, "-markdown", md)) {
		t.Fatal("markdown changed JSON")
	}
	table, err := gateRead(md)
	if err != nil || !bytes.Contains(table, []byte("| 0.425314 | 0.333333 | 1.000000 | 4.897898 |")) {
		t.Fatal(err, string(table))
	}
	for _, pair := range []row{report.Roots[0], report.Aggregate} {
		for _, m := range []metrics{pair.Debit, pair.Credit} {
			if m.Availability == nil || m.Availability.String() != "0.333333333333333333" ||
				m.Compliance == nil || m.Compliance.String() != "1.000000000000000000" ||
				m.Efficiency == nil || m.Fees != money.MustParse("2.62") {
				t.Fatal(m)
			}
		}
		d, c := pair.Debit, pair.Credit
		if d.Efficiency.String() != "0.425313568985176739" || c.Efficiency.String() != "-0.333728161089724608" ||
			d.Drawdown.String() != "4.897897897897897898" || c.Drawdown.String() != "20.306306306306306306" ||
			d.Net != money.MustParse("22.38") || c.Net != money.MustParse("-67.62") ||
			d.Peak != money.MustParse("52.62") || c.Peak != money.MustParse("202.62") {
			t.Fatal(pair)
		}
	}
	fixture["observations"], err = json.Marshal(days[3:])
	if err != nil {
		t.Fatal(err)
	}
	out = run()
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"fill_availability_ratio", "forced_close_compliance", "collateral_efficiency"} {
		if bytes.Count(out, []byte(`"`+key+`":null`)) != 4 {
			t.Fatal(key, string(out))
		}
	}
}
