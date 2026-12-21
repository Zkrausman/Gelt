package broker

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const ObserverAttempt = 15 * time.Second

// ObserverFault carries only safe diagnostics across the public reader boundary.
type ObserverFault struct {
	Class      string
	Status     int
	Excerpt    string
	Retry      bool
	RetryAfter time.Duration
}

func (f *ObserverFault) Error() string { return f.Class }

func observerFault(err error) *ObserverFault {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var network net.Error
	switch {
	case errors.As(err, &dns):
		return &ObserverFault{Class: "dns", Retry: dns.IsTimeout || dns.IsTemporary}
	case errors.As(err, &cert) || errors.As(err, &record):
		return &ObserverFault{Class: "tls"}
	case errors.As(err, &network) && network.Timeout():
		return &ObserverFault{Class: "timeout", Retry: true}
	}
	return &ObserverFault{Class: "transport", Retry: errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)}
}

// Never echo arbitrary provider text, including credentials in a message.
func observerExcerpt(body io.Reader) string {
	raw, err := io.ReadAll(io.LimitReader(body, 1025))
	if err != nil || len(raw) > 1024 {
		return "[redacted]"
	}
	var obj struct{ Message string }
	if json.Unmarshal(raw, &obj) == nil {
		raw = []byte(obj.Message)
	}
	switch msg := strings.ToLower(strings.TrimSpace(string(raw))); msg {
	case "internal server error", "service unavailable", "bad gateway", "gateway timeout", "too many requests", "forbidden", "unauthorized", "invalid request", "rate limit exceeded":
		return msg
	}
	return "[redacted]"
}

// Saturate oversized decimal delays beyond any observer operation.
func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if at, err := http.ParseTime(value); err == nil {
		return max(0, at.Sub(now))
	}
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0
	}
	seconds, err := strconv.ParseUint(value, 10, 32)
	if err != nil || seconds >= 60 {
		return time.Minute
	}
	return time.Duration(seconds) * time.Second
}

// One synchronous reader per attempt. Capture faults before the shared market
// decoder flattens them. Never install this transport on an account client.
type observerTransport struct {
	next  http.RoundTripper
	fault *ObserverFault
}

func (t *observerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		t.fault = observerFault(err)
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		code := resp.StatusCode
		t.fault = &ObserverFault{Class: "http", Status: code, Excerpt: observerExcerpt(resp.Body), Retry: code == 408 || code == 429 || code == 500 || code == 502 || code == 503 || code == 504}
		if code == 429 || code == 503 {
			t.fault.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), time.Now())
		}
	} else {
		resp.Body = &observerBody{resp.Body, t}
	}
	return resp, nil
}

type observerBody struct {
	io.ReadCloser
	transport *observerTransport
}

func (b *observerBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		b.transport.fault = observerFault(err)
	}
	return n, err
}

func (g CryptoShadowGuard) observerReader() (observationReader, *observerTransport) {
	client := newAlpacaReadOnlyHTTPClient()
	tr := client.Transport.(*http.Transport)
	tr.DialContext = (&net.Dialer{Timeout: ObserverAttempt}).DialContext
	tr.TLSHandshakeTimeout = ObserverAttempt
	tr.ResponseHeaderTimeout = ObserverAttempt
	client.Timeout = ObserverAttempt
	capture := &observerTransport{next: tr}
	client.Transport = capture
	return observationReader{client: g.wrap(client), now: g.Now}, capture
}

func (g CryptoShadowGuard) ReadObserverBars(ctx context.Context, pair string) (CryptoWindow, error) {
	if g.Now == nil || g.Check == nil {
		return CryptoWindow{}, ErrOptionsReadConfig
	}
	r, capture := g.observerReader()
	w, err := r.headlessBars(ctx, pair)
	if capture.fault != nil {
		return CryptoWindow{}, capture.fault
	}
	return w, err
}

func (g CryptoShadowGuard) ReadObserverDaily(ctx context.Context, end time.Time, count int) (BTCDaily, error) {
	if g.Now == nil || g.Check == nil {
		return BTCDaily{}, ErrOptionsReadConfig
	}
	r, capture := g.observerReader()
	w, err := r.btcDaily(ctx, end, count)
	if capture.fault != nil {
		return BTCDaily{}, capture.fault
	}
	return w, err
}
