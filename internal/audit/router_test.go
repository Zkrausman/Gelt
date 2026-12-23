package audit

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"gelt/internal/alerts"
)

func TestQuietRouting(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "audit")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	w := newWorker(RouterConfig{Limit: 1, DedupWindow: time.Minute, QuietStart: 22, QuietEnd: 6}, f)
	w.out = make(chan []byte, 8)
	now := time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)
	e := Event{Type: FeedGap, Severity: alerts.SeverityWarning, Message: "late"}
	w.route(e, now)
	w.route(e, now)
	w.route(Event{Type: FeedGap, Severity: alerts.SeverityInfo}, now)
	if len(w.out) != 0 {
		t.Fatal("quiet hours leaked")
	}
	w.route(Event{Type: CircuitBreakerTripped}, now)
	w.route(Event{Type: DaemonHealth, Severity: alerts.SeverityCritical}, now)
	if len(w.out) != 2 {
		t.Fatal("critical alerts suppressed")
	}
	w.route(e, now.Add(7*time.Hour))
	if len(w.out) != 4 {
		t.Fatal("missing digest or new alert")
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != 7 {
		t.Fatal("wrong audit count")
	}
	for i, want := range []string{"batched", "duplicate", "rate_limited", "send", "send", "send", "send"} {
		var rec record
		if json.Unmarshal(lines[i], &rec) != nil || rec.Decision != want {
			t.Fatalf("decision %d", i)
		}
		if i == 5 && (rec.Type != DailyDigest || rec.Counts[FeedGap] != 1) {
			t.Fatal("bad summary")
		}
	}
}

func TestFullQueue(t *testing.T) {
	r := Router{queue: make(chan Event)}
	if r.Publish(Event{}) || r.dropped.Load() != 1 {
		t.Fatal("full queue")
	}
}
