package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/pricing"
	"gelt/pkg/risk"
)

const validOptionStressInput = `{"underlying":"FICT","as_of":"2026-12-07T15:00:00Z","spot":100,"risk_free_rate":0.03,"dividend_yield":0.01,"positions":[{"id":"call-1","option_type":"call","strike":100,"expiration":"2027-01-01T15:00:00Z","quantity":1,"multiplier":100,"implied_volatility":0.25}],"grid":{"spot_multipliers":[1,0.9,1.1],"volatility_shifts":[0,0.1],"decay_days":[0,10]}}`

func writeOptionStressInput(t *testing.T, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stress.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionStressCLIEmitsDeterministicReadOnlyJSON(t *testing.T) {
	path := writeOptionStressInput(t, []byte(validOptionStressInput))
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var first, second, diagnostic bytes.Buffer
	if code := runOptionStressTest([]string{path}, &first, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	if code := runOptionStressTest([]string{"--", path}, &second, &diagnostic); code != 0 || diagnostic.Len() != 0 || first.String() != second.String() {
		t.Fatalf("-- path output differs: code=%d stderr=%q", code, diagnostic.String())
	}
	var report risk.OptionStressReport
	if err := json.Unmarshal(first.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if report.DataBasis != "caller_supplied_unverified" || report.PositionCount != 1 || len(report.Scenarios) != 12 || report.Reference.Valuation.NetModelValue == nil {
		t.Fatalf("unexpected report: %+v", report)
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, original) {
		t.Fatalf("input file changed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected filesystem side effect: entries=%d err=%v", len(entries), err)
	}
}

func TestOptionStressCLIRejectsMalformedJSONWithoutSuccessOutput(t *testing.T) {
	for _, test := range []struct{ name, input string }{
		{"malformed", `{`},
		{"unknown field", `{"unknown":true}`},
		{"case alias", `{"Underlying":"FICT"}`},
		{"omitted rate", strings.Replace(validOptionStressInput, `"risk_free_rate":0.03,`, "", 1)},
		{"omitted dividend yield", strings.Replace(validOptionStressInput, `"dividend_yield":0.01,`, "", 1)},
		{"null rate", strings.Replace(validOptionStressInput, `"risk_free_rate":0.03`, `"risk_free_rate":null`, 1)},
		{"null dividend yield", strings.Replace(validOptionStressInput, `"dividend_yield":0.01`, `"dividend_yield":null`, 1)},
		{"null volatility shift", strings.Replace(validOptionStressInput, `"volatility_shifts":[0,0.1]`, `"volatility_shifts":[null,0.1]`, 1)},
		{"duplicate root key", `{"underlying":"FICT","underlying":"OTHER"}`},
		{"duplicate position key", `{"positions":[{"id":"a","id":"b"}]}`},
		{"duplicate grid key", `{"grid":{"decay_days":[],"decay_days":[]}}`},
		{"trailing value", validOptionStressInput + ` {}`},
		{"wrong nested shape", `{"grid":{"spot_multipliers":{"x":1}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := writeOptionStressInput(t, []byte(test.input))
			var out, diagnostic bytes.Buffer
			if code := runOptionStressTest([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "stress-test: invalid_input\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
	invalidUTF8 := append([]byte(validOptionStressInput), 0xff)
	path := writeOptionStressInput(t, invalidUTF8)
	var out, diagnostic bytes.Buffer
	if code := runOptionStressTest([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "stress-test: invalid_input\n" {
		t.Fatalf("invalid UTF-8 code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestOptionStressCLIAllowsExplicitZeroRates(t *testing.T) {
	input := strings.Replace(validOptionStressInput, `"risk_free_rate":0.03`, `"risk_free_rate":0`, 1)
	input = strings.Replace(input, `"dividend_yield":0.01`, `"dividend_yield":0`, 1)
	path := writeOptionStressInput(t, []byte(input))
	var out, diagnostic bytes.Buffer
	if code := runOptionStressTest([]string{path}, &out, &diagnostic); code != 0 || out.Len() == 0 || diagnostic.Len() != 0 {
		t.Fatalf("explicit zero rates should remain valid: code=%d stdout_bytes=%d stderr=%q", code, out.Len(), diagnostic.String())
	}
}

func TestOptionStressCLIInputBoundsArgumentsAndHelp(t *testing.T) {
	directory := t.TempDir()
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"no args", nil, "invalid_arguments"},
		{"too many args", []string{"a", "b"}, "invalid_arguments"},
		{"empty path", []string{""}, "invalid_arguments"},
		{"missing file", []string{filepath.Join(directory, "missing.json")}, "input_file"},
		{"directory", []string{directory}, "input_file"},
		{"empty path after separator", []string{"--", ""}, "invalid_arguments"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out, diagnostic bytes.Buffer
			if code := runOptionStressTest(test.args, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "stress-test: "+test.want+"\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
	large := writeOptionStressInput(t, bytes.Repeat([]byte{' '}, optionStressCLIInputMaxBytes+1))
	var out, diagnostic bytes.Buffer
	if code := runOptionStressTest([]string{large}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "stress-test: resource_limit\n" {
		t.Fatalf("oversize code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
	for _, args := range [][]string{{"help", "stress-test"}, {"--help", "stress-test"}, {"-h", "stress-test"}, {"stress-test", "--help"}, {"stress-test", "-h"}} {
		var help, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &help, &diagnostic); !handled || code != 0 || help.String() != optionStressCLIHelp || diagnostic.Len() != 0 {
			t.Fatalf("help alias %q handled=%t code=%d stderr=%q", args, handled, code, diagnostic.String())
		}
	}
	if !strings.Contains(globalHelp(Version), "stress-test") {
		t.Fatal("global help does not list stress-test")
	}
}

type optionStressShortWriter struct{}

func (optionStressShortWriter) Write(value []byte) (int, error) { return len(value) - 1, nil }

func TestOptionStressCLIOutputErrorsDoNotReportSuccess(t *testing.T) {
	path := writeOptionStressInput(t, []byte(validOptionStressInput))
	var diagnostic bytes.Buffer
	if code := runOptionStressTest([]string{path}, optionStressShortWriter{}, &diagnostic); code != 1 || diagnostic.String() != "stress-test: output_error\n" {
		t.Fatalf("short write code=%d stderr=%q", code, diagnostic.String())
	}
	diagnostic.Reset()
	if code := runOptionStressTest([]string{path}, nil, &diagnostic); code != 1 || diagnostic.String() != "stress-test: output_error\n" {
		t.Fatalf("nil writer code=%d stderr=%q", code, diagnostic.String())
	}
}

func TestOptionStressCLIRejectsOversizedReportBeforeWriting(t *testing.T) {
	asOf := time.Date(2026, time.December, 7, 15, 0, 0, 0, time.UTC)
	input := risk.OptionStressInput{
		Underlying: "FICT", AsOf: asOf, Spot: 100,
		Positions: make([]risk.OptionStressPosition, 200),
		Grid: risk.OptionStressGrid{
			SpotMultipliers:  []float64{.8, .9, 1, 1.1, 1.2},
			VolatilityShifts: []float64{-1, -.8, -.6, -.4, -.2},
			DecayDays:        []float64{0, 1, 2, 3, 4},
		},
	}
	for index := range input.Positions {
		input.Positions[index] = risk.OptionStressPosition{
			ID:         strings.Repeat("x", 124-len("000")) + string([]byte{'0' + byte(index/100), '0' + byte(index/10%10), '0' + byte(index%10)}),
			OptionType: pricing.Call, Strike: 100, Expiration: asOf.Add(30 * 24 * time.Hour),
			Quantity: 1, Multiplier: 100, ImpliedVolatility: .01,
		}
	}
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > optionStressCLIInputMaxBytes {
		t.Fatalf("large-report fixture input is %d bytes; input cap is %d", len(body), optionStressCLIInputMaxBytes)
	}
	path := writeOptionStressInput(t, body)
	var out, diagnostic bytes.Buffer
	if code := runOptionStressTest([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "stress-test: report_too_large\n" {
		t.Fatalf("oversized report code=%d stdout_bytes=%d stderr=%q", code, out.Len(), diagnostic.String())
	}
}
