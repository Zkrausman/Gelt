package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/risk"
)

const validRiskReportInput = `{"positions":[{"id":"call-1","underlying":"XYZ","option_type":"call","quantity":2,"multiplier":100,"option_mark_usd":1.25,"underlying_spot_usd":50,"delta":0.5,"gamma":0.1,"theta":-0.2,"vega":0.3}],"current_equity_usd":950,"peak_equity_usd":1000,"limits":{"max_gross_option_market_value_usd":300,"max_gross_delta_adjusted_exposure_usd":6000,"max_absolute_net_delta_adjusted_exposure_usd":6000,"max_drawdown_pct":10}}`

func writeRiskReportInput(t *testing.T, contents []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "positions.json")
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRiskReportEmitsDeterministicReadOnlyJSON(t *testing.T) {
	path := writeRiskReportInput(t, []byte(validRiskReportInput))
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	var diagnostic bytes.Buffer
	if code := runRiskReport([]string{path}, &first, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	if code := runRiskReport([]string{"--", path}, &second, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("-- path: code=%d stderr=%q", code, diagnostic.String())
	}
	if first.String() != second.String() {
		t.Fatal("equivalent invocation produced different output")
	}
	var report risk.PortfolioRiskReport
	if err := json.Unmarshal(first.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, first.String())
	}
	if report.DataBasis != "caller_supplied_unverified" || report.PositionCount != 1 || report.NetGreeks.Delta.Value == nil || *report.NetGreeks.Delta.Value != 100 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Exposure.GrossOptionMarketValueUSD.Value == nil || *report.Exposure.GrossOptionMarketValueUSD.Value != 250 {
		t.Fatalf("unexpected premium exposure: %+v", report.Exposure)
	}
	if report.DrawdownPct.Value == nil || *report.DrawdownPct.Value != 5 {
		t.Fatalf("unexpected supplied-equity drawdown: %+v", report.DrawdownPct)
	}
	if report.LimitEvaluations[3].Status != risk.PortfolioRiskLimitWithin {
		t.Fatalf("limit comparison missing: %+v", report.LimitEvaluations)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatalf("input file changed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected filesystem side effect: entries=%d err=%v", len(entries), err)
	}
}

func TestRiskReportMissingInputsRemainUnavailable(t *testing.T) {
	path := writeRiskReportInput(t, []byte(`{"positions":[{"id":"missing","underlying":"XYZ","option_type":"put","quantity":-1,"multiplier":100}]}`))
	var out, diagnostic bytes.Buffer
	if code := runRiskReport([]string{path}, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	var report risk.PortfolioRiskReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.NetGreeks.Delta.Value != nil || !strings.Contains(out.String(), `"value": null`) || !strings.Contains(out.String(), `"missing_items": [
          "missing"`) {
		t.Fatalf("missing Greeks were silently replaced: %s", out.String())
	}
	if report.LimitEvaluations[0].Status != risk.PortfolioRiskLimitNotConfigured || report.DrawdownPct.Value != nil {
		t.Fatalf("unexpected unavailable status: %+v", report)
	}
}

func TestRiskReportRejectsInvalidInputWithoutSuccessOutput(t *testing.T) {
	for _, tc := range []struct{ name, input, code string }{
		{"malformed", `{`, "invalid_input"},
		{"unknown field", `{"positions":[],"unknown":true}`, "invalid_input"},
		{"duplicate top level key", `{"positions":[],"positions":[]}`, "invalid_input"},
		{"case-insensitive top level alias", `{"positions":[],"POSITIONS":[]}`, "invalid_input"},
		{"duplicate nested key", `{"positions":[{"id":"a","id":"b","underlying":"X","option_type":"call","quantity":1,"multiplier":100}]}`, "invalid_input"},
		{"case-insensitive nested alias", `{"positions":[{"id":"a","underlying":"X","option_type":"call","quantity":1,"multiplier":100,"delta":0.5,"Delta":0.6}]}`, "invalid_input"},
		{"case-insensitive limit alias", `{"positions":[],"limits":{"max_drawdown_pct":1,"MaxDrawdownPct":0}}`, "invalid_input"},
		{"trailing value", `{"positions":[]} {"positions":[]}`, "invalid_input"},
		{"null positions", `{"positions":null}`, "invalid_input"},
		{"empty object", `{}`, "invalid_input"},
		{"invalid calculation domain", `{"positions":[{"id":"a","underlying":"X","option_type":"call","quantity":0,"multiplier":100}]}`, "invalid_input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeRiskReportInput(t, []byte(tc.input))
			var out, diagnostic bytes.Buffer
			if code := runRiskReport([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "risk-report: "+tc.code+"\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
	invalidUTF8 := append([]byte(`{"positions":[]}`), 0xff)
	path := writeRiskReportInput(t, invalidUTF8)
	var out, diagnostic bytes.Buffer
	if code := runRiskReport([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "risk-report: invalid_input\n" {
		t.Fatalf("invalid UTF-8 code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestRiskReportArgumentFileAndResourceFailures(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no args", nil, "invalid_arguments"},
		{"too many args", []string{"a", "b"}, "invalid_arguments"},
		{"empty path", []string{""}, "invalid_arguments"},
		{"missing file", []string{filepath.Join(dir, "missing.json")}, "input_file"},
		{"directory", []string{dir}, "input_file"},
		{"empty after separator", []string{"--", ""}, "invalid_arguments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diagnostic bytes.Buffer
			if code := runRiskReport(tc.args, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "risk-report: "+tc.want+"\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
	tooLarge := writeRiskReportInput(t, bytes.Repeat([]byte{' '}, riskReportMaxInputBytes+1))
	var out, diagnostic bytes.Buffer
	if code := runRiskReport([]string{tooLarge}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "risk-report: resource_limit\n" {
		t.Fatalf("oversize code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestRiskReportHelpAndSingleWriteFailures(t *testing.T) {
	for _, args := range [][]string{{"help", "risk-report"}, {"--help", "risk-report"}, {"-h", "risk-report"}, {"risk-report", "--help"}, {"risk-report", "-h"}} {
		var out, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diagnostic); !handled || code != 0 || out.String() != riskReportHelp || diagnostic.Len() != 0 {
			t.Fatalf("bad help %q: handled=%v code=%d stderr=%q", args, handled, code, diagnostic.String())
		}
	}
	if !strings.Contains(globalHelp(Version), "risk-report") {
		t.Fatal("global help does not list risk-report")
	}
	path := writeRiskReportInput(t, []byte(`{"positions":[]}`))
	var diagnostic bytes.Buffer
	if code := runRiskReport([]string{path}, riskReportShortWriter{}, &diagnostic); code != 1 || diagnostic.String() != "risk-report: output_error\n" {
		t.Fatalf("short writer code=%d stderr=%q", code, diagnostic.String())
	}
	diagnostic.Reset()
	if code := runRiskReport([]string{path}, nil, &diagnostic); code != 1 || diagnostic.String() != "risk-report: output_error\n" {
		t.Fatalf("nil writer code=%d stderr=%q", code, diagnostic.String())
	}
}

type riskReportShortWriter struct{}

func (riskReportShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }
