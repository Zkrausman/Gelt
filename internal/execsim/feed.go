package execsim

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"gelt/internal/money"
)

const (
	host = "data.alpaca.markets"
	path = "/v1beta3/crypto/us/latest/quotes"
)

type fence struct{ next http.RoundTripper }

func (f fence) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL
	if f.next == nil || r.Method != http.MethodGet || u.Scheme != "https" || u.Host != host ||
		(r.Host != "" && r.Host != host) || u.User != nil || u.Opaque != "" || u.Path != path || u.RawPath != "" || u.Fragment != "" {
		return nil, errors.New("quote request refused")
	}
	return f.next.RoundTrip(r)
}

type Reader struct {
	Transport http.RoundTripper
	Logger    *slog.Logger
	wait      func(context.Context, time.Duration) error
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
func retryAfter(s string) time.Duration {
	if n, err := strconv.ParseUint(s, 10, 64); err == nil {
		return time.Duration(min(n, 60)) * time.Second
	}
	if t, err := http.ParseTime(s); err == nil {
		return time.Until(t)
	}
	return 0
}
func classify(err error, status int) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var unknown x509.UnknownAuthorityError
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert) || errors.As(err, &record) || errors.As(err, &unknown):
		return "tls"
	case status == 429:
		return "http_429"
	case status >= 500:
		return "http_5xx"
	case status >= 400:
		return "http_4xx"
	case status == 200:
		return "body_read"
	case status != 0:
		return "http"
	default:
		return "transport"
	}
}

// Latest requires an explicitly supplied transport. No redirects or credentials.
func (a Reader) Latest(ctx context.Context, symbol string) (Quote, error) {
	if a.Transport == nil || symbol == "" {
		return Quote{}, errors.New("missing quote transport or symbol")
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	client := http.Client{Transport: fence{a.Transport}, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	wait := a.wait
	if wait == nil {
		wait = pause
	}
	logger := a.Logger
	if logger == nil {
		logger = slog.Default()
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if ctx.Err() != nil {
			break
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+path+"?symbols="+url.QueryEscape(symbol), nil)
		if err != nil {
			return Quote{}, errors.New("invalid quote request")
		}
		resp, err := client.Do(req)
		var status int
		var body []byte
		var after time.Duration
		if err == nil {
			status = resp.StatusCode
			if status == 429 || status == 503 {
				after = retryAfter(resp.Header.Get("Retry-After"))
			}
			const limit = 1 << 20
			body, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
			_ = resp.Body.Close()
			if status == 200 && err == nil {
				if len(body) > limit {
					return Quote{}, ErrInvalidQuote
				}
				return Decode(body, symbol)
			}
		}
		var code struct{ Code int }
		_ = json.Unmarshal(body, &code)
		class := classify(err, status)
		logger.Warn("quote read failed", "class", class, "status", status, "provider_code", code.Code, "attempt", attempt)
		if status != 0 && status != 200 && status != 408 && status != 429 && status < 500 {
			return Quote{}, fmt.Errorf("%s: HTTP %d", class, status)
		}
		var jitter [1]byte
		rand.Read(jitter[:])
		delay := max(after, time.Second<<(attempt-1)+time.Duration(jitter[0])*time.Millisecond)
		deadline, _ := ctx.Deadline()
		if attempt == 3 || delay >= time.Until(deadline) || wait(ctx, delay) != nil {
			break
		}
	}
	logger.Warn("quote_gap", "reason", "retries exhausted or deadline")
	return Quote{}, ErrGap
}

// Decode consumes a latest crypto quotes response without converting via float64.
func Decode(body []byte, symbol string) (Quote, error) {
	var page struct {
		Quotes map[string]struct {
			T              time.Time
			BP, AP, BS, AS money.Decimal
		}
	}
	if json.Unmarshal(body, &page) != nil {
		return Quote{}, ErrInvalidQuote
	}
	v, ok := page.Quotes[symbol]
	if !ok {
		return Quote{}, ErrGap
	}
	return (Quote{Time: v.T, Symbol: symbol, Bid: v.BP, Ask: v.AP, BidSize: v.BS, AskSize: v.AS, Source: "alpaca"}).Snapshot()
}
