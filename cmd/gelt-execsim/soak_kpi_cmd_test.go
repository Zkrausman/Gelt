package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"gelt/internal/observer"
)

const (
	soakRow   = `{"idempotency_key":"one","symbol":"GLD","side":"buy","fill_price":"100","fee_bps":"0"}`
	soakProof = `{"tier3_locked":true,"btc_balance_history":[{"bar_utc":"2025-01-02T15:00:00Z","qty":"0.000207247","available":"0.000207247"}],"order_outcomes":[{"idempotency_key":"one","status":"filled","filled_qty":"0.1"}]}`
)

func soakFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func soakArgs(t *testing.T, dir string) []string {
	t.Helper()
	return []string{"-paper-soak-kpi", soakFile(t, dir, "shadow.jsonl", soakRow),
		soakFile(t, dir, "paper.jsonl", strings.Replace(soakRow, "100", "100.1", 1)),
		"--min-fills", "1", "--evidence", soakFile(t, dir, "evidence.json", soakProof)}
}

func runSoakJSON(t *testing.T, args []string, want string) string {
	t.Helper()
	var out, diag bytes.Buffer
	err := run(args, nil, &out, &diag)
	var v observer.SoakKPIVerdict
	if (err == nil) != (want == "PASS") || diag.Len() != 0 || json.Unmarshal(out.Bytes(), &v) != nil || v.Verdict != want ||
		strings.Contains(out.String(), "private-marker") || err != nil && strings.Contains(err.Error(), "private-marker") {
		t.Fatalf("%v %s %s", err, out.String(), diag.String())
	}
	return out.String()
}

func TestSoakCLI(t *testing.T) {
	dir := t.TempDir()
	args := soakArgs(t, dir)
	first := runSoakJSON(t, args, "PASS")
	if second := runSoakJSON(t, args, "PASS"); second != first {
		t.Fatal("output changed", second)
	}
	var md bytes.Buffer
	if err := run(append(args, "--markdown"), nil, &md, io.Discard); err != nil ||
		!strings.Contains(md.String(), "# Paper soak — PASS") || !strings.Contains(md.String(), "| ETF | 1 | 10.000000000000 |") ||
		!strings.Contains(md.String(), "| Crypto | 0 | n/a |") {
		t.Fatal(err, md.String())
	}
	if raw := runSoakJSON(t, args[:5], "INSUFFICIENT_EVIDENCE"); !strings.Contains(raw, `"median_drift_bps":"10.000000000000"`) {
		t.Fatal(raw)
	}
	if raw, err := os.ReadFile(args[6]); err != nil || string(raw) != soakProof {
		t.Fatal("evidence changed", err)
	}
	for _, data := range []string{"", "private-marker", strings.Replace(soakProof, "true", "false", 1)} {
		args[6] = soakFile(t, dir, "invalid", data)
		runSoakJSON(t, args, "FAIL")
	}
}

func TestSoakFileGuards(t *testing.T) {
	dir := t.TempDir()
	args := soakArgs(t, dir)
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	large := soakFile(t, dir, "large", "")
	if err := os.Truncate(large, floorReportLimit+1); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{1, 2, 6} {
		original := args[i]
		link := original + ".symlink"
		if err := os.Symlink(original, link); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{link, fifo, dir, large, original + ".missing"} {
			args[i] = bad
			if raw := runSoakJSON(t, args, "FAIL"); !strings.Contains(raw, `"reason":"invalid_fixture"`) {
				t.Fatal(raw)
			}
		}
		args[i] = original
	}
	for _, pair := range [][2]int{{1, 2}, {1, 6}, {2, 6}} {
		src, dst := args[pair[0]], args[pair[1]]
		hard := src + filepath.Base(dst) + ".hard"
		if err := os.Link(src, hard); err != nil {
			t.Fatal(err)
		}
		for _, alias := range []string{src, hard} {
			args[pair[1]] = alias
			if err := run(args, nil, io.Discard, io.Discard); !errors.Is(err, errSoakInput) {
				t.Fatalf("alias accepted: %v", err)
			}
		}
		args[pair[1]] = dst
	}
}

func TestSoakArgumentGuards(t *testing.T) {
	args := soakArgs(t, t.TempDir())
	for _, bad := range [][]string{args[:1], args[:3], args[:4], args[:6], append(args, "extra"),
		append(args, "--min-fills", "1"), append(args, "--evidence", args[6]), append(args, "--markdown", "--markdown"),
		{"-paper-soak-kpi", "s", "p", "--min-fills", "0"}, {"-paper-soak-kpi", "s", "p", "--min-fills", "-1"}} {
		var out bytes.Buffer
		if err := run(bad, nil, &out, io.Discard); !errors.Is(err, errSoakUsage) || out.Len() != 0 {
			t.Fatal(bad, err, out.String())
		}
	}
}
