package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"

	"gelt/pkg/backtest"
)

const (
	diagnoseCausalCSVUsage       = "Usage: gelt diagnose-causal-csv <DataFile.csv>\n"
	diagnoseCausalCSVMaxBytes    = 512
	diagnoseCausalCSVUnavailable = "diagnose-causal-csv: diagnostic_unavailable\n"
)

type causalCSVDiagnostic struct {
	Code, Field, Reason string
	Line                int // zero is the fixed absence sentinel, rendered as none
}

// runDiagnoseCausalCSV checks only the explicitly supplied file. It never
// constructs an engine, resolves configuration or interprets trading inputs.
func runDiagnoseCausalCSV(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runDiagnoseCausalCSVWithOpen(ctx, args, stdout, stderr, func(path string) (io.ReadCloser, error) {
		return openOfflineCSV(path)
	})
}

func runDiagnoseCausalCSVWithOpen(ctx context.Context, args []string, stdout, stderr io.Writer, open func(string) (io.ReadCloser, error)) int {
	var reportArgs []string
	switch {
	case len(args) == 1:
	case len(args) == 2 && args[1] == "--spacing":
		reportArgs = args[1:]
	case len(args) == 4 && args[1] == "--window":
		reportArgs = args[2:]
	default:
		return failDiagnoseCausalCSV(stderr, causalCSVDiagnostic{
			Code: "invalid_arguments", Field: "none", Reason: "invalid_arguments",
		}, true)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return failDiagnoseCausalCSV(stderr, canceledCausalCSVDiagnostic(), false)
	}
	f, err := open(args[0])
	if err != nil {
		return failDiagnoseCausalCSV(stderr, causalCSVDiagnostic{
			Code: "input_file", Field: "none", Reason: "open_failed",
		}, false)
	}
	return diagnoseCausalCSVRead(ctx, f, stdout, stderr, reportArgs...)
}

// diagnoseCausalCSVRead owns the admitted descriptor and makes exactly one
// close attempt, even after a read or syntax failure. Context checks do not
// interrupt a blocked read or impose a filesystem deadline.
func diagnoseCausalCSVRead(ctx context.Context, input io.ReadCloser, stdout, stderr io.Writer, reportArgs ...string) int {
	bars, issue := parseDetailedCausalCSV(input)
	closeErr := input.Close()
	if issue != nil {
		return failDiagnoseCausalCSV(stderr, causalCSVDiagnostic{
			Code: string(issue.Code), Line: issue.Line, Field: issue.Field, Reason: issue.Reason,
		}, false)
	}
	if closeErr != nil {
		return failDiagnoseCausalCSV(stderr, causalCSVDiagnostic{
			Code: "input_file", Field: "none", Reason: "close_failed",
		}, false)
	}
	if ctx.Err() != nil {
		return failDiagnoseCausalCSV(stderr, canceledCausalCSVDiagnostic(), false)
	}
	if issue := backtest.DiagnoseCausalBars(bars); issue != nil {
		diagnostic, ok := causalBarsDiagnostic(issue, len(bars))
		if !ok {
			return writeDiagnoseCausalCSVFailure(stderr, diagnoseCausalCSVUnavailable)
		}
		return failDiagnoseCausalCSV(stderr, diagnostic, false)
	}
	if ctx.Err() != nil {
		return failDiagnoseCausalCSV(stderr, canceledCausalCSVDiagnostic(), false)
	}
	var body string
	switch {
	case len(reportArgs) == 0:
		body, _ = diagnoseCausalCSVSuccess(len(bars))
	case len(reportArgs) == 1 && reportArgs[0] == "--spacing":
		body = diagnoseCausalCSVSpacingReport(bars)
	default:
		var code backtest.CausalErrorCode
		body, code = diagnoseCausalCSVWindowReport(ctx, bars, reportArgs)
		switch code {
		case "":
		case backtest.CausalCanceled:
			return failDiagnoseCausalCSV(stderr, canceledCausalCSVDiagnostic(), false)
		case backtest.WindowInvalidWindow:
			return failDiagnoseCausalCSV(stderr, causalCSVDiagnostic{
				Code: "invalid_window", Field: "none", Reason: "invalid_window",
			}, false)
		default:
			return writeDiagnoseCausalCSVFailure(stderr, diagnoseCausalCSVUnavailable)
		}
	}
	if !validDiagnoseCausalCSVBody(body) {
		return writeDiagnoseCausalCSVFailure(stderr, diagnoseCausalCSVUnavailable)
	}
	if len(reportArgs) != 0 && ctx.Err() != nil {
		return failDiagnoseCausalCSV(stderr, canceledCausalCSVDiagnostic(), false)
	}
	if stdout != nil {
		n, err := stdout.Write([]byte(body))
		if err == nil && n == len(body) {
			return 0
		}
	}
	return writeDiagnoseCausalCSVFailure(stderr, "diagnose-causal-csv: output_error\n")
}

