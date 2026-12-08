package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/shadow"
)

const shadowMetricsFill = `"quantity":2,"entry_price":10,"market_price":10,"fill_price":10,"entry_time":"2026-08-20T14:00:00Z"`

func shadowMetricsRow(id, slippage string) string {
	return fmt.Sprintf(`{"id":%q,"plan_name":"TEST","symbol":%q,"status":"OPEN",%s%s}`, id, id, shadowMetricsFill, slippage)
}

func TestShadowMetricsRecordedOnly(t *testing.T) {
	known := shadowMetricsRow("positive", `,"slippage_usd":0.25`)
	zero := shadowMetricsRow("zero", `,"slippage_usd":0`)
	closed := `{"id":"closed","status":"CLOSED",` + shadowMetricsFill + `,"exit_price":11,"exit_time":"2026-08-20T15:00:00Z","slippage_usd":0.5,"pnl_usd":2}`
	for _, tc := range []struct {
		name, data string
		wants      []string
	}{
		{"complete", `[` + known + `,` + zero + `,` + closed + `]`, []string{`id="positive" status=OPEN recorded_simulated_slippage_usd=0.25`, `id="zero" status=OPEN recorded_simulated_slippage_usd=0`, `id="closed" status=CLOSED recorded_simulated_slippage_usd=0.5`, "row sum (USD): 0.75 (3/3 supported)"}},
		{"unknowns", `[` + known + `,` + shadowMetricsRow("missing", "") + `,` + shadowMetricsRow("null", `,"slippage_usd":null`) + `,` + shadowMetricsRow("negative", `,"slippage_usd":-1`) + `,{"id":"placeholder","status":"CLOSED","slippage_usd":0},{"id":"unsupported","status":"CLOSED","slippage_usd":1,"pnl_usd":-100,"amount_usd":500,"max_drawdown":99,"buying_power_reduction":50}]`, []string{`id="missing" status=OPEN recorded_simulated_slippage_usd=N/A`, `id="null" status=OPEN recorded_simulated_slippage_usd=N/A`, `id="negative" status=OPEN recorded_simulated_slippage_usd=N/A`, `id="placeholder" status=CLOSED recorded_simulated_slippage_usd=N/A`, `id="unsupported" status=CLOSED recorded_simulated_slippage_usd=N/A`, "row sum (USD): N/A (1/6 supported)"}},
		{"empty", `[]`, []string{"Recorded entries: 0", "row sum (USD): N/A (0/0 supported)"}},
		{"overflow", `[` + shadowMetricsRow("one", `,"slippage_usd":1e308`) + `,` + shadowMetricsRow("two", `,"slippage_usd":1e308`) + `]`, []string{"row sum (USD): N/A (2/2 supported)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "journal.json")
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostic bytes.Buffer
			if code := runShadowMetrics([]string{path}, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
				t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
			}
			for _, want := range append(tc.wants, "RECORDED SIMULATION ONLY; NOT LIVE", "Observed marked-equity drawdown: N/A", "Observed buying-power reduction: N/A", "not account slippage, fees, package attribution") {
				if !strings.Contains(out.String(), want) {
					t.Errorf("missing %q in %s", want, out.String())
				}
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != tc.data {
				t.Fatalf("journal changed: %v", err)
			}
			files, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(files) != 1 {
				t.Fatalf("unexpected side effects: %v %v", files, err)
			}
		})
	}
}

func TestShadowMetricsRejectsInvalidInput(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ name, data, want string }{
		{"malformed", `[{`, "invalid_journal"},
		{"wrong top level", `{}`, "invalid_journal"},
		{"duplicate", `[{"id":"x","status":"CLOSED"},{"id":"X","status":"CLOSED"}]`, "invalid_journal"},
		{"unknown status", `[{"id":"x","status":"MAYBE"}]`, "invalid_journal"},
		{"wrong slippage type", `[{"id":"x","status":"CLOSED","slippage_usd":"1"}]`, "invalid_journal"},
		{"over rows", "[" + strings.Repeat(`{},`, shadow.RecordedReplayMaxEntries) + `{}]`, "resource_limit"},
		{"over bytes", strings.Repeat(" ", shadowMetricsMaxBytes+1), "resource_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "private-canary.json")
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostic bytes.Buffer
			if code := runShadowMetrics([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-metrics: "+tc.want+"\n" {
				t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
	for _, tc := range []struct {
		args []string
		want string
	}{{nil, "invalid_arguments"}, {[]string{"--daemon", "extra"}, "invalid_arguments"}, {[]string{filepath.Join(dir, "private-missing.json")}, "input_file"}, {[]string{dir}, "input_file"}} {
		var out, diagnostic bytes.Buffer
		if code := runShadowMetrics(tc.args, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-metrics: "+tc.want+"\n" {
			t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
		}
	}
}

func TestShadowMetricsFailsClosedOnCorruptObservationSidecar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.json")
	if err := os.WriteFile(path, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shadow.ShadowObservationJournalPath(path), []byte(`[{`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := runShadowMetrics([]string{path}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-metrics: invalid_observation_journal\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestShadowMetricsHelp(t *testing.T) {
	for _, args := range [][]string{{"help", "shadow-metrics"}, {"--help", "shadow-metrics"}, {"-h", "shadow-metrics"}, {"shadow-metrics", "--help"}, {"shadow-metrics", "-h"}} {
		var out, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diagnostic); !handled || code != 0 || out.String() != shadowMetricsHelp || diagnostic.Len() != 0 {
			t.Fatalf("bad help %q", args)
		}
	}
	if !strings.Contains(globalHelp(Version), "shadow-metrics") {
		t.Fatal("missing global discovery")
	}
}

type shadowMetricsShortWriter struct{}

func (shadowMetricsShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestShadowMetricsOutputFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.json")
	if err := os.WriteFile(path, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	var diagnostic bytes.Buffer
	if code := runShadowMetrics([]string{path}, shadowMetricsShortWriter{}, &diagnostic); code != 1 || diagnostic.String() != "shadow-metrics: output_error\n" {
		t.Fatalf("code=%d diagnostic=%q", code, diagnostic.String())
	}
}
