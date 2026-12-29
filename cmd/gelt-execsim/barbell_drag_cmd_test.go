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

	"gelt/internal/execsim"
)

const dragExample = `{
 "schema":"gelt.synthetic.barbell_drag.v1","tier3_locked":true,"collar_bps":"30",
 "bars":[
  {"ts_utc":"2025-07-02T14:00:00Z",
   "etf":{"mid_usd":"100","spread_bps":"10","size":"2","target_usd":"100","fee_bps":"5"},
   "crypto":{"mid_usd":"100000","spread_bps":"20","size":"0.0005","target_usd":"100","fee_bps":"0"}},
  {"ts_utc":"2025-07-02T14:01:00Z",
   "etf":{"mid_usd":"100","spread_bps":"10","size":"2","target_usd":"0","fee_bps":"5"},
   "crypto":{"mid_usd":"100000","spread_bps":"20","size":"1","target_usd":"0","fee_bps":"0"}}
 ]}`

func TestDragCLI(t *testing.T) {
	dir := t.TempDir()
	path := soakFile(t, dir, "tape.json", dragExample)
	args := []string{"-barbell-drag-sim", path}
	invoke := func(args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		if err := run(args, nil, &out, &diag); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
		return out.String()
	}
	raw := invoke(args...)
	if raw != invoke(args...) {
		t.Fatal("nondeterministic JSON")
	}
	var r execsim.DragReport
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r.Schema != "gelt.execsim.barbell_drag.v1" ||
		!r.Locked || r.Floor.String() != "0.000207247" {
		t.Fatal(err, raw)
	}
	for i, v := range r.Tiers {
		if v.Stress != i+1 || v.Fills != []int{4, 2, 2}[i] || v.Partial != []int{1, 0, 0}[i] ||
			v.Deferred != []int{0, 1, 1}[i] || v.Trips != 0 || v.Within != (i == 0) ||
			v.Median == nil || v.Median.String() != []string{"10", "15", "20"}[i] ||
			v.Total.String() != []string{"0.3", "0.3", "0.4"}[i] || len(v.Bars) != 2 ||
			v.Bars[1].BTC != r.Floor || v.Bars[1].Cash.String() != []string{"499.7", "499.7", "499.6"}[i] {
			t.Fatalf("tier %d: %+v", i+1, v)
		}
	}
	md := invoke(append(args, "--markdown")...)
	for _, line := range []string{"| 1x | 4 | 10 | 10.0025 | 10.0025 | 0.3 | 0 | 1 | 0 | true |",
		"| 3x | 2 | 20 | 20.0075 | 20.0075 | 0.4 | 1 | 0 | 0 | false |", "0.000207247 BTC"} {
		if !strings.Contains(md, line) {
			t.Fatal(md)
		}
	}
	none := soakFile(t, dir, "none.json", strings.Replace(dragExample, `"30"`, `"0"`, 1))
	if !strings.Contains(invoke(args[0], none, "--markdown"), "| n/a | n/a | n/a |") {
		t.Fatal("missing sample shown as zero")
	}
	if data, err := readFloorReport(path); err != nil || string(data) != dragExample {
		t.Fatal("input changed", err)
	}
}

func TestDragCLIRejectsAmbiguity(t *testing.T) {
	dir := t.TempDir()
	const op = "-barbell-drag-sim"
	bad := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		if err := run(args, nil, &out, &diag); err == nil || out.Len()+diag.Len() != 0 || strings.Contains(err.Error(), "private-marker") {
			t.Fatal("unsafe failure", err, out.String(), diag.String())
		}
	}
	for _, replace := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"collar_bps":"30"`, `"collar_bps":null`},
		{`"target_usd":"100"`, `"target_usd":"100","target_usd":"0"`},
		{`"fee_bps":"5"`, `"FEE_BPS":"5"`},
		{`"size":"2",`, ""},
		{`"mid_usd":"100"`, `"mid_usd":"private-marker"`},
		{`"spread_bps":"10"`, `"spread_bps":"-1"`},
		{`"crypto":`, `"private-marker":false,"crypto":`},
		{"14:01:00Z", "14:00:00Z"},
		{"14:01:00Z", "14:01:00+00:00"},
		{"v1", "v2"},
	} {
		raw := strings.Replace(dragExample, replace[0], replace[1], 1)
		bad(op, soakFile(t, dir, "private-marker", raw))
	}
	for _, raw := range []string{"", dragExample + "{}", dragExample + "\xff"} {
		bad(op, soakFile(t, dir, "private-marker", raw))
	}
	path := soakFile(t, dir, "valid", dragExample)
	for _, args := range [][]string{{op}, {op, "-"}, {op, "--markdown"}, {op, path, "--json"}, {op, path, path}, {op, path, "--markdown", "--markdown"}} {
		bad(args...)
	}
	link, fifo, huge := path+".link", path+".fifo", path+".huge"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(huge, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(huge, floorReportLimit+1); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{dir, link, fifo, huge, filepath.Join(dir, "private-marker.missing")} {
		bad(op, name)
	}
	if err := run([]string{op, path}, nil, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}

type dragBrokenWriter struct{}

func (dragBrokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestDragCLIWriteErrors(t *testing.T) {
	path := soakFile(t, t.TempDir(), "tape", dragExample)
	for _, args := range [][]string{{"-barbell-drag-sim", path}, {"-barbell-drag-sim", path, "--markdown"}} {
		if err := run(args, nil, dragBrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
	}
}
