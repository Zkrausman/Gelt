//go:build gelt_btc_paper

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type marketReplay struct {
	*fixture
	reserved                    bool
	afterAccount                func()
	state                       store
	payload                     []byte
	failure, managed, available string
}

func (*marketReplay) offlinePaperReplay() {}
func (h *marketReplay) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "paper-api.alpaca.markets" || r.URL.Scheme != "https" || r.GetBody != nil {
		h.t.Fatal("route")
	}
	code := 200
	body := ""
	switch r.Method + " " + r.URL.Path {
	case "POST /v2/orders":
		if !h.reserved {
			h.t.Fatal("reservation lost")
		}
		h.posts++
		h.payload, _ = io.ReadAll(r.Body)
		var i marketIntent
		raw := h.state.read("intent")
		if json.Unmarshal(raw, &i) != nil || i.Signal == "" || i.KnownAt.UTC.IsZero() || i.Route != marketRoute || !bytes.Equal(i.Payload, h.payload) || string(h.state.read("breakout")) != digest(raw) {
			h.t.Fatal("intent not committed")
		}
		h.client = selectFields(h.payload, "client_order_id").str("client_order_id")
		if h.lost {
			return nil, io.ErrUnexpectedEOF
		}
		if h.failure != "" {
			code, body = 422, h.failure
		}
	case "GET /v2/orders:by_client_order_id":
		h.lookups++
		if h.client == "" || r.URL.RawQuery != "client_order_id="+h.client {
			h.t.Fatal("replacement")
		}
		if h.missing {
			code, body = 404, "{}"
		}
	case "GET /v2/account":
		if h.afterAccount != nil {
			h.afterAccount()
		}
		return h.fixture.RoundTrip(r)
	default:
		return h.fixture.RoundTrip(r)
	}
	if body == "" {
		id := orderID
		if h.wrongID {
			id = accountID
		}
		body = `{"future":0,"future":null,"id":"` + id + `","status":"new","filled_qty":"0",` + string(h.payload[1:])
		if h.wrongQty {
			body = strings.Replace(body, "10.00", "100.00", 1)
		}
	}
	return &http.Response{Request: r, StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"req-123"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}

func newMarket(t *testing.T) (*paperOperator, *marketReplay, *dailyInput) {
	t.Helper()
	session, d, f, old := replaySession(t)
	d.signal.Closes[0] = "101"
	root, err := os.Open(old.home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	s, err := openPrivateDir(filepath.Join(old.home, sessionSlot))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.dir.Close() })
	run := marketRun{accountID, release, marketRoute, d.seedAt, d.seedAt.UTC.Add(24 * time.Hour)}
	if s.once("market-run", encoded(run)) != nil {
		t.Fatal("approval")
	}
	h := &marketReplay{fixture: f, state: s, managed: "0", available: ownerBTC}
	op := &paperOperator{root: root, approval: digest(encoded(run)), release: release, api: paperAPI{"test-only", "fake", h}, now: session.current.now,
		daily: func(context.Context) (dailyInput, error) { return d, nil },
		market: &marketBinding{run: run, inventory: func(_ context.Context, r marketRun) (inventoryLease, error) {
			if r != run {
				t.Fatal("wrong account or release")
			}
			if h.reserved {
				return inventoryLease{}, errHold
			}
			h.reserved = true
			return inventoryLease{snapshot: func(context.Context) (string, string, error) { return h.managed, h.available, nil }, release: func() { h.reserved = false }}, nil
		}}}
	return op, h, &d
}

func invokeMarket(t *testing.T, op *paperOperator, wantErr bool) marketReceipt {
	t.Helper()
	var b bytes.Buffer
	err := sessionEntry([]string{marketCommand}, op, &b)
	var got marketReceipt
	if (err != nil) != wantErr || json.Unmarshal(b.Bytes(), &got) != nil || strings.Contains(b.String(), accountID) || strings.Contains(b.String(), "fake") {
		t.Fatal(err, b.String())
	}
	return got
}

func TestMarketDecisions(t *testing.T) {
	if entry([]string{marketCommand}) == nil {
		t.Fatal("runtime enabled")
	}
	for _, mode := range []string{"buy", "sell", "long", "tie", "missing", "late", "invalid", "short", "stale", "below"} {
		t.Run(mode, func(t *testing.T) {
			op, h, d := newMarket(t)
			want := "NO_DECISION"
			switch mode {
			case "buy":
				want = "LONG"
			case "sell", "long":
				h.managed, h.available = "0.000123456", "0.000330703"
				want = "LONG"
				if mode == "sell" {
					want = "CASH"
					d.signal.Closes[0] = "100"
				}
			case "tie":
				want = "CASH"
				d.signal.Closes[0] = "100"
			case "below":
				want = "CASH"
				d.signal.Closes[0] = "99"
			case "missing":
				d.signal.Closes = nil
			case "short":
				d.seed.Closes = d.seed.Closes[:149]
			case "invalid":
				d.signal.Closes[0] = "0"
			case "late":
				h.now.UTC = d.signal.End.Add(120 * time.Second)
			case "stale":
				d.signal.End = d.seed.End
			}
			got := invokeMarket(t, op, false)
			if got.Decision != want {
				t.Fatal(got)
			}
			if mode != "buy" && mode != "sell" {
				if h.posts != 0 || got.Hold || got.Phase != "no_order" {
					t.Fatal(got)
				}
				return
			}
			p := selectFields(h.payload, "side", "type", "symbol", "time_in_force", "qty", "notional")
			if got.Phase != "bound" || !got.Hold || h.posts != 1 || p.str("type") != "market" || p.str("symbol") != "BTC/USD" || p.str("time_in_force") != "ioc" {
				t.Fatal(got)
			}
			if mode == "buy" && (p.str("notional") != "10.00" || p["qty"] != nil || p.str("side") != "buy") || mode == "sell" && (p.str("qty") != h.managed || p["notional"] != nil || p.str("side") != "sell") {
				t.Fatal("economics")
			}
			if !bytes.Contains(h.state.read("post-outcome"), []byte(`"http_status":200`)) {
				t.Fatal("receipt")
			}
		})
	}
}

