//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/options"
)

func TestAuditOptionsCorpusCLI(t *testing.T) {
	dir := privateReplayDir(t)
	// Two intraday captures require exact, distinct observations. Write
	// them in reverse order and include a later date after a gap.
	late := writeReplayDay(t, dir, 15, "15:00:00")
	early := writeReplayDay(t, dir, 15, "14:00:00")
	last := writeReplayDay(t, dir, 8, "15:00:00")
	clocks := observationFile(t, filepath.Base(late)+"=2025-02-06T15:15:00.000000001Z\n"+
		filepath.Base(early)+"=2025-02-06T14:15:00Z\n"+filepath.Base(last)+"=2025-02-13T15:00:00Z\n")
	args := []string{"-op", "audit-options-corpus", "-dir", dir, "-observed-at-file", clocks}
	raw := runOperatorCLI(t, 0, args...)
	var r options.CorpusAudit
	if err := json.Unmarshal(raw, &r); err != nil || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.Feed != "indicative" || r.Disclaimer != "Indicative != OPRA" ||
		r.Qualification != "NOT_QUALIFIED" || r.ContractTermsStatus != "UNVERIFIED_CONTRACT_TERMS" ||
		r.CloseDTE != 2 || len(r.Roots) != 3 || r.Aggregate.Captures != 3 || r.Aggregate.Quotes != 6 ||
		r.Aggregate.UnverifiedQuotes != 6 || r.Aggregate.RejectedStale != 2 || r.Aggregate.DebitCandidates != 1 ||
		r.Aggregate.EligibleDebitPairs != 0 || r.Roots["SPY"].Quotes != 6 || r.Roots["QQQ"].Captures != 0 ||
		r.Roots["IBIT"].MedianSpreadBPS != nil {
		t.Fatal(string(raw), err)
	}
	want, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, append(want, '\n')) ||
		!bytes.Equal(raw, runOperatorCLI(t, 0, append(args[2:], "--op=audit-options-corpus")...)) {
		t.Fatal("inconsistent JSON", err)
	}
	const row = `{"multiplier":"100","deliverable_shares":"100","adjusted":false}`
	terms := observationFile(t, `{"SPY250221C00100000":`+row+`,"SPY250221C00105000":`+row+`}`)
	args = append(args, "-contract-terms-file", terms, "-close-dte", "14")
	raw = runOperatorCLI(t, 0, args...)
	var verified options.CorpusAudit
	if err := json.Unmarshal(raw, &verified); err != nil || verified.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" ||
		verified.CloseDTE != 14 || verified.Aggregate.EligibleDebitPairs != 1 || verified.Aggregate.EligibleCreditPairs != 0 ||
		verified.Roots["SPY"].EligibleDebitPairs != 1 || verified.Aggregate.UnverifiedQuotes != 0 {
		t.Fatal(string(raw), err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 3 {
		t.Fatal("modified inventory", err)
	}
	if out := runOperatorCLI(t, 1, args[:4]...); len(out) != 0 {
		t.Fatal("inferred observation time", string(out))
	}
}

func TestAuditOptionsCorpusArguments(t *testing.T) {
	dir := privateReplayDir(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	args := []string{"-op", optionsAuditOp, "-dir", dir}
	if out := runOperatorCLI(t, 0, args...); !bytes.Contains(out, []byte(`"contract_terms_status":"UNVERIFIED_CONTRACT_TERMS"`)) {
		t.Fatal(string(out))
	}
	for _, extra := range [][]string{
		{"-op", "collect-options"}, {"--op=replay-options-snapshots"}, {"-watch-file", "unused"},
		{"-env-file", "unused"}, {"-mode", "live-forward"}, {"-paper"}, {"-spine"},
	} {
		if out := runOperatorCLI(t, 1, append(args, extra...)...); len(out) != 0 {
			t.Fatal(extra, string(out))
		}
	}
	for _, extra := range [][]string{
		{"-op", optionsAuditOp}, {"-dir", dir}, {"-contract-terms-file", ""},
		{"-close-dte", "1"}, {"-close-dte=45"}, {"-close-dte=02"}, {"-close-dte=2", "-close-dte=2"},
		{"-observed-at-file", observationFile(t, "invalid")}, {"-contract-terms-file", "relative.json"},
		{"-contract-terms-file", observationFile(t, `{"SPY250221C00100000":{},"SPY250221C00100000":{}}`)},
		{"--"}, {"extra"},
	} {
		var out bytes.Buffer
		if err := auditOptionsCorpus(append(args, extra...), &out); err == nil || out.Len() != 0 {
			t.Fatal(extra, out.String())
		}
	}
}

func TestAuditOptionsCorpusPrivateFiles(t *testing.T) {
	dir := privateReplayDir(t)
	path := writeReplayDay(t, dir, 15, "00:00:00")
	terms := observationFile(t, "{}")
	check := func(dir, file string, valid bool) {
		t.Helper()
		var out bytes.Buffer
		err := auditOptionsCorpus([]string{"-op", optionsAuditOp, "-dir", dir, "-contract-terms-file", file}, &out)
		if (err == nil) != valid || (out.Len() > 0) != valid {
			t.Fatal(dir, file, out.String(), err)
		}
	}
	check(dir, terms, true)
	check(privateReplayDir(t), terms, false)
	check(dir, filepath.Dir(terms)+"/./"+filepath.Base(terms), false)
	for _, file := range []string{path, terms} {
		if err := os.Chmod(file, 0400); err != nil {
			t.Fatal(err)
		}
		check(dir, terms, false)
		if err := os.Chmod(file, 0600); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(privateReplayDir(t), filepath.Base(file))
		if err := os.Link(file, alias); err != nil {
			t.Fatal(err)
		}
		check(dir, terms, false)
		if err := os.Remove(alias); err != nil {
			t.Fatal(err)
		}
		check(dir, terms, true)
	}
	if err := os.Symlink(terms, terms+".sym"); err != nil {
		t.Fatal(err)
	}
	check(dir, terms+".sym", false)
	if err := os.Symlink(dir, dir+".sym"); err != nil {
		t.Fatal(err)
	}
	check(dir+".sym", terms, false)
	if err := os.Rename(path, filepath.Join(dir, strings.Repeat("0", 64)+".json")); err != nil {
		t.Fatal(err)
	}
	check(dir, terms, false)
}
