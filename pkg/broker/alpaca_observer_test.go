package broker

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Synthetic public GETs only. No status or body was captured for the incident.
func TestObserverHTTP(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 30, 0, time.UTC)
	for _, tc := range []struct {
		code       int
		body, want string
		retry      bool
		delay      time.Duration
	}{
		{403, `{"message":"secret?key=private"}`, "[redacted]", false, 0},
		{429, `{"message":"Too many requests","token":"private"}`, "too many requests", true, 7 * time.Second},
		{503, strings.Repeat("private", 500), "[redacted]", true, 7 * time.Second},
		{500, "Internal Server Error", "internal server error", true, 0},
		{400, "invalid request", "invalid request", false, 0},
	} {
		g := CryptoShadowGuard{Now: func() time.Time { return now }, Check: func() error { return nil }}
		r, tr := g.observerReader()
		transport := tr.next.(*http.Transport)
		if transport.TLSHandshakeTimeout != ObserverAttempt || transport.ResponseHeaderTimeout != ObserverAttempt || r.client.Timeout != ObserverAttempt || !transport.DisableKeepAlives {
			t.Fatal("observer limits")
		}
		body := strings.NewReader(tc.body)
		tr.next = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || len(req.Header) != 1 || req.Header.Get("Accept") != "application/json" {
				t.Fatal("unexpected public request")
			}
			return &http.Response{StatusCode: tc.code, Header: http.Header{"Retry-After": {"7"}, "Secret": {"private"}}, Body: io.NopCloser(body)}, nil
		})
		if _, err := r.btcDaily(t.Context(), now.Truncate(24*time.Hour), 1); err == nil {
			t.Fatal("accepted error")
		}
		f := tr.fault
		if f == nil || f.Status != tc.code || f.Retry != tc.retry || f.Excerpt != tc.want || f.RetryAfter != tc.delay || len(tc.body)-body.Len() > 1025 {
			t.Fatal(f)
		}
	}
	if retryAfter(now.Add(8*time.Second).Format(http.TimeFormat), now) != 8*time.Second || retryAfter(strings.Repeat("9", 100), now) < time.Minute || retryAfter("-1", now) != 0 {
		t.Fatal("Retry-After")
	}
}

func TestObserverTransportFaults(t *testing.T) {
	for _, tc := range []struct {
		err   error
		class string
		retry bool
	}{
		{context.DeadlineExceeded, "timeout", true}, {&net.DNSError{Name: "private", IsTemporary: true}, "dns", true},
		{&net.DNSError{IsNotFound: true}, "dns", false}, {tls.RecordHeaderError{}, "tls", false},
		{syscall.ECONNRESET, "transport", true}, {context.Canceled, "transport", false},
	} {
		tr := observerTransport{next: paperFixtureTransport(func(*http.Request) (*http.Response, error) { return nil, tc.err })}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.invalid/?token=private", nil)
		if _, err := tr.RoundTrip(req); err == nil || tr.fault.Class != tc.class || tr.fault.Retry != tc.retry {
			t.Fatal(tr.fault)
		}
	}
}