func canceledCausalCSVDiagnostic() causalCSVDiagnostic {
	return causalCSVDiagnostic{Code: "canceled", Field: "none", Reason: "canceled"}
}

// causalBarsDiagnostic checks the public issue against the actual parsed input
// length before converting its zero-based index into a physical CSV line.
func causalBarsDiagnostic(issue *backtest.CausalInputIssue, rows int) (causalCSVDiagnostic, bool) {
	if issue == nil || rows < 0 {
		return causalCSVDiagnostic{}, false
	}
	d := causalCSVDiagnostic{Code: string(issue.Code), Field: issue.Field, Reason: issue.Reason}
	switch {
	case rows == 0:
		if issue.Code != backtest.CausalInvalidInput || issue.BarIndex != -1 ||
			issue.Field != "none" || issue.Reason != "empty_input" {
			return causalCSVDiagnostic{}, false
		}
	case rows > backtest.CausalMaxBars:
		if issue.Code != backtest.CausalResourceLimit || issue.BarIndex != -1 ||
			issue.Field != "none" || issue.Reason != "row_limit" {
			return causalCSVDiagnostic{}, false
		}
	default:
		if issue.Code != backtest.CausalInvalidInput || issue.BarIndex < 0 || issue.BarIndex >= rows {
			return causalCSVDiagnostic{}, false
		}
		d.Line = issue.BarIndex + 2
		if issue.Reason == "empty_input" {
			return causalCSVDiagnostic{}, false
		}
	}
	_, ok := causalCSVDiagnosticText(d)
	return d, ok
}

func causalCSVNumericField(field string) bool {
	switch field {
	case "Timestamp", "Open", "High", "Low", "Close", "Volume":
		return true
	default:
		return false
	}
}

// causalCSVDiagnosticText is a closed vocabulary/coordinate boundary, not a
// formatter for arbitrary errors. Validate combinations before any rendering.
func causalCSVDiagnosticText(d causalCSVDiagnostic) (string, bool) {
	absent := d.Line == 0 && d.Field == "none"
	dataLine := d.Line >= 2 && d.Line <= backtest.CausalMaxBars+1
	valid := false
	switch d.Code {
	case "resource_limit":
		valid = absent && (d.Reason == "byte_limit" || d.Reason == "row_limit")
	case "input_file":
		valid = absent && (d.Reason == "open_failed" || d.Reason == "read_failed" || d.Reason == "close_failed")
	case "invalid_csv":
		switch d.Reason {
		case "invalid_utf8", "missing_data":
			valid = absent
		case "header_mismatch":
			valid = d.Line == 1 && d.Field == "none"
		case "field_count":
			valid = dataLine && d.Field == "none"
		case "noncanonical_number", "token_too_long", "number_conversion":
			valid = dataLine && causalCSVNumericField(d.Field)
		}
	case "invalid_input":
		switch d.Reason {
		case "empty_input":
			valid = absent
		case "out_of_range":
			valid = dataLine && causalCSVNumericField(d.Field)
		case "not_strictly_increasing":
			valid = dataLine && d.Line >= 3 && d.Field == "Timestamp"
		case "inconsistent_ohlc":
			valid = dataLine && d.Field == "OHLC"
		}
	case "canceled":
		valid = absent && d.Reason == "canceled"
	case "invalid_arguments":
		valid = absent && d.Reason == "invalid_arguments"
	case "invalid_window":
		valid = absent && d.Reason == "invalid_window"
	}
	if !valid {
		return "", false
	}
	line := "none"
	if d.Line != 0 {
		line = strconv.Itoa(d.Line)
	}
	body := "diagnose-causal-csv: " + d.Code + " line=" + line + " field=" + d.Field + " reason=" + d.Reason + "\n"
	return body, validDiagnoseCausalCSVBody(body)
}

