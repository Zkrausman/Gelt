package barbellpaper

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Exercise the wire contract only with in-process test transports.
func fixtureHTTP(rt http.RoundTripper) exchange {
	return func(ctx context.Context, method, id string, body []byte) (reply, error) {
		target := origin + "/v2/orders"
		if method == http.MethodGet {
			target = origin + "/v2/orders:by_client_order_id?client_order_id=" + url.QueryEscape(id)
		}
		return request(ctx, rt, method, target, body)
	}
}

func TestPinnedOrigin(t *testing.T) {
	t.Parallel()
	rt := transport(func(*http.Request) (*http.Response, error) { t.Fatal("escaped guard"); return nil, errHold })
	for _, base := range []string{"http://paper-api.alpaca.markets", "https://wrong.invalid", origin + ":443", "https://user@paper-api.alpaca.markets", origin + ".invalid"} {
		if _, err := request(t.Context(), rt, "GET", base+"/v2/orders", nil); err == nil {
			t.Fatal(base)
		}
	}
	for _, code := range []int{301, 302, 307, 308} {
		replies := script{{Code: code}}
		if _, err := request(t.Context(), &replies, "GET", origin+"/v2/orders", nil); err == nil {
			t.Fatal(code)
		}
	}
	wrong := script{{URL: origin + "/v2/orders:by_client_order_id?client_order_id=other"}}
	if _, err := wrong.next(t.Context(), "GET", "expected", nil); err == nil || len(wrong) != 1 {
		t.Fatal("consumed a different order's fixture")
	}
}

func journal(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func absent() reply {
	return reply{Code: 404, Body: json.RawMessage(`{"code":40410000,"message":"order not found"}`)}
}

func TestReboot(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	o := *plan(t, f, s).Intents[1].Order
	dir := t.TempDir()
	root := journal(t, dir)
	calls := 0
	rt := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if _, ok := r.Context().Deadline(); !ok || r.URL.Host != "paper-api.alpaca.markets" || r.URL.Scheme != "https" || len(r.Header) > 1 {
			t.Fatal(r.URL)
		}
		if calls == 1 && r.Method == "GET" && r.URL.Path == "/v2/orders:by_client_order_id" && r.URL.Query().Get("client_order_id") == o.ID {
			fixture := script{absent()}
			return fixture.RoundTrip(r)
		}
		if calls != 2 || r.Method != "POST" || r.URL.Path != "/v2/orders" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal(r.URL)
		}
		body, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		marker, readErr := root.ReadFile(o.ID + ".json")
		if err != nil || readErr != nil || !bytes.Equal(marker, body) || !bytes.Equal(body, encoded(t, o)) {
			t.Fatal("missing pre-POST journal")
		}
		return nil, io.ErrUnexpectedEOF
	})
	if new(cycle).submit(t.Context(), fixtureHTTP(rt), root, o) != "hold" || calls != 2 {
		t.Fatal(calls)
	}
	s.Positions = []position{{"BTC/USD", "0.000707247", "0.000707247", "100000.000000000"}}
	changed := *plan(t, f, s).Intents[1].Order
	if changed.ID != o.ID || changed.Notional.String() != "175.00" {
		t.Fatal(changed)
	}
	reboot := journal(t, dir)
	missing := script{absent(), absent()}
	if new(cycle).submit(t.Context(), fixtureHTTP(&missing), reboot, changed) != "hold" || len(missing) != 1 {
		t.Fatal("reposted after lost ack")
	}
	for _, status := range []string{"accepted", "pending_new", "partially_filled", "filled"} {
		replies := script{{Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, status})}, absent()}
		if new(cycle).submit(t.Context(), fixtureHTTP(&replies), reboot, changed) != "existing" || len(replies) != 1 {
			t.Fatal(status)
		}
	}
}

func TestRefusalAndRetry(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	o := *plan(t, f, s).Intents[0].Order
	ack := reply{Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "accepted"})}
	for _, bad := range []reply{{Code: 403}, {Code: 422}, {Code: 404, Body: json.RawMessage("{}")}, {Code: 503, RetryAfter: "60"},
		{Code: 200, Body: encoded(t, acknowledgement{o.ID, "TLT", "buy", "new"})}} {
		replies := script{bad, ack}
		if new(cycle).submit(t.Context(), fixtureHTTP(&replies), journal(t, t.TempDir()), o) != "hold" || len(replies) != 1 {
			t.Fatal(bad)
		}
	}
	for _, code := range []int{403, 422, 503, 307} {
		replies := script{absent(), {Code: code}, ack}
		if new(cycle).submit(t.Context(), fixtureHTTP(&replies), journal(t, t.TempDir()), o) != "hold" || len(replies) != 1 {
			t.Fatal(code)
		}
	}
	retries := script{{Code: 429, RetryAfter: "0"}, {Code: 503}, absent(), ack}
	if new(cycle).submit(t.Context(), fixtureHTTP(&retries), journal(t, t.TempDir()), o) != "submitted" || len(retries) != 0 {
		t.Fatal("lookup retry")
	}
}

func TestConcurrentClaim(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	o := *plan(t, f, s).Intents[0].Order
	root := journal(t, t.TempDir())
	ctx := context.Background()
	ack := reply{Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "new"})}
	var wg sync.WaitGroup
	outcomes := make(chan string, 2)
	for range 2 {
		wg.Go(func() {
			replies := script{absent(), ack}
			outcomes <- new(cycle).submit(ctx, fixtureHTTP(&replies), root, o)
		})
	}
	wg.Wait()
	first, second := <-outcomes, <-outcomes
	if first != "submitted" && second != "submitted" || first != "hold" && second != "hold" {
		t.Fatal("expected exactly one claim")
	}
}

func TestPendingBuyAcrossBars(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for j, at := range []string{openTime, "2025-07-03T13:30:00Z"} {
		f, s := sample(t, at)
		f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
		if j == 1 {
			s.Cash = "275.00"
		}
		o := *plan(t, f, s).Intents[0].Order
		missing := absent()
		missing.URL = origin + "/v2/orders:by_client_order_id?client_order_id=" + o.ID
		rt := script{missing, {URL: origin + "/v2/orders", Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, "buy", "new"})}}
		var out bytes.Buffer
		err := Simulate(t.Context(), encoded(t, f), encoded(t, s), encoded(t, rt), dir, &out)
		if j == 0 && (err != nil || !bytes.Contains(out.Bytes(), []byte(`"submitted"`))) {
			t.Fatal(err, out.String())
		}
		if j == 1 && (err == nil || bytes.Contains(out.Bytes(), []byte(`"submitted"`))) {
			t.Fatal("second $225 commitment", out.String())
		}
		if j == 1 {
			s.PendingBuys = []string{"ETH/USD"}
			f.ETFHeld, f.CryptoHeld = "GLD", "BTC/USD"
			p := plan(t, f, s)
			if p.Intents[0].Order == nil || p.Intents[1].Deferred != "PENDING_BUY" {
				t.Fatal(p)
			}
		}
	}
}
