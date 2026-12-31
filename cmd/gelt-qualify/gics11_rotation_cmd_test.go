package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"gelt/internal/barbell500"
)

func TestGICS11CLI(t *testing.T) {
	var out, diagnostics bytes.Buffer
	calls := 0
	screen := func() (barbell500.GICS11Report, error) {
		calls++
		var r barbell500.GICS11Report
		err := json.Unmarshal([]byte(`{"synthetic":true,"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","batch_width":4,"aligned_sessions":1288,"gics11_feed":"sip","macro6_feed":"iex","timeframe":"1d","adjustment":"all","rows":[{"id":"macro6_control","window":"bear_2022","stress":1,"net_pct":"1.5","max_dd_pct":"0","fees_usd":"0.125","idle_pct":"55","top_held_symbols":["XLE"]}]}`), &r)
		return r, err
	}
	for _, args := range [][]string{nil, {"-other"}, {gics11Flag, "-markdown", "-markdown"}, {gics11Flag, "-symbol", "AAPL"}, {gics11Flag, "-etf-tape"}, {gics11Flag, "-tbill-carry-screen"}} {
		if gics11Rotation(args, &out, &diagnostics, screen) != 2 || out.Len() != 0 || calls != 0 {
			t.Fatal(args)
		}
	}
	for _, e := range []error{barbell500.ErrGICSUniverse, errors.New("private path")} {
		diagnostics.Reset()
		fail := func() (barbell500.GICS11Report, error) { return barbell500.GICS11Report{}, e }
		if gics11Rotation([]string{gics11Flag}, &out, &diagnostics, fail) != 2 || out.Len() != 0 ||
			strings.Contains(diagnostics.String(), "private") || strings.Contains(diagnostics.String(), "SURVIVORSHIP_BIAS_UNPROVEN") != (e == barbell500.ErrGICSUniverse) {
			t.Fatal(diagnostics.String())
		}
	}
	if gics11Rotation([]string{gics11Flag}, &out, io.Discard, screen) != 0 || !json.Valid(out.Bytes()) ||
		!strings.Contains(out.String(), `"synthetic":true`) || !strings.Contains(out.String(), `"holdout_materialized":false`) {
		t.Fatal(out.String())
	}
	out.Reset()
	if gics11Rotation([]string{gics11Flag, "-markdown"}, &out, io.Discard, screen) != 0 ||
		!strings.Contains(out.String(), "synthetic: true") || !strings.Contains(out.String(), "macro6_control | 1.500000 | 0.000000 | —") {
		t.Fatal(out.String())
	}
	if gics11Rotation([]string{gics11Flag}, rotationWriteFailure{}, io.Discard, screen) != 2 {
		t.Fatal("lost write failure")
	}
}

type rotationWriteFailure struct{}

func (rotationWriteFailure) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestGICS11MainRejectsOverrides(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestQualifyMain$", "--", gics11Flag, "-symbol", "AAPL") // #nosec G204 -- current test executable, no user inputs.
	cmd.Env = []string{"GELT_TEST_QUALIFY_MAIN=1", "GOMAXPROCS=2"}
	out, err := cmd.Output()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || len(out) != 0 {
		t.Fatal(err, string(out))
	}
}