func validDiagnoseCausalCSVBody(body string) bool {
	return len(body) > 0 && len(body) <= diagnoseCausalCSVMaxBytes && utf8.ValidString(body)
}

func diagnoseCausalCSVSuccess(rows int) (string, bool) {
	if rows < 1 || rows > backtest.CausalMaxBars {
		return "", false
	}
	body := fmt.Sprintf("Causal CSV syntax/domain check: passed\nData rows: %d\n"+
		"Scope: unqualified input only; symbol, costs, warmup, strategy and operating admission not checked.\n", rows)
	return body, validDiagnoseCausalCSVBody(body)
}

// The input has already passed complete bar admission, including strictly
// increasing, bounded Unix-second timestamps.
func diagnoseCausalCSVSpacingReport(bars []backtest.OHLCV) string {
	minimum, maximum := "unavailable", "unavailable"
	if len(bars) > 1 {
		low := bars[1].Timestamp - bars[0].Timestamp
		high := low
		for i := 2; i < len(bars); i++ {
			seconds := bars[i].Timestamp - bars[i-1].Timestamp
			low, high = min(low, seconds), max(high, seconds)
		}
		minimum, maximum = strconv.FormatInt(low, 10), strconv.FormatInt(high, 10)
	}
	return fmt.Sprintf("Causal CSV timestamp spacing: observed\nData rows: %d\nIntervals: %d\n"+
		"Minimum interval seconds: %s\nMaximum interval seconds: %s\n"+
		"Scope: observed spacing in the supplied file only.\n",
		len(bars), len(bars)-1, minimum, maximum)
}

func diagnoseCausalCSVWindowReport(ctx context.Context, bars []backtest.OHLCV, args []string) (string, backtest.CausalErrorCode) {
	if len(args) != 2 {
		return "", backtest.WindowInvalidWindow
	}
	start, startOK := windowCLIUnix(args[0], true)
	end, endOK := windowCLIUnix(args[1], false)
	if !startOK || !endOK {
		return "", backtest.WindowInvalidWindow
	}
	result, code := backtest.InspectValidatedCausalWindow(ctx, bars, backtest.DeclaredComparisonWindow{
		StartInclusiveUnix: start, EndExclusiveUnix: end,
	})
	if code != "" {
		return "", code
	}
	warmup20, warmup50 := "insufficient", "insufficient"
	if result.Eligible20 {
		warmup20 = "eligible"
	}
	if result.Eligible50 {
		warmup50 = "eligible"
	}
	body := fmt.Sprintf("Causal CSV window preflight: passed\nScored rows: %d\n"+
		"20-row warmup: %s\n50-row warmup: %s\n"+
		"Scope: CSV, interval and warmup only; source authenticity, symbol, costs, strategy and operating admission not checked.\n",
		result.ScoredRows, warmup20, warmup50)
	if !validDiagnoseCausalCSVBody(body) {
		return "", backtest.WindowInvalidResult
	}
	return body, ""
}

func failDiagnoseCausalCSV(stderr io.Writer, diagnostic causalCSVDiagnostic, usage bool) int {
	body, ok := causalCSVDiagnosticText(diagnostic)
	if usage {
		ok = ok && diagnostic.Code == "invalid_arguments"
		body = diagnoseCausalCSVUsage + body
	}
	if !ok || !validDiagnoseCausalCSVBody(body) {
		body = diagnoseCausalCSVUnavailable
	}
	return writeDiagnoseCausalCSVFailure(stderr, body)
}

func writeDiagnoseCausalCSVFailure(stderr io.Writer, body string) int {
	if !validDiagnoseCausalCSVBody(body) {
		body = diagnoseCausalCSVUnavailable
	}
	if stderr != nil {
		_, _ = stderr.Write([]byte(body))
	}
	return 1
}
