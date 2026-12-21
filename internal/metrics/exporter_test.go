package metrics_test

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"gelt/internal/metrics"
)

func scrape(e *metrics.Exporter, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Authorization", "Bearer private-credential")
	e.ServeHTTP(w, r)
	return w
}

func fixture() metrics.Snapshot {
	return metrics.Snapshot{
		Feeds:                []metrics.Feed{{Alias: "eth_usd", Gaps: 3, LagSeconds: 0.5}, {Alias: "btc_usd", LagSeconds: 42}},
		Books:                []metrics.Book{{Slot: 64, EquityUSD: "-0.000000000000000001", DrawdownBPS: 2000}, {Slot: 1, EquityUSD: "100.50", DrawdownBPS: 1.5}},
		LifecycleTransitions: 5, NotifyFailures: 7, CircuitBreakerOpen: true,
	}
}

func TestReadOnlyOpenMetrics(t *testing.T) {
	var e metrics.Exporter
	if w := scrape(&e, "GET", "/metrics"); w.Code != 503 {
		t.Fatal(w.Code)
	}
	s := fixture()
	if err := e.Publish(s); err != nil {
		t.Fatal(err)
	}
	s.Feeds[0].Alias = "tampered"
	s.Books[0].EquityUSD = "tampered"
	const want = `# HELP gelt_feed_gap Detected feed gaps.
# TYPE gelt_feed_gap counter
gelt_feed_gap_total{feed="btc_usd"} 0
gelt_feed_gap_total{feed="eth_usd"} 3
# HELP gelt_bar_lag_seconds Seconds since the latest completed bar.
# TYPE gelt_bar_lag_seconds gauge
gelt_bar_lag_seconds{feed="btc_usd"} 42
gelt_bar_lag_seconds{feed="eth_usd"} 0.5
# HELP gelt_book_equity_usd Marked book equity in USD.
# TYPE gelt_book_equity_usd gauge
gelt_book_equity_usd{book="01"} 100.50
gelt_book_equity_usd{book="64"} -0.000000000000000001
# HELP gelt_book_drawdown_bps Loss from peak in basis points.
# TYPE gelt_book_drawdown_bps gauge
gelt_book_drawdown_bps{book="01"} 1.5
gelt_book_drawdown_bps{book="64"} 2000
# HELP gelt_lifecycle_transitions Lifecycle transitions.
# TYPE gelt_lifecycle_transitions counter
gelt_lifecycle_transitions_total 5
# HELP gelt_notify_failures Notification failures.
# TYPE gelt_notify_failures counter
gelt_notify_failures_total 7
# HELP gelt_circuit_breaker_open One when the circuit breaker is open.
# TYPE gelt_circuit_breaker_open gauge
gelt_circuit_breaker_open 1
# HELP gelt_tier3_locked Tier 3 is locked.
# TYPE gelt_tier3_locked gauge
gelt_tier3_locked 1
# EOF
`
	for _, method := range []string{"POST", "DELETE", "PATCH", "PUT", "HEAD", "OPTIONS"} {
		w := scrape(&e, method, "/metrics")
		if w.Code != 405 || w.Header().Get("Allow") != "GET" || w.Body.Len() != 0 {
			t.Fatal(method, w)
		}
	}
	if w := scrape(&e, "GET", "/metrics/order-123"); w.Code != 404 || w.Body.Len() != 0 {
		t.Fatal(w)
	}
	for range 2 {
		w := scrape(&e, http.MethodGet, "/metrics?token=secret&tier3_locked=0")
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/openmetrics-text; version=1.0.0; charset=utf-8" || w.Body.String() != want {
			t.Fatal(w)
		}
	}
}

func TestRejectWithoutDisclosure(t *testing.T) {
	var e metrics.Exporter
	if err := e.Publish(fixture()); err != nil {
		t.Fatal(err)
	}
	before := scrape(&e, "GET", "/metrics").Body.String()
	reject := func(s metrics.Snapshot) {
		t.Helper()
		if err := e.Publish(s); err == nil || err.Error() != "invalid metrics snapshot" {
			t.Fatal("expected constant rejection")
		}
		if scrape(&e, "GET", "/metrics").Body.String() != before {
			t.Fatal("rejection modified published data")
		}
	}
	for _, v := range []string{"", "2026-12-21T00:00:00Z", "client_order_id-123", "https://example.org/?token=secret", "btc_usd\"}\ngelt_tier3_locked 0", strings.Repeat("strategy", 4096)} {
		reject(metrics.Snapshot{Feeds: []metrics.Feed{{Alias: v}}})
	}
	for _, v := range []string{"NaN", "+Inf", "-Inf", "50/3", "1e999", "01", "1\n# EOF", "", strings.Repeat("9", 19), "0." + strings.Repeat("0", 19)} {
		reject(metrics.Snapshot{Books: []metrics.Book{{Slot: 1, EquityUSD: v}}})
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1} {
		reject(metrics.Snapshot{Feeds: []metrics.Feed{{Alias: "btc_usd", LagSeconds: v}}})
		reject(metrics.Snapshot{Books: []metrics.Book{{Slot: 1, EquityUSD: "1", DrawdownBPS: v}}})
	}
	for _, n := range []int{-1, 0, 65, 1770000000} {
		reject(metrics.Snapshot{Books: []metrics.Book{{Slot: n, EquityUSD: "1"}}})
	}
	reject(metrics.Snapshot{Feeds: []metrics.Feed{{Alias: "eth_usd"}, {Alias: "eth_usd"}}})
	reject(metrics.Snapshot{Books: []metrics.Book{{Slot: 1, EquityUSD: "1"}, {Slot: 1, EquityUSD: "2"}}})
	reject(metrics.Snapshot{Books: make([]metrics.Book, 65)})
	reject(metrics.Snapshot{Feeds: make([]metrics.Feed, 3)})
}

func TestSeriesBound(t *testing.T) {
	var e metrics.Exporter
	s := fixture()
	s.Books = nil
	for slot := 1; slot <= 64; slot++ {
		s.Books = append(s.Books, metrics.Book{Slot: slot, EquityUSD: "1", DrawdownBPS: math.MaxFloat64})
	}
	if err := e.Publish(s); err != nil {
		t.Fatal(err)
	}
	body := scrape(&e, "GET", "/metrics").Body.String()
	series := make(map[string]bool)
	for line := range strings.SplitSeq(strings.TrimSuffix(body, "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, _ := strings.Cut(line, " ")
		v, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || series[key] {
			t.Fatal(line)
		}
		series[key] = true
	}
	if len(series) != 136 {
		t.Fatalf("%d series", len(series))
	}
}

func TestConcurrentSnapshots(t *testing.T) {
	var e metrics.Exporter
	var wg sync.WaitGroup
	for i := range uint64(16) {
		wg.Go(func() {
			if err := e.Publish(metrics.Snapshot{NotifyFailures: i, LifecycleTransitions: i}); err != nil {
				t.Error(err)
				return
			}
			body := scrape(&e, "GET", "/metrics").Body.String()
			_, rest, _ := strings.Cut(body, "\ngelt_notify_failures_total ")
			n, _, _ := strings.Cut(rest, "\n")
			if !strings.Contains(body, fmt.Sprintf("\ngelt_lifecycle_transitions_total %s\n", n)) || !strings.HasSuffix(body, "\ngelt_tier3_locked 1\n# EOF\n") || strings.Contains(body, "{book=") {
				t.Error("inconsistent snapshot")
			}
		})
	}
	wg.Wait()
}
