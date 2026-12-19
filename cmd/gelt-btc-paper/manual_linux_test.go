//go:build gelt_btc_paper

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type manualFake struct {
	t                         *testing.T
	s                         store
	available, status, filled string
	posts, lookups            int
	last                      manualOrder
	lost, missing             bool
}

func (f *manualFake) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.Host != "paper-api.alpaca.markets" || r.URL.Host != r.Host || r.Header.Get("APCA-API-KEY-ID") != "synthetic" || r.GetBody != nil {
		f.t.Error("unexpected route")
	}
	code := 200
	var body string
	switch r.Method + " " + r.URL.Path {
	case "GET /v2/positions":
		body = fmt.Sprintf(`[{"symbol":"BTCUSD","qty":"0.0001","qty_available":%q,"current_price":"50000","side":"long","extra":0}]`, f.available)
	case "POST /v2/orders":
		f.posts++
		b, _ := io.ReadAll(r.Body)
		if json.Unmarshal(b, &f.last) != nil || string(f.s.read("pending")) != string(b) || !strings.HasPrefix(f.last.Client, "manual-") || string(b) != fmt.Sprintf(`{"symbol":"BTC/USD","side":%q,"notional":"1.00","type":"market","time_in_force":"ioc","client_order_id":%q}`, f.last.Side, f.last.Client) {
			f.t.Error("wire or reservation")
		}
		if f.lost {
			return nil, context.DeadlineExceeded
		}
	case "GET /v2/orders:by_client_order_id":
		f.lookups++
		if r.URL.Query().Get("client_order_id") != f.last.Client {
			f.t.Error("replacement")
		}
		if f.missing {
			code = 404
		}
	default:
		f.t.Error("unexpected request")
	}
	if body == "" {
		body = fmt.Sprintf(`{"id":%q,"symbol":"BTC/USD","client_order_id":%q,"side":%q,"type":"market","time_in_force":"ioc","status":%q,"filled_qty":%q,"extra":"private"}`, orderID, f.last.Client, f.last.Side, f.status, f.filled)
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
}

func manualFixture(t *testing.T) (*manual, *manualFake) {
	t.Helper()
	s, err := openPrivateDir(filepath.Join(t.TempDir(), "manual"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.dir.Close() })
	f := &manualFake{t: t, s: s, available: "0.00002", status: "accepted", filled: "0"}
	return newManual(paperAPI{"synthetic", "fixture", f}, s), f
}

func manualRequest(m *manual, path string) *http.Request {
	method := "POST"
	if path == "state" {
		method = "GET"
	}
	r := httptest.NewRequest(method, "/"+path, nil)
	r.Host = m.host
	r.Header.Set("Origin", "http://"+m.host)
	r.Header.Set("X-Gelt-Token", m.csrf)
	r.Header.Set("X-Gelt-Click", m.nonce)
	return r
}

func manualSend(t *testing.T, m *manual, r *http.Request, code int) manualView {
	t.Helper()
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	var v manualView
	if w.Code != code || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "manual-") || code == 200 && json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatal("response", w.Code)
	}
	return v
}

func TestManualPositionAndClick(t *testing.T) {
	for _, tc := range []struct {
		qty string
		can bool
	}{{"0.000019999", false}, {"0.000020", true}, {"0.000021", true}, {"", false}, {"0.0002", false}} {
		m, f := manualFixture(t)
		if !manualSend(t, m, manualRequest(m, "state"), 200).CanSell {
			t.Fatal("initial")
		}
		f.available = tc.qty
		click := manualRequest(m, "sell")
		v := manualSend(t, m, click, 200)
		if (f.posts == 1) != tc.can || v.Pending != tc.can || tc.can && (v.Status != "Accepted" || f.last.Side != "sell") {
			t.Fatal("threshold")
		}
		m.last = time.Time{}
		manualSend(t, m, click, 403)
	}
}

