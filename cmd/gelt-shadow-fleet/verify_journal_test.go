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
