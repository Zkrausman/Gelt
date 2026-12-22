package notify

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	e := Event{Type: FeedGap, Severity: SeverityWarning, Message: "late"}
	w.route(e, now)
	w.route(e, now)
	w.route(Event{Type: FeedGap, Severity: SeverityInfo}, now)
	if len(w.out) != 0 {
		t.Fatal("quiet hours leaked")
	}
	w.route(Event{Type: CircuitBreakerTripped}, now)
	w.route(Event{Type: DaemonHealth, Severity: SeverityCritical}, now)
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

func TestRouterAppendAndRedact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit")
	for _, s := range []string{"bEaReR " + strings.Repeat("x", 24), "https://receiver.invalid/private", "account_id=example", "00000000-0000-0000-0000-000000000000"} {
		r, err := NewRouter(RouterConfig{AuditPath: path})
		if err != nil {
			t.Fatal(err)
		}
		if !r.Publish(Event{Type: StrategyQualified, Severity: SeverityInfo, Message: s, StrategyID: s}) {
			t.Fatal("queue rejected")
		}
		r.Close()
		if r.Publish(Event{}) {
			t.Fatal("accepted after close")
		}
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil || bytes.Count(data, []byte("[redacted]")) != 8 || Redact("late") != "late" {
		t.Fatal("redaction or append failed")
	}
	r := Router{queue: make(chan Event)}
	if r.Publish(Event{}) || r.dropped.Load() != 1 {
		t.Fatal("full queue")
	}
}

func TestRedactGoldenContracts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "wire_contracts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Redaction []struct {
			Input  string `json:"input"`
			Redact bool   `json:"redact"`
		} `json:"redaction"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Redaction) != 12 {
		t.Fatal(len(fx.Redaction))
	}
	for _, tc := range fx.Redaction {
		want := tc.Input
		if tc.Redact {
			want = "[redacted]"
		}
		if got := Redact(tc.Input); got != want {
			t.Fatalf("Redact(%q)=%q, want %q", tc.Input, got, want)
		}
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDelivery(t *testing.T) {
	for _, tc := range []struct {
		status        int
		safe, discord bool
		want          int
	}{
		{429, false, false, 1}, {429, false, true, 1}, {429, true, false, 2},
		{400, true, false, 1}, {503, false, true, 1}, {503, true, false, 2},
		{0, false, false, 1}, {0, true, false, 2}, {302, false, true, 1},
	} {
		calls := 0
		key := ""
		client := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				key = r.Header.Get("Idempotency-Key")
			}
			if (key != "") != tc.safe || key != r.Header.Get("Idempotency-Key") {
				t.Fatal("unstable key")
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || !json.Valid(body) || (tc.discord && !bytes.Contains(body, []byte("allowed_mentions"))) {
				t.Fatal("bad payload")
			}
			status := tc.status
			if calls > 1 {
				status = 204
			}
			if status == 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return &http.Response{StatusCode: status, Body: http.NoBody, Header: http.Header{"Retry-After": {"0"}}}, nil
		})}
		h := Webhook{URL: "https://receiver.invalid", Discord: tc.discord, Idempotent: tc.safe}
		h.send(client, []byte("{}"))
		if calls != tc.want {
			t.Fatalf("status %d got %d", tc.status, calls)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, h := range []string{"3", now.Add(3 * time.Second).Format(http.TimeFormat)} {
		if backoff(0, h, now) != 3*time.Second {
			t.Fatal("ignored retry-after")
		}
	}
	if webhookClient.Timeout != 10*time.Second {
		t.Fatal("timeout")
	}
}
