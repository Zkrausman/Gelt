package shadowfleet

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gelt/internal/money"
)

const (
	CoinbaseOrigin = "https://api.exchange.coinbase.com"
	CoinbaseGrace  = time.Minute
	CoinbaseLimit  = 3650
	pageBytes      = 256 << 10
	receiptPrefix  = "coinbase-exchange received_at="
)

var products = [...]string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"}

type CoinbaseBar struct {
	Bar
	Timeframe  string
	Closed     bool
	Provenance string `json:"provenance"`
}

type CoinbaseFrame struct {
	At   time.Time     `json:"as_of"`
	Bars []CoinbaseBar `json:"bars"`
}

func CoinbaseInterval(frame string) time.Duration {
	switch frame {
	case "1h":
		return time.Hour
	case "1d":
		return day
	}
	return 0
}

// Valid checks the same complete, ordered six-product contract on resume.
// The simulation clock is bucket close. Receipt time belongs to provenance.
func (f CoinbaseFrame) Valid(frame string, now time.Time) bool {
	step := CoinbaseInterval(frame)
	if step == 0 || len(f.Bars) != len(products) || f.At.Location() != time.UTC || f.At.Unix() <= 0 {
		return false
	}
	for i, b := range f.Bars {
		raw, ok := strings.CutPrefix(b.Provenance, receiptPrefix)
		at, err := time.Parse(time.RFC3339Nano, raw)
		if !ok || err != nil || at.Location() != time.UTC || at.Format(time.RFC3339Nano) != raw || at.After(now) || at.Before(f.At.Add(CoinbaseGrace)) ||
			b.Symbol != products[i] || !b.Closed || b.Timeframe != frame || !b.T.Add(step).Equal(f.At) || !b.validFor(step) {
			return false
		}
		for _, s := range []string{b.O, b.H, b.L, b.C, b.V} {
			d, err := money.Parse(s)
			if err != nil || d.String() != s {
				return false
			}
		}
	}
	return true
}

type coinbaseFeed struct {
	client *http.Client
	now    func() time.Time
	wait   func(context.Context, time.Duration) error
}

// ReadCoinbase performs one bounded collection. The operator always passes
// nil for transport. Offline fixtures supply a RoundTripper, never a URL.
func ReadCoinbase(ctx context.Context, frame string, from, to time.Time, transport http.RoundTripper) ([]CoinbaseFrame, error) {
	if transport == nil {
		transport = &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 32 << 10}
	}
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return (coinbaseFeed{client, time.Now, sleep}).read(ctx, frame, from, to)
}

var errCandles = errors.New("invalid or incomplete Coinbase candles")

func (c coinbaseFeed) read(ctx context.Context, frame string, from, to time.Time) ([]CoinbaseFrame, error) {
	step := CoinbaseInterval(frame)
	if step == 0 || from.Unix() <= 0 || from.Location() != time.UTC || to.Location() != time.UTC ||
		!from.Equal(from.Truncate(step)) || !to.Equal(to.Truncate(step)) || !from.Before(to) ||
		to.Sub(from) > CoinbaseLimit*step || to.After(c.now().Add(-CoinbaseGrace)) {
		return nil, errCandles
	}
	frames := make([]CoinbaseFrame, int(to.Sub(from)/step))
	for i := range frames {
		frames[i].At = from.Add(time.Duration(i+1) * step)
	}
	first := true
	for _, symbol := range products {
		for start := from; start.Before(to); {
			end := start.Add(300 * step)
			if end.After(to) {
				end = to
			}
			if !first {
				if err := c.wait(ctx, 150*time.Millisecond); err != nil {
					return nil, err
				}
			}
			first = false
			query := url.Values{"start": {start.Format(time.RFC3339)}, "end": {end.Add(-step).Format(time.RFC3339)}, "granularity": {strconv.FormatInt(int64(step/time.Second), 10)}}
			endpoint := CoinbaseOrigin + "/products/" + strings.ReplaceAll(symbol, "/", "-") + "/candles?" + query.Encode()
			body, err := c.get(ctx, endpoint)
			if err != nil {
				return nil, err
			}
			received := c.now().UTC()
			if received.Before(end.Add(CoinbaseGrace)) {
				return nil, errCandles
			}
			bars, err := candlePage(body, symbol, start, end, step)
			if err != nil {
				return nil, err
			}
			for _, bar := range bars {
				i := int(bar.T.Sub(from) / step)
				frames[i].Bars = append(frames[i].Bars, CoinbaseBar{bar, frame, true, receiptPrefix + received.Format(time.RFC3339Nano)})
			}
			start = end
		}
	}
	return frames, ctx.Err()
}

