//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"gelt/internal/shadowfleet"
)

func runJournalCLI(t *testing.T, exit int, args ...string) []byte {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, append([]string{"-test.run=^TestReplayCLI$", "--"}, args...)...) // #nosec G204 -- this test executable, synthetic inputs
	cmd.Env = []string{"GELT_FLEET_TEST_CHILD=1"}
	out, err := cmd.Output()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit {
		t.Fatalf("want exit %d, got %v %s", exit, err, out)
	}
	return out
}

func TestVerifyJournalCLI(t *testing.T) {
	state := collectorScratch(t)
	var tape strings.Builder
	tape.WriteString("symbol,t,o,h,l,c,v\n")
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&tape, "BTC/USD,2024-01-%02dT00:00:00Z,%d,200,1,%d,1\n", i, 100+i, 100+i)
	}
	input := digestFixture(t, collectorScratch(t), "bars.csv", []byte(tape.String()))
	runJournalCLI(t, 0, "-mode", "replay", "-state", state, "-manifests", "manifests/daily", "-tape", input)
	path := filepath.Join(state, "btc-daily.jsonl")
	read := func(p string) []byte {
		t.Helper()
		raw, err := os.ReadFile(p) // #nosec G304 -- generated fixture
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw := read(path)
	args := []string{"-op", "verify-journal", "-journal", path}
	redirect, err := os.Open(path) // #nosec G304 -- read-only alias of the synthetic fixture
	if err != nil {
		t.Fatal(err)
	}
	if verifyJournal(args, redirect) != errJournalRedirect {
		t.Fatal("accepted output alias")
	}
	if err := redirect.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(collectorScratch(t), "report.json")
	out := runJournalCLI(t, 0, append(args, "-out", dst)...)
	var exact bytes.Buffer
	if verifyJournal(append(args, fmt.Sprintf("-max-bytes=%d", len(raw))), &exact) != nil || !bytes.Equal(out, exact.Bytes()) {
		t.Fatal("exact JSONL quota")
	}
	refuseJournalSet(t, append(args, fmt.Sprintf("-max-bytes=%d", len(raw)-1))...)
	var got journalReport
	info, err := os.Lstat(dst)
	if err != nil || info.Mode() != 0600 || !bytes.Equal(read(dst), out) || !bytes.Equal(read(path), raw) ||
		json.Unmarshal(out, &got) != nil || !got.Valid || got.Events != 8 || got.Drift == nil || got.Drift.String() != "0.00" ||
		len(got.StateHash) != 64 || !bytes.Contains(raw, []byte(got.StateHash)) {
		t.Fatalf("receipt %s %v", out, err)
	}
	if !bytes.Equal(runJournalCLI(t, 0, "--journal="+path, "--op=verify-journal"), out) {
		t.Fatal("unstable report")
	}
	lines := strings.Split(string(raw), "\n")
	buy := 0
	for i, line := range lines {
		if strings.Contains(line, `"Side":"buy"`) {
			buy = i
			break
		}
	}
	if buy == 0 {
		t.Fatal("synthetic tape must exercise a buy")
	}
	hash := strings.Split(lines[1], `"StateHash":"`)[1]
	bad := []byte(lines[1])
	bad[len(bad)-len(hash)] ^= 1
	for _, tc := range []struct {
		code        string
		index       int
		replacement string
	}{
		{"TRUNCATED_JSON", 7, lines[7][:12]},
		{"HASH_MISMATCH", 1, string(bad)},
		{"DUPLICATE_BAR", 1, lines[0]},
		{"NON_MONOTONIC_TS", 1, strings.Replace(lines[1], "2024-01-02", "2023-12-31", 1)},
		{"NEGATIVE_BALANCE", buy, strings.Replace(lines[buy], `"Gross":"10000"`, `"Gross":"10001"`, 1)},
		{"CONSERVATION_DRIFT", buy, strings.Replace(lines[buy], `"FeeUSD":"25"`, `"FeeUSD":"25000000000000000001/1000000000000000000"`, 1)},
	} {
		t.Run(tc.code, func(t *testing.T) {
			copyLines := append([]string(nil), lines...)
			copyLines[tc.index] = tc.replacement
			data := []byte(strings.Join(copyLines, "\n"))
			if tc.code == "TRUNCATED_JSON" {
				data = data[:len(data)-1]
			}
			file := digestFixture(t, collectorScratch(t), "btc-daily.jsonl", data)
			report := filepath.Join(collectorScratch(t), "error.json")
			output := runJournalCLI(t, 1, "-op=verify-journal", "-journal", file, "-out", report)
			var failure journalReport
			want := journalReport{Code: tc.code, LineNumber: tc.index + 1}
			if json.Unmarshal(output, &failure) != nil || failure != want || !bytes.Equal(output, read(report)) || !bytes.Equal(data, read(file)) {
				t.Fatalf("got %s want %+v", output, want)
			}
		})
	}
	for _, extra := range [][]string{{"-out", path}, {"-out", dst}, {"-op", "collect-bars"}, {"-journal", path}, {"-mode", "live-forward"}, {"-env-file", "unused"}, {"--"}, {"extra"}} {
		if len(runJournalCLI(t, 1, append(args, extra...)...)) != 0 {
			t.Fatal(extra)
		}
	}
	if !bytes.Equal(read(path), raw) || !bytes.Equal(out, read(dst)) {
		t.Fatal("overwrote existing file")
	}
}