func TestMarketRecovery(t *testing.T) {
	op, h, _ := newMarket(t)
	h.lost = true
	if got := invokeMarket(t, op, true); got.Phase != "no_response" || !got.Hold || bytes.Contains(h.state.read("post-outcome"), []byte("http_status")) {
		t.Fatal(got)
	}
	op.daily = nil
	op.market.inventory = nil
	h.now.Boot += int64(25 * time.Hour)
	if sessionEntry([]string{sessionStop}, op, io.Discard) != nil {
		t.Fatal("stop")
	}
	h.missing = true
	invokeMarket(t, op, true)
	h.missing = false
	if !invokeMarket(t, op, false).Hold {
		t.Fatal("early release")
	}
	h.wrongID = true
	invokeMarket(t, op, true)
	if h.posts != 1 || h.lookups != 3 || h.state.absent("conflict") {
		t.Fatal("duplicate")
	}
}

func TestMarketRefusal(t *testing.T) {
	op, h, _ := newMarket(t)
	h.failure = `{"code":42210000,"message":"insufficient balance for fake test-only","extra":1}`
	if got := invokeMarket(t, op, true); !got.Hold || got.Phase != "http_error" {
		t.Fatal(got)
	}
	var o marketOutcome
	if json.Unmarshal(h.state.read("post-outcome"), &o) != nil || o.HTTPStatus != 422 || o.ProviderCode != "42210000" || o.Message != "insufficient balance" || o.RequestID != "req-123" {
		t.Fatal("unsafe or missing diagnostics")
	}
}

func TestMarketFence(t *testing.T) {
	for _, mode := range []string{"account", "origin", "release", "open", "floor", "unsettled", "stop", "expiry", "cutoff", "partial", "wrong-amount", "orphan"} {
		t.Run(mode, func(t *testing.T) {
			op, h, d := newMarket(t)
			switch mode {
			case "account":
				h.wrongAccount = true
			case "origin":
				op.market.run.Route = "https://example.invalid/v2/orders"
			case "release":
				op.release = ""
			case "open":
				h.open = `[{"side":"sell"}]`
			case "floor":
				d.signal.Closes[0] = "99"
				h.managed, h.available = "0.000123456", "0.000330702"
			case "unsettled":
				op.market.inventory = func(context.Context, marketRun) (inventoryLease, error) { return inventoryLease{}, errHold }
			case "partial":
				if h.state.once("intent", []byte("{")) != nil {
					t.Fatal("fixture")
				}
			case "orphan":
				if h.state.once("observation-0002", []byte("{}")) != nil {
					t.Fatal("fixture")
				}
			case "wrong-amount":
				h.wrongQty = true
			case "stop", "expiry", "cutoff":
				op.now = func() instant {
					if !h.state.absent("intent") {
						switch mode {
						case "stop":
							if h.state.once("stop", []byte("stop")) != nil {
								t.Fatal("stop")
							}
						case "expiry":
							h.now.Boot += int64(24 * time.Hour)
						case "cutoff":
							h.now.UTC = d.signal.End.Add(120 * time.Second)
						}
					}
					return h.now
				}
			}
			got := invokeMarket(t, op, true)
			if !got.Hold || mode != "wrong-amount" && h.posts != 0 || mode == "wrong-amount" && (h.posts != 1 || h.state.absent("conflict")) {
				t.Fatal(mode, got)
			}
		})
	}
}

func TestMarketConcurrentAdmission(t *testing.T) {
	op, h, d := newMarket(t)
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	done := make(chan error, 2)
	op.daily = func(context.Context) (dailyInput, error) {
		ready <- struct{}{}
		<-start
		return *d, nil
	}
	for range 2 {
		go func() { done <- sessionEntry([]string{marketCommand}, op, io.Discard) }()
	}
	<-ready
	<-ready
	close(start)
	first, second := <-done, <-done
	if (first == nil) == (second == nil) || h.posts != 1 {
		t.Fatal("duplicate admission", first, second, h.posts)
	}
}

func TestMarketRevisedCashDoesNotRearm(t *testing.T) {
	op, h, d := newMarket(t)
	d.signal.Closes[0] = "100"
	invokeMarket(t, op, false)
	d.signal.Closes[0] = "101"
	invokeMarket(t, op, true)
	if h.posts != 0 {
		t.Fatal("revised signal admitted")
	}
}

func TestMarketSellFloorAfterPreflightFill(t *testing.T) {
	op, h, d := newMarket(t)
	d.signal.Closes[0] = "99"
	h.managed, h.available = "0.000123456", "0.000330703"
	h.afterAccount = func() {
		if !h.reserved {
			t.Fatal("missing exclusive lease")
		}
		h.available = "0.000230703"
	}
	got := invokeMarket(t, op, true)
	if !got.Hold || h.posts != 0 || h.reserved || !h.state.absent("intent") || h.available != "0.000230703" {
		t.Fatal("stale sell reservation")
	}
}

func TestExactOwnerFloorAfterBTCFee(t *testing.T) {
	if ownerBTC != "0.000207247" {
		t.Fatal("changed owner floor")
	}
	if _, err := marketPayload("CASH", "0.000000134", "0.000207381", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := marketPayload("CASH", "0.000000135", "0.000207381", "fixture"); err == nil {
		t.Fatal("sale would consume reserved BTC")
	}
}
