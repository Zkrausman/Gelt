package shadowfleet

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	syncatomic "sync/atomic"
	"testing"
	"time"
)

type fixtureRoundTrip func(*http.Request) (*http.Response, error)

func (fn fixtureRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// Only test code rewrites the fixed production origin, always to loopback.
func fixtureExchange(t *testing.T, h http.HandlerFunc) http.RoundTripper {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	tr := &http.Transport{}
	t.Cleanup(tr.CloseIdleConnections)
	return fixtureRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "api.exchange.coinbase.com" || req.Method != "GET" || req.URL.User != nil ||
			req.Header.Get("User-Agent") == "" || len(req.Header) != 1 || req.Body != nil {
			t.Fatal("unexpected exchange request")
		}
		r := req.Clone(req.Context())
		r.URL.Scheme, r.URL.Host, r.Host = "http", s.Listener.Addr().String(), s.Listener.Addr().String()
		return tr.RoundTrip(r)
	})
}

func TestCoinbasePages(t *testing.T) {
	for _, tf := range []string{"1h", "1d"} {
		step := CoinbaseInterval(tf)
		start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		end := start.Add(301 * step)
		now := end.Add(CoinbaseGrace)
		var calls syncatomic.Int32
		rt := fixtureExchange(t, func(w http.ResponseWriter, r *http.Request) {
			n := int(calls.Add(1)) - 1
			if n >= 12 {
				t.Error("extra request")
				w.WriteHeader(400)
				return
			}
			a, b := start, end.Add(-step)
			if n%2 == 0 {
				b = b.Add(-step)
			} else {
				a = b
			}
			q := r.URL.Query()
			if r.URL.Path != "/products/"+strings.ReplaceAll(products[n/2], "/", "-")+"/candles" || len(q) != 3 ||
				q.Get("granularity") != fmt.Sprint(int64(step/time.Second)) || q.Get("start") != a.Format(time.RFC3339) || q.Get("end") != b.Format(time.RFC3339) {
				t.Error("page bounds or product")
			}
			if n%2 == 1 {
				a = a.Add(-step)
			} // valid older history
			var rows []string
			for at := b; !at.Before(a); at = at.Add(-step) {
				rows = append(rows, fmt.Sprintf("[%d,1,12,10.000000000000000001,11,1e-8]", at.Unix()))
			}
			_, _ = fmt.Fprint(w, "["+strings.Join(rows, ",")+"]")
		})
		c := coinbaseFeed{&http.Client{Transport: rt}, func() time.Time { return now }, func(context.Context, time.Duration) error { return nil }}
		frames, err := c.read(t.Context(), tf, start, end)
		if err != nil || len(frames) != 301 || calls.Load() != 12 {
			t.Fatal(err, len(frames), calls.Load())
		}
		for i, f := range frames {
			if !f.Valid(tf, now) || !f.At.Equal(start.Add(time.Duration(i+1)*step)) ||
				f.Bars[0].O != "10.000000000000000001" || f.Bars[0].V != "0.00000001" ||
				f.Bars[5].Provenance != receiptPrefix+now.Format(time.RFC3339Nano) {
				t.Fatal("incorrect frame", i)
			}
		}
		now = now.Add(-time.Nanosecond)
		if _, err := c.read(t.Context(), tf, start, end); err == nil || calls.Load() != 12 {
			t.Fatal("unclosed candle requested")
		}
	}
}

func TestCoinbaseInvalidPage(t *testing.T) {
	a := time.Unix(3600, 0).UTC()
	first, second := "[3600,1,12,10,11,0]", "[7200,1,12,10,11,0]"
	good := "[" + second + "," + first + "]"
	for _, raw := range []string{"", "null", "[]", good + " []", "[" + first + "]", "[" + first + "," + second + "]", "[" + second + "," + second + "]",
		strings.Replace(good, "3600", "3599", 1), strings.Replace(good, "7200", "10800", 1),
		strings.Replace(good, "11,0", "11,0,3", 1), strings.Replace(good, "11,0", "11", 1),
		"[" + strings.Repeat(second+",", 300) + first + "]"} {
		if _, err := candlePage([]byte(raw), "BTC/USD", a, a.Add(2*time.Hour), time.Hour); err == nil {
			t.Fatal("bad page accepted")
		}
	}
	for _, bad := range []string{"0,12,10,11,0", "11,12,10,11,0", "1,9,10,11,0", "1,12,10,11,-1", "1,12,10,11,NaN", "1,12,10,11,null", "1,12,10,11,1e-19", "1,12,10,11,1e999", "1,12,\"10\",11,0", "1,12,true,11,0"} {
		if _, err := candlePage([]byte(strings.Replace(good, "1,12,10,11,0", bad, 1)), "BTC/USD", a, a.Add(2*time.Hour), time.Hour); err == nil {
			t.Error(bad)
		}
	}
}

func TestCoinbaseRetry(t *testing.T) {
	for _, status := range []int{408, 429, 500, 503} {
		var calls syncatomic.Int32
		rt := fixtureExchange(t, func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) <= 2 {
				w.Header().Set("Retry-After", "3")
				w.WriteHeader(status)
			}
			_, _ = w.Write([]byte("[]"))
		})
		var waits []time.Duration
		c := coinbaseFeed{&http.Client{Transport: rt}, time.Now, func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
		if _, err := c.get(t.Context(), CoinbaseOrigin); err != nil || calls.Load() != 3 || len(waits) != 2 || waits[0] != 3*time.Second || waits[1] != 3*time.Second {
			t.Fatal(status, err, waits)
		}
	}
	var waits []time.Duration
	c := coinbaseFeed{&http.Client{Transport: fixtureRoundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("private") })}, time.Now, func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
	_, err := c.get(t.Context(), CoinbaseOrigin)
	if err == nil || !strings.Contains(err.Error(), "class=transport") || strings.Contains(err.Error(), "private") || len(waits) != 3 {
		t.Fatal(err, waits)
	}
	for i, d := range waits {
		if base := time.Second << i; d < base || d >= base+250*time.Millisecond {
			t.Fatal("backoff", d)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	c.wait = func(ctx context.Context, d time.Duration) error { cancel(); return sleep(ctx, d) }
	if _, err = c.get(ctx, CoinbaseOrigin); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCoinbaseRefusals(t *testing.T) {
	for _, status := range []int{301, 302, 307, 400, 401, 404, 429, 503, 200} {
		var calls syncatomic.Int32
		rt := fixtureExchange(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "https://example.invalid/private")
			if status == 503 {
				w.Header().Set("Retry-After", "18446744073709551616")
			} else {
				w.Header().Set("Retry-After", "120")
			}
			w.WriteHeader(status)
			if status == 200 {
				_, _ = w.Write([]byte(strings.Repeat("x", pageBytes+1)))
			} else {
				_, _ = w.Write([]byte("private"))
			}
		})
		a := time.Unix(3600, 0).UTC()
		_, err := ReadCoinbase(t.Context(), "1h", a, a.Add(time.Hour), rt)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("status=%d", status)) || strings.Contains(err.Error(), "private") || calls.Load() != 1 {
			t.Fatal(err, calls.Load())
		}
	}
}