// Match only complete, single-field errors. Never echo provider-controlled
// text, even when a response starts with a familiar message.
func coinbaseDiagnostic(body []byte) string {
	var compact bytes.Buffer
	if len(body) > 512 || json.Compact(&compact, body) != nil {
		return ""
	}
	switch strings.ToLower(compact.String()) {
	case `{"message":"rate limit exceeded"}`:
		return "Rate limit exceeded"
	case `{"message":"too many requests"}`:
		return "Too many requests"
	case `{"message":"internal server error"}`:
		return "Internal Server Error"
	case `{"message":"service unavailable"}`:
		return "Service unavailable"
	case `{"message":"product not found"}`:
		return "Product not found"
	case `{"code":"service_unavailable"}`:
		return "SERVICE_UNAVAILABLE"
	case `{"code":"rate_limit_exceeded"}`:
		return "RATE_LIMIT_EXCEEDED"
	}
	return ""
}

func (c coinbaseFeed) get(ctx context.Context, endpoint string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	for attempt := 0; attempt < 4; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, errCandles
		}
		req.Header.Set("User-Agent", "Gelt-Offline-Research/1.0")
		resp, err := c.client.Do(req) // #nosec G704 -- fixed Exchange origin and fixed product list
		status, class, transient := 0, "transport", true
		var retry time.Duration
		var provider string
		if err == nil {
			status, class = resp.StatusCode, "http"
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, pageBytes+1))
			_ = resp.Body.Close()
			transient = status == 408 || status == 429 || status >= 500 && status < 600
			if len(body) > pageBytes {
				class, transient = "oversize", false
			} else if status == http.StatusOK {
				if readErr == nil {
					return body, nil
				}
				class, transient = "body_read", true
			} else if readErr == nil {
				provider = coinbaseDiagnostic(body)
			}
			if h := resp.Header.Get("Retry-After"); h != "" {
				if _, err := strconv.ParseUint(h, 10, 64); err != nil {
					if _, err := http.ParseTime(h); err != nil {
						transient = false
					}
				}
				retry = retryAfter(h)
			}
		} else if errors.Is(err, context.DeadlineExceeded) {
			class = "timeout"
		} else {
			var cert *tls.CertificateVerificationError
			var dns *net.DNSError
			switch {
			case errors.As(err, &cert), errors.Is(err, http.ErrSchemeMismatch):
				class, transient = "tls", false
			case errors.As(err, &dns):
				class, transient = "dns", !dns.IsNotFound
			case resp != nil:
				status, class, transient = resp.StatusCode, "redirect", false
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		delay := max(retry, (time.Second<<attempt)+rand.N(250*time.Millisecond)) // #nosec G404 -- retry jitter only
		deadline, _ := ctx.Deadline()
		willRetry := transient && attempt < 3 && delay < time.Until(deadline)
		logger := slog.Default()
		if provider != "" {
			logger = logger.With("provider", provider)
		}
		logger.Warn("Coinbase candle request failed", "class", class, "status", status, "attempt", attempt+1, "retry", willRetry)
		if !willRetry {
			return nil, fmt.Errorf("coinbase candles stopped: class=%s status=%d attempts=%d", class, status, attempt+1)
		}
		if err := c.wait(ctx, delay); err != nil {
			return nil, err
		}
	}
	return nil, errCandles
}

// Exchange returns newest first and can prepend older history to the
// requested time range. Validate every row, retaining only [start,end).
func candlePage(raw []byte, symbol string, start, end time.Time, step time.Duration) ([]Bar, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
		return nil, errCandles
	}
	var bars []Bar
	previous := end
	for n := 0; d.More(); n++ {
		var row []json.RawMessage
		if n >= 300 || d.Decode(&row) != nil || len(row) != 6 {
			return nil, errCandles
		}
		sec, err := strconv.ParseInt(string(row[0]), 10, 64)
		if err != nil || sec <= 0 || sec >= previous.Unix() {
			return nil, errCandles
		}
		previous = time.Unix(sec, 0).UTC()
		b := Bar{Symbol: symbol, T: previous}
		for i, p := range []*string{&b.L, &b.H, &b.O, &b.C, &b.V} {
			token := row[i+1]
			if len(token) > 64 {
				return nil, errCandles
			}
			value, err := money.Parse(string(token))
			if err != nil || value.Sign() < 0 {
				return nil, errCandles
			}
			*p = value.String()
		}
		if !b.validFor(step) {
			return nil, errCandles
		}
		if !previous.Before(start) {
			bars = append(bars, b)
		}
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim(']') || d.Decode(new(json.RawMessage)) != io.EOF || len(bars) != int(end.Sub(start)/step) {
		return nil, errCandles
	}
	return bars, nil
}
