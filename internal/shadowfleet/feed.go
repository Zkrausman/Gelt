package shadowfleet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gelt/pkg/rules"
)

const day = 24 * time.Hour

type Bar struct {
	Symbol        string
	T             time.Time
	O, H, L, C, V string
}

func (b Bar) validFor(interval time.Duration) bool {
	o, h, l, c, v := number(b.O), number(b.H), number(b.L), number(b.C), number(b.V)
	return rules.ShadowSymbol(b.Symbol) && !b.T.IsZero() && b.T.Location() == time.UTC && b.T.Equal(b.T.Truncate(interval)) &&
		o != nil && h != nil && l != nil && c != nil && v != nil && l.Sign() > 0 && l.Cmp(o) <= 0 && l.Cmp(c) <= 0 && h.Cmp(o) >= 0 && h.Cmp(c) >= 0
}

type series map[time.Time]Bar
type feed interface {
	read(context.Context, string, time.Time, time.Time) (series, error)
}
type tape struct {
	data       map[string]series
	start, end time.Time
	digest     string
}

func (t tape) read(_ context.Context, symbol string, _, _ time.Time) (series, error) {
	return t.data[symbol], nil
}

func replay(path, pin string) (tape, error) {
	return replayAt(path, pin, day)
}

func replayAt(path, pin string, interval time.Duration) (tape, error) {
	var t tape
	raw, err := os.ReadFile(path) // #nosec G304 -- operator-supplied offline tape
	if err != nil {
		return t, err
	}
	t.digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	if pin != "" && pin != t.digest {
		return t, errors.New("tape SHA-256 mismatch")
	}
	var bars []Bar
	if strings.HasSuffix(path, ".csv") {
		rows, e := csv.NewReader(bytes.NewReader(raw)).ReadAll()
		if e != nil || len(rows) < 2 || strings.Join(rows[0], ",") != "symbol,t,o,h,l,c,v" || len(rows[0]) != 7 {
			return t, errors.New("invalid CSV")
		}
		for _, r := range rows[1:] {
			stamp, e := time.Parse(time.RFC3339, r[1])
			if e != nil {
				return t, errors.New("invalid timestamp")
			}
			bars = append(bars, Bar{r[0], stamp, r[2], r[3], r[4], r[5], r[6]})
		}
	} else {
		var declared time.Duration
		bars, declared, err = DecodeBars(raw)
		if err != nil || declared != 0 && declared != interval {
			return t, errors.New("invalid JSON tape")
		}
	}
	now := time.Now()
	t.data = map[string]series{}
	for _, b := range bars {
		if !b.validFor(interval) || b.T.Add(interval).After(now) {
			return t, errors.New("invalid OHLCV")
		}
		if t.data[b.Symbol] == nil {
			t.data[b.Symbol] = series{}
		}
		if prev, ok := t.data[b.Symbol][b.T]; ok && prev != b {
			return t, errors.New("conflicting duplicate")
		}
		t.data[b.Symbol][b.T] = b
		if t.start.IsZero() || b.T.Before(t.start) {
			t.start = b.T
		}
		if b.T.After(t.end) {
			t.end = b.T
		}
	}
	return t, nil
}

type alpaca struct {
	mu        sync.RWMutex
	notBefore map[string]time.Time
	client    *http.Client
	wait      func(context.Context, time.Duration) error
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
func retryAfter(h string) time.Duration {
	if n, e := strconv.ParseUint(h, 10, 64); e == nil {
		return time.Duration(min(n, 9223372036)) * time.Second
	}
	if t, e := http.ParseTime(h); e == nil {
		return time.Until(t)
	}
	return 0
}

var errFatalHTTP = errors.New("non-transient market data response")

func (a *alpaca) read(ctx context.Context, symbol string, start, end time.Time) (series, error) {
	a.mu.RLock()
	until := a.notBefore[symbol]
	a.mu.RUnlock()
	if time.Now().Before(until) {
		return nil, errors.New("provider retry window active")
	}
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	q := url.Values{"symbols": {symbol}, "timeframe": {"1Day"}, "sort": {"asc"}, "start": {start.Format(time.RFC3339)}, "end": {end.Add(day - time.Nanosecond).Format(time.RFC3339Nano)}, "limit": {"10000"}}
	for i := 0; i < 4; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://data.alpaca.markets/v1beta3/crypto/us/bars?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		resp, err := a.client.Do(req)
		status := 0
		class := "transport"
		var code struct{ Code int }
		delay := time.Second<<i + time.Duration(rand.IntN(1000))*time.Millisecond // #nosec G404 -- retry jitter only
		if err == nil {
			status = resp.StatusCode
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
			_ = resp.Body.Close()
			if status == 200 && readErr == nil {
				return decode(body, symbol, start, end)
			}
			class = "http"
			if status == 200 {
				class = "body_read"
			}
			_ = json.Unmarshal(body, &code)
			if status == 429 || status == 503 {
				after := retryAfter(resp.Header.Get("Retry-After"))
				delay = max(delay, after)
				if after > 0 {
					a.mu.Lock()
					if a.notBefore == nil {
						a.notBefore = make(map[string]time.Time)
					}
					a.notBefore[symbol] = time.Now().Add(after)
					a.mu.Unlock()
				}
			}
		} else if os.IsTimeout(err) {
			class = "timeout"
		}
		slog.Warn("feed failure", "symbol", symbol, "class", class, "attempt", i+1, "status", status, "provider_code", code.Code)
		if status != 0 && status != 200 && status != 408 && status != 429 && status < 500 {
			return nil, fmt.Errorf("%w: HTTP %d", errFatalHTTP, status)
		}
		deadline, _ := ctx.Deadline()
		if i == 3 || time.Until(deadline) <= delay || a.wait(ctx, delay) != nil {
			break
		}
	}
	return nil, errors.New("feed retries exhausted")
}

func decode(raw []byte, symbol string, start, end time.Time) (series, error) {
	var page struct {
		Bars map[string][]struct {
			T             time.Time
			O, H, L, C, V json.Number
		}
		Token string `json:"next_page_token"`
	}
	if json.Unmarshal(raw, &page) != nil || page.Token != "" {
		return nil, errors.New("invalid or incomplete daily page")
	}
	out := series{}
	for _, r := range page.Bars[symbol] {
		b := Bar{symbol, r.T, r.O.String(), r.H.String(), r.L.String(), r.C.String(), r.V.String()}
		if (b.Symbol != "BTC/USD" && b.Symbol != "ETH/USD") || !b.validFor(day) || b.T.Before(start) || b.T.After(end) {
			return nil, errors.New("invalid provider bar")
		}
		if _, ok := out[b.T]; ok {
			return nil, errors.New("duplicate provider bar")
		}
		out[b.T] = b
	}
	return out, nil
}