func TestManualRestart(t *testing.T) {
	m, f := manualFixture(t)
	f.lost = true
	click := manualRequest(m, "buy")
	v := manualSend(t, m, click, 200)
	if !v.Pending || v.CanBuy || v.Status != "Unconfirmed" || f.last.Side != "buy" {
		t.Fatal("lost")
	}
	s, err := openPrivateDir(m.state.dir.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.dir.Close() }()
	cold := newManual(m.api, s)
	manualSend(t, cold, click, 403)
	f.missing = true
	if !manualSend(t, cold, manualRequest(cold, "buy"), 200).Pending {
		t.Fatal("404")
	}
	f.missing = false
	f.status, f.filled = "filled", "0.00002"
	got := manualSend(t, cold, manualRequest(cold, "state"), 200)
	if got.Pending || got.Status != "Filled" || got.Filled != "0.00002" || f.posts != 1 || f.lookups != 2 {
		t.Fatal("recovery")
	}
}
func TestManualGate(t *testing.T) {
	m, f := manualFixture(t)
	for _, key := range []string{"Origin", "X-Gelt-Token", "X-Gelt-Click", "Host"} {
		r := manualRequest(m, "buy")
		if key == "Host" {
			r.Host = "localhost"
		} else {
			r.Header.Set(key, "wrong")
		}
		manualSend(t, m, r, 403)
	}
	if f.posts != 0 {
		t.Fatal("unauthorized")
	}
}
func TestManualFile(t *testing.T) {
	for _, extra := range []string{"", "OTHER=bad\n", "APCA_API_KEY_ID=duplicate\n"} {
		f, err := os.CreateTemp(t.TempDir(), "fixture")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString("APCA_API_KEY_ID=test\nAPCA_API_SECRET_KEY=fixture\n" + extra); err != nil {
			t.Fatal(err)
		}
		if _, err = f.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		_, err = manualAPI(f)
		if (err == nil) != (extra == "") {
			t.Fatal("allowlist")
		}
		if f.Chmod(0644) != nil {
			t.Fatal("mode")
		}
		if _, err = manualAPI(f); err == nil {
			t.Fatal("permissions")
		}
		_ = f.Close()
	}
}

type manualReject struct {
	*manualFake
	code int
	body string
}

func (x manualReject) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := x.manualFake.RoundTrip(r)
	if err == nil && r.Method == "POST" {
		res.StatusCode = x.code
		if x.body != "" {
			_ = res.Body.Close()
			res.Body = io.NopCloser(strings.NewReader(x.body))
			res.ContentLength = int64(len(x.body))
		}
	}
	return res, err
}

func TestManualRejectAndPartial(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"accepted-shaped", 422, ""},
		{"duplicate", 422, `{"code":42210000,"message":"client_order_id must be unique","extra":"private"}`},
		{"forbidden", 403, `{"code":40310000,"extra":"private"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := manualFixture(t)
			m.api.rt = manualReject{f, tc.code, tc.body}
			click := manualRequest(m, "buy")
			v := manualSend(t, m, click, 200)
			if !v.Pending || v.CanBuy || v.CanSell || v.Status != fmt.Sprintf("Unconfirmed · HTTP %d", tc.code) || f.posts != 1 {
				t.Fatal("ambiguous response")
			}
			m.last = time.Time{}
			manualSend(t, m, click, 403)
			cold := newManual(m.api, m.state)
			f.missing = true
			v = manualSend(t, cold, manualRequest(cold, "sell"), 200)
			if !v.Pending || v.CanSell || f.posts != 1 || f.lookups != 1 {
				t.Fatal("missing original")
			}
			f.missing = false
			f.status, f.filled = "partially_filled", "0.00001"
			v = manualSend(t, cold, manualRequest(cold, "state"), 200)
			if !v.Pending || v.CanSell || v.Filled != f.filled || v.Status != "Partially filled" || f.posts != 1 {
				t.Fatal("partial")
			}
			f.status = "canceled"
			v = manualSend(t, cold, manualRequest(cold, "state"), 200)
			if v.Pending || !v.CanBuy || !v.CanSell || v.Status != "Canceled" || f.posts != 1 || f.lookups != 3 {
				t.Fatal("terminal")
			}
		})
	}
}
