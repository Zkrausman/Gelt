package metrics_test

import (
	"net/http"
	"strings"
	"testing"

	"gelt/internal/metrics"
)

func edgeExport(t *testing.T, e *metrics.Exporter) string {
	t.Helper()
	w := scrape(e, http.MethodGet, "/metrics")
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/openmetrics-text; version=1.0.0; charset=utf-8" || !strings.HasSuffix(body, "# EOF\n") {
		t.Fatal(w.Code, body)
	}
	return body
}

func TestEdgeEmptySnapshot(t *testing.T) {
	var e metrics.Exporter
	if w := scrape(&e, http.MethodGet, "/metrics"); w.Code != 503 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	if err := e.Publish(metrics.Snapshot{}); err != nil {
		t.Fatal(err)
	}
	var samples []string
	for line := range strings.SplitSeq(edgeExport(t, &e), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			samples = append(samples, line)
		}
	}
	if strings.Join(samples, "\n") != `gelt_lifecycle_transitions_total 0
gelt_notify_failures_total 0
gelt_circuit_breaker_open 0
gelt_tier3_locked 1` {
		t.Fatal(samples)
	}
}

func TestEdgeFixedLabels(t *testing.T) {
	var e metrics.Exporter
	if err := e.Publish(fixture()); err != nil {
		t.Fatal(err)
	}
	before := edgeExport(t, &e)
	// Feed aliases are closed. Special characters never reach label encoding.
	for _, suffix := range []string{"\"", "\\", "\n"} {
		s := fixture()
		s.Feeds[1].Alias = "btc_usd" + suffix
		s.NotifyFailures++
		if e.Publish(s) == nil || edgeExport(t, &e) != before {
			t.Fatalf("invalid alias changed snapshot: %q", suffix)
		}
	}
}

func TestEdgeCounterAndGauge(t *testing.T) {
	var e metrics.Exporter
	// Producer counters can exceed float64 integer precision. Gauges may fall.
	for _, tc := range []struct {
		gaps           uint64
		lag            float64
		counter, gauge string
	}{
		{9007199254740992, 1.25, "9007199254740992", "1.25"},
		{9007199254740993, 0.5, "9007199254740993", "0.5"},
		{9007199254740993, 0, "9007199254740993", "0"},
	} {
		if err := e.Publish(metrics.Snapshot{Feeds: []metrics.Feed{{Alias: "btc_usd", Gaps: tc.gaps, LagSeconds: tc.lag}}}); err != nil {
			t.Fatal(err)
		}
		body := edgeExport(t, &e)
		for _, line := range []string{"# TYPE gelt_feed_gap counter", "# TYPE gelt_bar_lag_seconds gauge", `gelt_feed_gap_total{feed="btc_usd"} ` + tc.counter, `gelt_bar_lag_seconds{feed="btc_usd"} ` + tc.gauge} {
			if strings.Count(body, "\n"+line+"\n") != 1 {
				t.Fatalf("expected %q in %s", line, body)
			}
		}
	}
}
