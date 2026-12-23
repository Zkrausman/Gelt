package audit

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"gelt/internal/alerts"
)

type EventType string

const (
	DailyDigest           EventType = "daily_digest"
	StrategyQualified     EventType = "strategy_qualified"
	StrategyRejected      EventType = "strategy_rejected"
	StrategyPromoted      EventType = "strategy_promoted"
	StrategyDemoted       EventType = "strategy_demoted"
	CircuitBreakerTripped EventType = "circuit_breaker_tripped"
	FeedGap               EventType = "feed_gap"
	DaemonHealth          EventType = "daemon_health"
)

type Event struct {
	Type       EventType            `json:"event_type"`
	Severity   alerts.AlertSeverity `json:"severity"`
	StrategyID string               `json:"strategy_id,omitempty"`
	Message    string               `json:"message,omitempty"`
}

type record struct {
	Event
	Timestamp time.Time         `json:"timestamp"`
	Decision  string            `json:"decision"`
	Counts    map[EventType]int `json:"counts,omitempty"`
}

var sensitive = regexp.MustCompile(`(?i)authorization|bearer|//|%2f%2f|[a-f0-9]{32}|account|acct|token|secret|password|api[-_ ]?key|sk-[a-z0-9_-]{16,}|akia[0-9a-z]{16}|[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}`)

// Redact discards the whole field when it may contain credentials or account data.
// Use public strategy identifiers and operational text only.
func Redact(s string) string {
	if sensitive.MatchString(s) {
		return "[redacted]"
	}
	return s
}

type RouterConfig struct {
	AuditPath            string
	DedupWindow          time.Duration
	Limit                int // per event type per rolling minute
	QuietStart, QuietEnd int // UTC hours, equal disables batching
	Deliver              func([]byte)
}

type Router struct {
	mu      sync.RWMutex
	closed  bool
	queue   chan Event
	done    chan struct{}
	dropped atomic.Uint64
}

type worker struct {
	config RouterConfig
	file   *os.File
	out    chan []byte
	seen   map[[sha256.Size]byte]time.Time
	hits   map[EventType][]time.Time
	counts map[EventType]int
}

var routerLog = slog.New(slog.NewJSONHandler(os.Stdout, nil))

func NewRouter(c RouterConfig) (*Router, error) {
	if c.Limit < 0 || c.DedupWindow < 0 || c.QuietStart < 0 || c.QuietStart > 23 || c.QuietEnd < 0 || c.QuietEnd > 23 {
		return nil, errors.New("invalid router configuration")
	}
	if c.Limit == 0 {
		c.Limit = 60
	}
	if c.DedupWindow == 0 {
		c.DedupWindow = time.Minute
	}
	f, err := os.OpenFile(c.AuditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, errors.New("notification audit open failed")
	}
	r := &Router{queue: make(chan Event, 256), done: make(chan struct{})}
	w := newWorker(c, f)
	go w.run(r)
	return r, nil
}

func newWorker(c RouterConfig, f *os.File) *worker {
	return &worker{
		config: c, file: f,
		seen:   make(map[[sha256.Size]byte]time.Time),
		hits:   make(map[EventType][]time.Time),
		counts: make(map[EventType]int),
	}
}

// Publish never waits for disk, logging or HTTP. False indicates a dropped event.
func (r *Router) Publish(e Event) bool {
	if !r.mu.TryRLock() {
		return false
	}
	defer r.mu.RUnlock()
	if r.closed {
		return false
	}
	select {
	case r.queue <- e:
		return true
	default:
		r.dropped.Add(1)
		return false
	}
}

// Close drains the queue and flushes the local audit. Unsent quiet counts are process-local.
func (r *Router) Close() {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.queue)
	}
	r.mu.Unlock()
	<-r.done
}

func (w *worker) run(r *Router) {
	defer close(r.done)
	if w.config.Deliver != nil {
		w.out = make(chan []byte, 64)
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			for data := range w.out {
				w.config.Deliver(data)
			}
		}()
		defer func() { close(w.out); <-finished }()
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if n := r.dropped.Swap(0); n > 0 {
			routerLog.Warn("notification dropped", "class", "queue_full", "count", n)
		}
		select {
		case e, ok := <-r.queue:
			if !ok {
				if err := w.file.Close(); err != nil {
					routerLog.Error("notification failure", "class", "audit_close")
				}
				return
			}
			w.route(e, time.Now().UTC())
		case <-ticker.C:
			w.flush(time.Now().UTC())
		}
	}
}

func (c RouterConfig) quiet(now time.Time) bool {
	h := now.UTC().Hour()
	if c.QuietStart > c.QuietEnd {
		return h >= c.QuietStart || h < c.QuietEnd
	}
	return h >= c.QuietStart && h < c.QuietEnd
}

func (w *worker) flush(now time.Time) {
	if len(w.counts) == 0 || w.config.quiet(now) || !w.admit(DailyDigest, now) {
		return
	}
	w.emit(record{Event: Event{Type: DailyDigest, Severity: alerts.SeverityInfo}, Timestamp: now, Decision: "send", Counts: w.counts})
	w.counts = make(map[EventType]int)
}

func (w *worker) admit(kind EventType, now time.Time) bool {
	hits := w.hits[kind]
	for len(hits) > 0 && !hits[0].After(now.Add(-time.Minute)) {
		hits = hits[1:]
	}

	if len(hits) >= w.config.Limit {
		return false
	}
	w.hits[kind] = append(hits, now)
	return true
}

func (w *worker) route(e Event, now time.Time) {
	w.flush(now)
	switch e.Type {
	case CircuitBreakerTripped:
		e.Severity = alerts.SeverityCritical
	case DailyDigest, StrategyQualified, StrategyRejected, StrategyPromoted, StrategyDemoted, FeedGap, DaemonHealth:
	default:
		routerLog.Warn("notification dropped", "class", "invalid_type")
		return
	}
	if e.Severity != alerts.SeverityInfo && e.Severity != alerts.SeverityWarning && e.Severity != alerts.SeverityCritical {
		routerLog.Warn("notification dropped", "class", "invalid_severity")
		return
	}
	data, _ := json.Marshal(e)
	key := sha256.Sum256(data)
	e.Message = Redact(e.Message)
	e.StrategyID = Redact(e.StrategyID)
	rec := record{Event: e, Timestamp: now, Decision: "send"}
	switch {
	case now.Before(w.seen[key]):
		rec.Decision = "duplicate"
	case !w.admit(e.Type, now):
		rec.Decision = "rate_limited"
	default:
		for k, until := range w.seen {
			if !now.Before(until) {
				delete(w.seen, k)
			}
		}
		if len(w.seen) >= 8192 {
			rec.Decision = "capacity"
			break
		}
		w.seen[key] = now.Add(w.config.DedupWindow)

		if e.Severity != alerts.SeverityCritical && w.config.quiet(now) {
			w.counts[e.Type]++
			rec.Decision = "batched"
		}
	}
	w.emit(rec)
}

func (w *worker) emit(rec record) {
	data, err := json.Marshal(rec)
	if err == nil {
		_, err = w.file.Write(append(data, '\n'))
	}
	if err == nil {
		err = w.file.Sync()
	}
	if err != nil {
		routerLog.Error("notification failure", "class", "audit_write")
		return
	}
	if rec.Decision == "send" && w.out != nil {
		select {
		case w.out <- data:
		default:
			routerLog.Warn("webhook dropped", "class", "queue_full")
		}
	}
}
