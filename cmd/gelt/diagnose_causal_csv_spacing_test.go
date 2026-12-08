package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestDiagnoseCausalCSVSpacingSummary(t *testing.T) {
	for _, tc := range []struct {
		name, rows, minimum, maximum string
		count                        int
	}{
		{"uniform", "100,1,1,1,1,0\n160,1,1,1,1,0\n220,1,1,1,1,0", "60", "60", 3},
		{"uneven", "100,1,1,1,1,0\n160,1,1,1,1,0\n400,1,1,1,1,0", "60", "240", 3},
		{"one row", "100,1,1,1,1,0", "unavailable", "unavailable", 1},
		{"timestamp extremes", "1,1,1,1,1,0\n253402300799,1,1,1,1,0", "253402300798", "253402300798", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := &diagnosticReadCloser{reader: strings.NewReader(causalCLITestCSV(tc.rows))}
			var stdout, stderr bytes.Buffer
			opens := 0
			code := runDiagnoseCausalCSVWithOpen(context.TODO(), []string{"PRIVATE_PATH", "--spacing"}, &stdout, &stderr,
				func(path string) (io.ReadCloser, error) {
					opens++
					if path != "PRIVATE_PATH" {
						t.Fatalf("unexpected path %q", path)
					}
					return input, nil
				})
			want := fmt.Sprintf("Causal CSV timestamp spacing: observed\nData rows: %d\nIntervals: %d\n"+
				"Minimum interval seconds: %s\nMaximum interval seconds: %s\n"+
				"Scope: observed spacing in the supplied file only.\n", tc.count, tc.count-1, tc.minimum, tc.maximum)
			if code != 0 || stdout.String() != want || stderr.Len() != 0 || opens != 1 || input.closes != 1 {
				t.Fatalf("code=%d stdout=%q stderr=%q opens=%d closes=%d", code, stdout.String(), stderr.String(), opens, input.closes)
			}
		})
	}
}

func TestDiagnoseCausalCSVSpacingWholeInputAndFailures(t *testing.T) {
	const prefix = "100,1,1,1,1,0\n160,1,1,1,1,0\n"
	private := errors.New("PRIVATE_ERROR")
	for _, tc := range []struct {
		name, last, reason string
		readErr, closeErr  error
		cancelOnClose      bool
	}{
		{"syntax after valid prefix", "220,1,1,1,PRIVATE_VALUE,0", "invalid_csv line=4 field=Close reason=noncanonical_number", nil, private, true},
		{"domain after valid prefix", "220,2,1,1,1,0", "invalid_input line=4 field=OHLC reason=inconsistent_ohlc", nil, nil, false},
		{"duplicate timestamp", "160,1,1,1,1,0", "invalid_input line=4 field=Timestamp reason=not_strictly_increasing", nil, nil, false},
		{"descending timestamp", "120,1,1,1,1,0", "invalid_input line=4 field=Timestamp reason=not_strictly_increasing", nil, nil, false},
		{"read failure", "220,1,1,1,1,0", "input_file line=none field=none reason=read_failed", private, private, true},
		{"close failure", "220,1,1,1,1,0", "input_file line=none field=none reason=close_failed", nil, private, true},
		{"canceled after close", "220,1,1,1,1,0", "canceled line=none field=none reason=canceled", nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			data := causalCLITestCSV(prefix + tc.last)
			input := &diagnosticReadCloser{reader: strings.NewReader(data), closeErr: tc.closeErr}
			if tc.readErr != nil {
				input.reader = &diagnosticErrorReader{content: []byte(data), err: tc.readErr}
			}
			if tc.cancelOnClose {
				input.onClose = cancel
			}
			stdout, stderr := &offlineHelpWriter{}, &offlineHelpWriter{}
			code := diagnoseCausalCSVRead(ctx, input, stdout, stderr, "--spacing")
			if code != 1 || stdout.calls != 0 || stderr.calls != 1 ||
				string(stderr.body) != "diagnose-causal-csv: "+tc.reason+"\n" || input.closes != 1 {
				t.Fatalf("code=%d stdout writes=%d stderr=%q closes=%d", code, stdout.calls, stderr.body, input.closes)
			}
		})
	}
}

func TestDiagnoseCausalCSVSpacingCompatibility(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runDiagnoseCausalCSVWithOpen(context.TODO(), []string{"--spacing"}, &stdout, &stderr, func(path string) (io.ReadCloser, error) {
		if path != "--spacing" {
			t.Fatalf("one operand must still be a literal path, got %q", path)
		}
		return io.NopCloser(strings.NewReader(causalCLITestCSV("100,1,1,1,1,0"))), nil
	})
	const original = "Causal CSV syntax/domain check: passed\nData rows: 1\n" +
		"Scope: unqualified input only; symbol, costs, warmup, strategy and operating admission not checked.\n"
	if code != 0 || stdout.String() != original || stderr.Len() != 0 {
		t.Fatalf("original form changed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	for _, args := range [][]string{{"CSV", "--Spacing"}, {"CSV", "--spacing", "extra"}} {
		stdout.Reset()
		code := runDiagnoseCausalCSVWithOpen(context.TODO(), args, &stdout, &stderr, func(string) (io.ReadCloser, error) {
			t.Fatal("invalid grammar opened input")
			return nil, nil
		})
		const invalid = "Usage: gelt diagnose-causal-csv <DataFile.csv>\n" +
			"diagnose-causal-csv: invalid_arguments line=none field=none reason=invalid_arguments\n"
		if code != 1 || stdout.Len() != 0 || stderr.String() != invalid {
			t.Fatalf("original argument failure changed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		stderr.Reset()
	}
}

func TestDiagnoseCausalCSVSpacingCancelAndWrite(t *testing.T) {
	data := causalCLITestCSV("100,1,1,1,1,0\n160,1,1,1,1,0")
	ctx := &diagnosticCancelContext{Context: context.Background(), cancelAt: 3}
	input := &diagnosticReadCloser{reader: strings.NewReader(data)}
	stdout, stderr := &offlineHelpWriter{}, &offlineHelpWriter{}
	if code := diagnoseCausalCSVRead(ctx, input, stdout, stderr, "--spacing"); code != 1 || stdout.calls != 0 ||
		stderr.calls != 1 || string(stderr.body) != "diagnose-causal-csv: canceled line=none field=none reason=canceled\n" || input.closes != 1 {
		t.Fatal("cancellation before write must suppress the report")
	}
	for _, err := range []error{nil, errors.New("PRIVATE_WRITE")} {
		input := &diagnosticReadCloser{reader: strings.NewReader(data)}
		stdout, stderr := &offlineHelpWriter{n: 1, err: err}, &offlineHelpWriter{err: io.ErrClosedPipe}
		if code := diagnoseCausalCSVRead(context.Background(), input, stdout, stderr, "--spacing"); code != 1 ||
			stdout.calls != 1 || stderr.calls != 1 || string(stderr.body) != "diagnose-causal-csv: output_error\n" || input.closes != 1 {
			t.Fatal("failed write must return failure without retrying or exposing the writer error")
		}
	}
}
