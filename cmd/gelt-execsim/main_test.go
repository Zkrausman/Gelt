package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPipeline(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/broker/testdata/m7-synthetic-option-snapshot.json.fixture")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ LatestQuote json.RawMessage }
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	bad := `{"quotes":{"BTC/USD":` + string(fixture.LatestQuote) + `}}`
	good := `{"quotes":{"BTC/USD":{"bp":99900,"ap":100100,"bs":1.2,"as":0.6,"t":"2026-01-01T00:00:00Z"}}}`
	var out, diag bytes.Buffer
	input := strings.Join([]string{bad, strings.Replace(good, "99900", "110000", 1), `{"quotes":{}}`, good}, "\n")
	if err = run([]string{"quotes", "BTC/USD"}, strings.NewReader(input), &out, &diag); err != nil || diag.String() != "{\"INVALID_QUOTE\":2,\"quote_gap\":1,\"records\":4}\n" || !strings.Contains(out.String(), "gelt.execsim.quote.v1") {
		t.Fatal(err, diag.String(), out.String())
	}
	line := `{"strategy_id":"abc","symbol":"BTC/USD","qty":"1/3","side":"buy","ideal_bps":"81/2","max_participation_pct":1,"taker_bps":25,"quotes":[` + strings.TrimSpace(out.String()) + `]}`
	out.Reset()
	if err = run([]string{"simulate"}, strings.NewReader(line), &out, &diag); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gelt.execsim.shortfall.v1", `"qty":"1/3"`, `"quote_sim_bps":5.475`, `"paper_actual_bps":null`} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
}

func TestCalibrateCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	const fill = `{"symbol":"BTC/USD","side":"sell","decision_price":100,"fill_price":"99.9","fee_bps":25,"modeled_one_way_bps":25,"filled_at":"2026-01-01T01:00:00+01:00"}`
	const expected = `{"schema":"gelt.execsim.calibration.v1","window_fills":20,"recommended_cost_floors_bps":{"BTC/USD":35},"lifecycle_drift_observations":{"BTC/USD":{"fills":1,"filled_at":"2026-01-01T00:00:00Z","realized_slippage_bps":35,"modeled_slippage_bps":25,"slippage_drift_bps":10}},"breached_symbols":[]}`
	for _, tc := range []struct {
		args  []string
		input string
		ok    bool
	}{
		{[]string{"calibrate"}, fill, true}, {[]string{"calibrate"}, fill + "\n", true}, {[]string{"calibrate"}, "", false},
		{[]string{"calibrate"}, fill + "\nprivate-marker", false}, {[]string{"calibrate", "extra"}, fill, false},
	} {
		var out, diag bytes.Buffer
		err := run(tc.args, strings.NewReader(tc.input), &out, &diag)
		if (err == nil) != tc.ok || diag.Len() != 0 || tc.ok && out.String() != expected+"\n" || !tc.ok && out.Len() != 0 || err != nil && strings.Contains(err.Error(), "private-marker") {
			t.Fatal(err, out.String(), diag.String())
		}
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestOptionsSpreadDispatch(t *testing.T) {
	if _, err := mode(nil); err == nil || !strings.Contains(err.Error(), spreadUsage) {
		t.Fatal("missing spread usage")
	}
	path := t.TempDir() + "/spread.json"
	writeMakerSample(t, path, spreadFixtureJSON)
	for _, args := range [][]string{nil, {"--fixture"}, {"--fixture", path, "extra"},
		{"--fixture", path, "--format", "csv"}, {"--fixture", path, "--live"},
		{"--fixture", path, "--fixture", path}, {"--format", "md", "--format", "json", "--fixture", path}} {
		var out, diag bytes.Buffer
		err := run(append([]string{"options-spread-sim"}, args...), nil, &out, &diag)
		if err == nil || !strings.Contains(err.Error(), spreadUsage) || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(args, err)
		}
	}
}
