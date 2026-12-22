package notify

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func TestRedactEdgeFields(t *testing.T) {
	for _, tc := range []struct{ name, field string }{
		{"bearer", "Bearer INVENTED_AUTH_MARKER"},
		{"alpaca key", "APCA-API-KEY-ID: INVENTED_KEY_MARKER"},
		{"alpaca secret", "APCA-API-SECRET-KEY: INVENTED_SECOND_MARKER"},
		{"sk", "sk-INVENTED_MARKER_ONLY"},
		{"url", "https://invented:MARKER@receiver.invalid/example"},
		{"nested", `{"outer":[{"headers":{"Authorization":"Bearer INVENTED_MARKER"}}]}`},
		{"multiline", "line one\nAPCA-API-KEY-ID: INVENTED_MARKER\r\nline three"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if Redact(tc.field) != "[redacted]" {
				t.Fatal("expected whole-field redaction")
			}
			path := filepath.Join(t.TempDir(), "audit.jsonl")
			r, err := NewRouter(RouterConfig{AuditPath: path})
			if err != nil {
				t.Fatal(err)
			}
			accepted := r.Publish(Event{Type: FeedGap, Severity: SeverityWarning, StrategyID: tc.field, Message: tc.field})
			r.Close()
			raw, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				t.Fatal(err)
			}
			var got Event
			if !accepted || json.Unmarshal(raw, &got) != nil || got.Type != FeedGap ||
				got.Message != "[redacted]" || got.StrategyID != "[redacted]" || bytes.Contains(raw, []byte("MARKER")) {
				t.Fatal("expected one sanitized audit event")
			}
		})
	}
	const ordinary = "replay complete\n2 books reconciled"
	if Redact(ordinary) != ordinary {
		t.Fatal("ordinary operational text changed")
	}
}

func TestWebhookEdgeRetryBudget(t *testing.T) {
	for _, tc := range []struct {
		name       string
		idempotent bool
		status     int
		retryAfter string
		attempts   int
	}{
		{"exhaustion", true, 503, "2", 3},
		{"rate limit beyond deadline", true, 429, "31", 1},
		{"permanent refusal", true, 403, "", 1},
		{"unsafe to repeat", false, 503, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const payload = `{"message":"synthetic close"}`
				start := time.Now()
				calls := 0
				var key string
				client := &http.Client{Transport: fakeTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					if calls > tc.attempts {
						t.Fatal("unexpected additional attempt")
					}
					deadline, ok := req.Context().Deadline()
					if !ok || !deadline.Equal(start.Add(30*time.Second)) {
						t.Fatal("attempt must share the original 30s deadline")
					}
					if time.Since(start) != time.Duration(calls-1)*2*time.Second {
						t.Fatal("did not honor Retry-After")
					}
					if calls == 1 {
						key = req.Header.Get("Idempotency-Key")
					}
					if (key != "") != tc.idempotent || req.Header.Get("Idempotency-Key") != key {
						t.Fatal("incorrect idempotency key policy")
					}
					body, err := io.ReadAll(req.Body)
					_ = req.Body.Close()
					if err != nil || req.Method != http.MethodPost || string(body) != payload {
						t.Fatal("webhook request changed")
					}
					rec := httptest.NewRecorder()
					rec.Header().Set("Retry-After", tc.retryAfter)
					rec.WriteHeader(tc.status)
					return rec.Result(), nil
				})}
				Webhook{URL: "https://receiver.invalid/hook", Idempotent: tc.idempotent}.send(client, []byte(payload))
				if calls != tc.attempts || time.Since(start) >= 30*time.Second {
					t.Fatalf("attempts=%d elapsed=%v", calls, time.Since(start))
				}
			})
		})
	}
}