func TestVerifyJournalConfinement(t *testing.T) {
	root := collectorScratch(t)
	path := digestFixture(t, root, "btc-daily.jsonl", []byte("{}\n"))
	reject := func(file string) {
		t.Helper()
		var out bytes.Buffer
		if verifyJournal([]string{"-op", "verify-journal", "-journal", file}, &out) == nil || out.Len() != 0 {
			t.Fatal(file, out.String())
		}
	}
	reject("btc-daily.jsonl")
	reject(root + "/./btc-daily.jsonl")
	link := filepath.Join(collectorScratch(t), "btc-daily.jsonl")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject(link)
	dir := filepath.Join(collectorScratch(t), "alias")
	if err := os.Symlink(root, dir); err != nil {
		t.Fatal(err)
	}
	reject(filepath.Join(dir, "btc-daily.jsonl"))
	fifo := filepath.Join(collectorScratch(t), "btc-daily.jsonl")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	reject(fifo)
	if err := os.Chmod(path, 0640); err != nil { // #nosec G302 -- deliberate group-readable synthetic refusal fixture
		t.Fatal(err)
	}
	reject(path)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	reject(path)
	if !journalRequested([]string{"-mode", "live-forward", "positional", "--journal=x"}) || verifyJournal(nil, io.Discard) == nil {
		t.Fatal("legacy dispatch escape")
	}
}

func refuseJournalSet(t *testing.T, args ...string) {
	t.Helper()
	var out bytes.Buffer
	if verifyJournal(args, &out) == nil || out.Len() != 0 {
		t.Fatalf("accepted %q: %s", args, out.Bytes())
	}
}

