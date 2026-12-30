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

func TestAuditExportCLI(t *testing.T) {
	dir, parent := privateReplayDir(t), privateReplayDir(t)
	writeReplayDay(t, dir, 15, "00:00:00")
	args := []string{"-op", optionsAuditOp, "-dir", dir}
	want := runOperatorCLI(t, 0, args...)
	path := filepath.Join(parent, "audit.json")
	export := func(args []string) os.FileInfo {
		t.Helper()
		raw := runOperatorCLI(t, 0, append(args, "-out", path)...)
		saved, err := os.ReadFile(path) // #nosec G304 -- synthetic output in a test-owned directory
		if err != nil || !bytes.Equal(raw, saved) || !bytes.Equal(raw, want) {
			t.Fatal(err, string(raw), string(saved))
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 ||
			int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
			t.Fatal(info, err)
		}
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 1 || entries[0].Name() != "audit.json" {
			t.Fatal("staging leak", entries, err)
		}
		return info
	}
	initial := export(args)
	writeReplayDay(t, dir, 14, "00:00:00")
	want = runOperatorCLI(t, 0, args...)
	if os.SameFile(initial, export(args)) {
		t.Fatal("receipt rewritten in place")
	}
}

func TestAuditExportRefusals(t *testing.T) {
	dir, parent := privateReplayDir(t), privateReplayDir(t)
	capture := writeReplayDay(t, dir, 15, "00:00:00")
	private := observationFile(t, "{}")
	clock := observationFile(t, filepath.Base(capture)+"=2025-02-06T00:00:00Z\n")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-op", optionsAuditOp, "-dir", dir, "-observed-at-file", clock, "-contract-terms-file", private}
	path := filepath.Join(parent, "audit.json")
	var buf bytes.Buffer
	must(auditOptionsCorpus(append(args, "-out", path), &buf))
	original := bytes.Clone(buf.Bytes())
	refuse := func(target string, extra ...string) {
		t.Helper()
		buf.Reset()
		cmd := append(append(slices.Clone(args), "-out", target), extra...)
		if err := auditOptionsCorpus(cmd, &buf); err == nil || buf.Len() != 0 {
			t.Fatalf("published to %q", target)
		}
	}
	must(os.Symlink(path, path+".link"))
	must(os.Symlink(parent, parent+".link"))
	must(syscall.Mkfifo(path+".fifo", 0600))
	must(os.Mkdir(path+".dir", 0700))
	must(os.WriteFile(path+".other", []byte("unrelated"), 0600))
	for _, target := range []string{"", "audit.json", parent + "/./audit.json", path + ".link",
		filepath.Join(parent+".link", "audit.json"), path + ".fifo", path + ".dir", path + ".other",
		clock, private, capture, filepath.Join(dir, "new.json"), filepath.Join(parent, strings.Repeat("a", 64)+".json")} {
		refuse(target)
	}
	refuse(path, "--out="+path)
	must(os.Link(path, path+".hard"))
	refuse(path)
	must(os.Remove(path + ".hard"))
	must(os.Chmod(path, 0400))
	refuse(path)
	must(os.Chmod(path, 0600))
	lock, err := os.Open(parent) // #nosec G304 -- private fixture directory
	must(err)
	must(syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	refuse(path)
	must(lock.Close())
	must(os.WriteFile(capture, []byte("corrupt"), 0600))
	refuse(path)
	saved, err := os.ReadFile(path) // #nosec G304 -- private fixture receipt
	if err != nil || !bytes.Equal(saved, original) {
		t.Fatal("changed prior receipt", err)
	}
}

func TestAuditExportRechecks(t *testing.T) {
	for _, fault := range []string{"parent", "destination", "staged", "first write"} {
		t.Run(fault, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			parent := privateReplayDir(t)
			root, err := etfPrivateRoot(parent)
			must(err)
			defer func() { must(root.Close()) }()
			dir, err := root.Open(".")
			must(err)
			defer func() { must(dir.Close()) }()
			u := forwardUpdate{name: "audit.json", data: []byte("next")}
			var prior os.FileInfo
			if fault != "first write" {
				must(root.WriteFile(u.name, []byte("old"), 0600))
				prior, err = root.Lstat(u.name)
				must(err)
			}
			must(u.stage(root))
			want := "old"
			switch fault {
			case "parent":
				must(os.Rename(parent, parent+".away"))
				must(os.Mkdir(parent, 0700))
			case "destination", "first write":
				want = "new"
				must(root.WriteFile("other", []byte(want), 0600))
				must(root.Rename("other", u.name))
			case "staged":
				must(root.WriteFile(u.tmp, []byte("bad!"), 0600))
			}
			if commitAudit(root, parent, dir, &u, prior) == nil {
				t.Fatal("accepted publication race")
			}
			got, err := root.ReadFile(u.name)
			if err != nil || string(got) != want {
				t.Fatal(string(got), err)
			}
		})
	}
}

func TestAuditOptionsCorpusCalibrationRefusals(t *testing.T) {
	dir, dest := privateReplayDir(t), privateReplayDir(t)
	capture := writeReplayDay(t, dir, 15, "00:00:00")
	path := filepath.Join(dest, "options.calibration.json")
	args := []string{"-op", optionsAuditOp, "-dir", dir, "-calibration-out"}
	var buf bytes.Buffer
	if err := auditOptionsCorpus(append(args, path), &buf); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{
		{path}, {filepath.Join(dest, "new.json"), "-out", filepath.Join(dest, "other.json")},
		{filepath.Join(dest, "options.audit.json")}, {filepath.Join(dest, "options.ledger.json")},
		{capture}, {filepath.Join(dir, "new.json")},
		{"relative.json"}, {dest + "/./bad.json"}, {filepath.Join(dest, ".env.json")},
		{filepath.Join(dest, "SEALED-HOLDOUT-x.json")}, {filepath.Join(dest, strings.Repeat("b", 64)+".json")},
	} {
		var out bytes.Buffer
		if err := auditOptionsCorpus(append(args, extra...), &out); err == nil || out.Len() != 0 {
			t.Fatalf("unsafe calibration output %v", extra)
		}
	}
	saved, err := os.ReadFile(path) // #nosec G304 -- synthetic private publication
	if err != nil || !bytes.Equal(saved, buf.Bytes()) {
		t.Fatal("changed existing calibration", err)
	}
}
