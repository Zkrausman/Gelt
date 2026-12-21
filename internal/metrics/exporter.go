// Package metrics renders bounded, caller-supplied snapshots without polling
// the engine, touching a broker, registering routes or starting a listener.
package metrics

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const (
	MaxBooks    = 64
	contentType = "application/openmetrics-text; version=1.0.0; charset=utf-8"
)

// Feed identifies a stream by a fixed public alias, btc_usd or eth_usd.
type Feed struct {
	Alias      string
	Gaps       uint64
	LagSeconds float64
}

// Book uses a stable local slot in [1, MaxBooks], never a strategy name.
// EquityUSD is a plain decimal with up to 18 integer and 18 fractional
// digits. DrawdownBPS is the nonnegative magnitude of the loss from peak.
type Book struct {
	Slot        int
	EquityUSD   string
	DrawdownBPS float64
}

// Snapshot contains cumulative counters since the producer last restarted.
// Omit unavailable feeds and books rather than reporting invented zeros.
type Snapshot struct {
	Feeds                                []Feed
	Books                                []Book
	LifecycleTransitions, NotifyFailures uint64
	CircuitBreakerOpen                   bool
}

// Exporter serves the latest complete OpenMetrics snapshot. Its zero value
// returns 503 until the first successful Publish.
type Exporter struct {
	mu   sync.RWMutex
	body string
}

var (
	decimal     = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,17})(\.[0-9]{1,18})?$`)
	errSnapshot = errors.New("invalid metrics snapshot")
)

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// Publish validates before replacing the snapshot. Invalid input leaves the
// previous snapshot untouched. The caller must handle errors and freshness.
func (e *Exporter) Publish(s Snapshot) error {
	feedNames := [...]string{"btc_usd", "eth_usd"}
	if len(s.Feeds) > len(feedNames) || len(s.Books) > MaxBooks {
		return errSnapshot
	}
	// Index by fixed aliases and slots so ordering and series count are
	// independent of input order. No caller-supplied text enters labels.
	var feeds [len(feedNames)]*Feed
	for i := range s.Feeds {
		f := &s.Feeds[i]
		index := slices.Index(feedNames[:], f.Alias)
		if index < 0 || feeds[index] != nil || !finite(f.LagSeconds) || f.LagSeconds < 0 {
			return errSnapshot
		}
		feeds[index] = f
	}
	var books [MaxBooks + 1]*Book
	for i := range s.Books {
		b := &s.Books[i]
		if b.Slot < 1 || b.Slot > MaxBooks || books[b.Slot] != nil ||
			len(b.EquityUSD) > 38 || !decimal.MatchString(b.EquityUSD) ||
			!finite(b.DrawdownBPS) || b.DrawdownBPS < 0 {
			return errSnapshot
		}
		books[b.Slot] = b
	}

	var out strings.Builder
	header := func(name, kind, help string) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	// OpenMetrics counter family names omit the _total sample suffix.
	header("gelt_feed_gap", "counter", "Detected feed gaps.")
	for i, f := range feeds {
		if f != nil {
			fmt.Fprintf(&out, "gelt_feed_gap_total{feed=%q} %d\n", feedNames[i], f.Gaps)
		}
	}
	header("gelt_bar_lag_seconds", "gauge", "Seconds since the latest completed bar.")
	for i, f := range feeds {
		if f != nil {
			fmt.Fprintf(&out, "gelt_bar_lag_seconds{feed=%q} %g\n", feedNames[i], f.LagSeconds)
		}
	}
	header("gelt_book_equity_usd", "gauge", "Marked book equity in USD.")
	for slot, b := range books {
		if b != nil {
			fmt.Fprintf(&out, "gelt_book_equity_usd{book=\"%02d\"} %s\n", slot, b.EquityUSD)
		}
	}
	header("gelt_book_drawdown_bps", "gauge", "Loss from peak in basis points.")
	for slot, b := range books {
		if b != nil {
			fmt.Fprintf(&out, "gelt_book_drawdown_bps{book=\"%02d\"} %g\n", slot, b.DrawdownBPS)
		}
	}
	header("gelt_lifecycle_transitions", "counter", "Lifecycle transitions.")
	fmt.Fprintf(&out, "gelt_lifecycle_transitions_total %d\n", s.LifecycleTransitions)
	header("gelt_notify_failures", "counter", "Notification failures.")
	fmt.Fprintf(&out, "gelt_notify_failures_total %d\n", s.NotifyFailures)
	header("gelt_circuit_breaker_open", "gauge", "One when the circuit breaker is open.")
	if s.CircuitBreakerOpen {
		out.WriteString("gelt_circuit_breaker_open 1\n")
	} else {
		out.WriteString("gelt_circuit_breaker_open 0\n")
	}
	header("gelt_tier3_locked", "gauge", "Tier 3 is locked.")
	out.WriteString("gelt_tier3_locked 1\n# EOF\n")
	e.mu.Lock()
	e.body = out.String()
	e.mu.Unlock()
	return nil
}

// ServeHTTP handles only GET /metrics. No request fields are reflected.
func (e *Exporter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/metrics" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	e.mu.RLock()
	body := e.body
	e.mu.RUnlock()
	if body == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(body))
}