func TestVerifyJournalSetCLI(t *testing.T) {
	root, now, _ := books818(t)
	args := []string{"-op=verify-journal", "-shadow-root", root}
	refuseJournalSet(t, args...)
	ledger818(t, root, "closed")
	var total int64
	var files [4][]byte
	for i, rel := range shadowfleet.JournalPaths() {
		raw, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- synthetic publications
		if err != nil {
			t.Fatal(err)
		}
		files[i] = raw
		total += int64(len(raw))
	}
	base := append(args, fmt.Sprintf("-max-bytes=%d", total))
	raw := runJournalCLI(t, 0, base...)
	var got shadowfleet.JournalSummary
	if json.Unmarshal(raw, &got) != nil || !got.Valid || !got.Tier3Locked || got.OwnerBTCFloor.String() != "0.000207247" ||
		got.BytesUsed != total || got.MaxBytes != total || got.PermissionsChecked != 4 || got.TailsChecked != 4 ||
		!bytes.Equal(raw, runJournalCLI(t, 0, base...)) || bytes.Contains(raw, []byte(root)) {
		t.Fatalf("bad summary %s", raw)
	}
	// Exercise main's operator dispatch without either reserved flag.
	// Other operators share -shadow-root, so the op must select this path.
	defaultRaw := runJournalCLI(t, 0, args...)
	var defaults shadowfleet.JournalSummary
	want := got
	want.MaxBytes = shadowfleet.DefaultJournalMaxBytes
	if json.Unmarshal(defaultRaw, &defaults) != nil || defaults != want ||
		!bytes.Equal(defaultRaw, runJournalCLI(t, 0, "-op", "verify-journal", "--shadow-root="+root)) {
		t.Fatalf("default quota dispatch: %s", defaultRaw)
	}
	for i, rel := range shadowfleet.JournalPaths() {
		r := got.Receipts[i]
		after, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- synthetic publications
		if err != nil || !bytes.Equal(after, files[i]) || r.Path != rel || r.Bytes != int64(len(files[i])) ||
			i < 3 && r.AsOf.Format("2006-01-02") != now.Format("2006-01-02") || i == 3 && r.AsOf.Format("2006-01-02") != "2025-02-19" {
			t.Fatal(rel, r, err)
		}
	}
	for _, bad := range []string{"0", "-1", "+1", "01", "1e8", "9223372036854775808", fmt.Sprint(total - 1)} {
		refuseJournalSet(t, append(args, "-max-bytes="+bad)...)
	}
	for _, bad := range []string{"-journal=x", "-out=x", "-max-bytes=1", "-mode=replay", "-shadow-root=" + root} {
		refuseJournalSet(t, append(base, bad)...)
	}
	for _, rel := range shadowfleet.JournalPaths() {
		path := filepath.Join(root, rel)
		fd, err := os.Open(filepath.Clean(path))
		if err != nil {
			t.Fatal(err)
		}
		if verifyJournal(args, fd) != errJournalRedirect {
			t.Fatal("output alias", rel)
		}
		if err := fd.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVerifyJournalSetCorruption(t *testing.T) {
	root, _, _ := books818(t)
	ledger818(t, root, "closed")
	args := []string{"-op=verify-journal", "-shadow-root", root}
	for i, rel := range shadowfleet.JournalPaths() {
		t.Run(filepath.Base(rel), func(t *testing.T) {
			path := filepath.Join(root, rel)
			raw, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				t.Fatal(err)
			}
			bad := [][]byte{raw[:len(raw)-1], raw[:len(raw)/2], append(bytes.Clone(raw), '\n'), append(bytes.Clone(raw), '{', '}'),
				append([]byte(`{"tier3_locked":false,`), raw[1:]...), append([]byte(`{"owner_btc_floor":"0.000207246",`), raw[1:]...),
				bytes.Replace(raw, []byte(`"tier3_locked":true`), []byte(`"tier3_locked":false`), 1)}
			switch i {
			case 0, 1:
				bad = append(bad, bytes.Replace(raw, []byte(`"bars_processed":`), []byte(`"bars_processed":9`), 1))
			case 2:
				bad = append(bad, bytes.Replace(raw, []byte(`"verified":true`), []byte(`"verified":false`), 1))
			case 3:
				bad = append(bad, bytes.Replace(raw, []byte(`"realized_usd":40`), []byte(`"realized_usd":40.000000000000000001`), 1),
					bytes.Replace(raw, []byte("2025-02-07"), []byte("2025-02-06"), 1))
			}
			for j, data := range bad {
				if bytes.Equal(data, raw) {
					t.Fatal("mutation missed", j)
				}
				digestFixture(t, filepath.Dir(path), filepath.Base(path), data)
				refuseJournalSet(t, args...)
				after, err := os.ReadFile(filepath.Clean(path))
				if err != nil || !bytes.Equal(after, data) {
					t.Fatal("repaired input", j, err)
				}
			}
			digestFixture(t, filepath.Dir(path), filepath.Base(path), raw)
		})
	}
	if err := verifyJournal(args, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyJournalSetConfinement(t *testing.T) {
	root, _, _ := books818(t)
	ledger818(t, root, "hold")
	args := []string{"-op=verify-journal", "-shadow-root", root}
	if err := verifyJournal(args, io.Discard); err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range shadowfleet.JournalPaths() {
		path := filepath.Join(root, rel)
		check(os.Chmod(path, 0640)) // #nosec G302 -- unsafe synthetic permission
		refuseJournalSet(t, args...)
		check(os.Chmod(path, 0600))
		check(os.Link(path, path+".alias"))
		refuseJournalSet(t, args...)
		check(os.Remove(path + ".alias"))
		check(os.Rename(path, path+".saved"))
		refuseJournalSet(t, args...)
		check(os.Symlink(path+".saved", path))
		refuseJournalSet(t, args...)
		check(os.Rename(path+".saved", path))
	}
	dir := filepath.Join(root, "options-audit")
	check(os.Chmod(dir, 0750)) // #nosec G302 -- unsafe synthetic permission
	refuseJournalSet(t, args...)
	check(os.Chmod(dir, 0700)) // #nosec G302 -- restore owner-only fixture directory
	check(os.Rename(dir, dir+".saved"))
	check(os.Symlink(dir+".saved", dir))
	refuseJournalSet(t, args...)
	check(os.Remove(dir))
	check(os.Rename(dir+".saved", dir))
	alias := filepath.Join(collectorScratch(t), "alias")
	check(os.Symlink(root, alias))
	for _, path := range []string{alias, root + "/.", root + "/../" + filepath.Base(root)} {
		refuseJournalSet(t, "-op=verify-journal", "-shadow-root", path)
	}
	check(verifyJournal(args, io.Discard))
}

func TestJournalSetRepin(t *testing.T) {
	path := collectorScratch(t)
	root, err := digestRoot(path, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	rel := shadowfleet.JournalPaths()[0]
	file := digestFixture(t, filepath.Join(path, filepath.Dir(rel)), filepath.Base(rel), []byte("{}"))
	dir, err := digestChild(root, filepath.Dir(rel), true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Lstat(filepath.Base(rel))
	if err != nil {
		t.Fatal(err)
	}
	reader := journalReader{sources: map[string]journalSource{rel: {dir, info}}}
	if !reader.unchanged(path, root) {
		t.Fatal("stable source rejected")
	}
	if err := os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	digestFixture(t, filepath.Dir(file), filepath.Base(file), []byte("{}"))
	if reader.unchanged(path, root) {
		t.Fatal("same-size exchange accepted")
	}
}
