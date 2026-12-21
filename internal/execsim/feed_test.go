package execsim

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFence(t *testing.T) {
	f := fence{transport(func(*http.Request) (*http.Response, error) { t.Fatal("dialed"); return nil, nil })}
	for _, tc := range [][2]string{{"POST", host + path}, {"GET", host + "/v2/orders"}, {"GET", "paper-api.alpaca.markets" + path}, {"GET", host + ".example" + path}} {
		req, err := http.NewRequestWithContext(t.Context(), tc[0], "https://"+tc[1], nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.RoundTrip(req); err == nil {
			t.Fatal(tc)
		}
	}
}

func TestLatest(t *testing.T) {
	for _, tc := range []struct {
		statuses     []int
		after, class string
		gap          bool
	}{
		{[]int{429, 503, 200}, "0", "http_429", false}, {[]int{503, 200}, "6", "http_5xx", false},
		{[]int{401}, "", "http_4xx", false}, {[]int{400}, "", "http_4xx", false}, {[]int{403}, "", "http_4xx", false},
		{[]int{302}, "", "http", false}, {[]int{429}, "90", "http_429", true}, {[]int{500, 502, 503}, "", "http_5xx", true},
		{[]int{0, 0, 0}, "", "timeout", true},
	} {
		var logs bytes.Buffer
		calls := 0
		a := Reader{Logger: slog.New(slog.NewJSONHandler(&logs, nil)), wait: func(_ context.Context, d time.Duration) error {
			base := time.Second << (calls - 1)
			if d < base || (tc.after == "6" && d != 6*time.Second) || (tc.after != "6" && d > base+255*time.Millisecond) {
				t.Fatal(d)
			}
			return nil
		}}
		a.Transport = transport(func(r *http.Request) (*http.Response, error) {
			deadline, ok := r.Context().Deadline()
			if !ok || time.Until(deadline) > 15*time.Second || r.URL.Query().Get("symbols") != "BTC/USD" || calls >= len(tc.statuses) {
				t.Fatal("unexpected request")
			}
			status := tc.statuses[calls]
			calls++
			if status == 0 {
				return nil, context.DeadlineExceeded
			}
			body := `{"code":123,"message":"secret"}`
			if status == 200 {
				body = `{"quotes":{"BTC/USD":{"bp":10,"ap":11,"bs":1,"as":2,"t":"2026-01-01T01:00:00+01:00"}}}`
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Retry-After": {tc.after}, "Location": {"https://paper-api.alpaca.markets/v2/orders"}}}, nil
		})
		q, err := a.Latest(t.Context(), "BTC/USD")
		success := tc.statuses[len(tc.statuses)-1] == 200
		if calls != len(tc.statuses) || errors.Is(err, ErrGap) != tc.gap || (err == nil) != success || !strings.Contains(logs.String(), `"class":"`+tc.class+`"`) || strings.Contains(logs.String(), "secret") {
			t.Fatal(calls, err, logs.String())
		}
		if success && (q.Mid != dec("10.5") || q.Time.Location() != time.UTC) {
			t.Fatal(q)
		}
	}
	if classify(&net.DNSError{}, 0) != "dns" || classify(tls.RecordHeaderError{}, 0) != "tls" {
		t.Fatal("transport class")
	}
}
