//go:build gelt_btc_paper

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"gelt/internal/observer"
)

const syntheticFill = `{"idempotency_key":"fixture","symbol":"BTC/USD","side":"buy","fill_price":100,"fee_bps":1}`

func driftFixture(t *testing.T, name, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDriftDispatch(t *testing.T) {
	shadow := driftFixture(t, "shadow.jsonl", syntheticFill)
	paper := driftFixture(t, "paper.jsonl", strings.Replace(syntheticFill, "100,", "100.15,", 1))
	args := []string{driftCommand, shadow, paper}
	if err := dispatch(args, func([]string) error {
		t.Fatal("audit reached the paper window")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args   []string
		action string
	}{{args[1:], "DEMOTE_SLIPPAGE_DRIFT"}, {append(args[1:], "15"), ""}} {
		var out bytes.Buffer
		var report observer.DriftAudit
		if err := driftReport(tc.args, &out); err != nil || json.Unmarshal(out.Bytes(), &report) != nil ||
			report.FailClosed || report.RecommendAction != tc.action || report.MedianAbsDriftBPS.String() != "15.000000000000" {
			t.Fatalf("%s %v", out.String(), err)
		}
	}
}

func TestDriftRejectsInputs(t *testing.T) {
	file := driftFixture(t, "shadow.jsonl", syntheticFill)
	valid := driftFixture(t, "second.jsonl", syntheticFill)
	duplicate := driftFixture(t, "duplicate.jsonl", syntheticFill+"\n"+syntheticFill)
	large := driftFixture(t, "large.jsonl", strings.Repeat(" ", driftFileLimit+1))
	link := filepath.Join(t.TempDir(), "link.jsonl")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(t.TempDir(), "pipe.jsonl")
	if err := unix.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		nil, {file}, {file, file}, {file, duplicate}, {file, large}, {file, link}, {file, pipe},
		{file, "missing.jsonl"}, {file, "--stop"}, {file, valid, "1", "extra"},
		{file, valid, "0"}, {file, valid, "-1"}, {file, valid, "10/3"},
	} {
		var out bytes.Buffer
		var report observer.DriftAudit
		if err := driftReport(args, &out); err == nil || json.Unmarshal(out.Bytes(), &report) != nil ||
			!report.FailClosed || report.RecommendAction != "" || report.Matched != 0 ||
			strings.Contains(out.String(), "fixture") || strings.Contains(out.String(), file) {
			t.Fatalf("unexpected report %s %v", out.String(), err)
		}
	}
}
