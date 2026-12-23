package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

const fakeETFKey = "synthetic-key-only"
const fakeETFSecret = "synthetic-secret-only"

func etfFixture(t *testing.T) (time.Time, []time.Time, []byte) {
	t.Helper()
	now := time.Date(2025, 7, 6, 19, 0, 0, 0, time.UTC)
	dates, err := etfshadow.Sessions(now)
	if err != nil {
		t.Fatal(err)
	}
	bars := map[string][]etfshadow.Bar{}
	for _, s := range etfshadow.Symbols() {
		for i, at := range dates {
			bars[s] = append(bars[s], etfshadow.Bar{At: at, Open: money.Int(101), Close: money.Int(int64(i + 100))})
		}
	}
	raw, err := json.Marshal(map[string]any{"bars": bars, "next_page_token": nil})
	if err != nil {
		t.Fatal(err)
	}
	return now, dates, raw
}

func TestETFCollector(t *testing.T) {
	t.Setenv("APCA_API_KEY_ID", fakeETFKey)
	t.Setenv("APCA_API_SECRET_KEY", fakeETFSecret)
	now, dates, raw := etfFixture(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/v2/stocks/bars" || q.Get("adjustment") != "all" || q.Get("feed") != "iex" || q.Get("timeframe") != "1Day" || q.Get("symbols") != "GLD,QQQ,SMH,TLT,XLE,SPY" || q.Get("start") != "2025-01-02T05:00:00Z" || q.Get("end") != "2025-07-03T04:00:00Z" || r.Header.Get("APCA-API-KEY-ID") != fakeETFKey || r.Header.Get("APCA-API-SECRET-KEY") != fakeETFSecret {
			t.Error("incorrect ETF request")
		}
		w.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(429)
		case 2:
			w.WriteHeader(503)
		default:
			_, _ = w.Write(raw)
		}
	}))
	defer server.Close()
	local, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	rt := collectTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "data.alpaca.markets" || strings.Contains(r.URL.String(), "synthetic") {
			t.Fatal("unsafe destination")
		}
		req := r.Clone(r.Context())
		req.URL.Scheme, req.URL.Host = local.Scheme, local.Host
		return server.Client().Transport.RoundTrip(req)
	})
	dir := collectorScratch(t)
	var out bytes.Buffer
	if err := operatorAt([]string{"-op", "collect-etf-bars", "--out", dir}, &out, rt, now); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || calls.Load() != 3 {
		t.Fatal("publication or retry count")
	}
	path := filepath.Join(dir, files[0].Name())
	info, err := os.Stat(path)
	if err != nil || info.Mode() != 0600 {
		t.Fatal("not private")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(files[0].Name())
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	var snap etfSnapshot
	if err != nil || files[0].Name() != digest+".json" || !strings.Contains(out.String(), digest) || strings.Contains(out.String(), "synthetic") || bytes.Contains(data, []byte("synthetic")) || json.Unmarshal(data, &snap) != nil || len(snap.Books) != 6 || len(snap.Tape.Bars["QQQ"]) != len(dates) || !snap.Tape.Tier3Locked || snap.Tape.Route != etfshadow.Route {
		t.Fatal("invalid snapshot")
	}
}

func TestETFRefusals(t *testing.T) {
	t.Setenv("APCA_API_KEY_ID", fakeETFKey)
	t.Setenv("APCA_API_SECRET_KEY", fakeETFSecret)
	now, dates, raw := etfFixture(t)
	for _, pair := range [][2]string{
		{`"next_page_token":null`, `"next_page_token":"more"`},
		{`"o":101`, `"o":101,"o":102`},
		{`"o":101`, `"o":"101"`},
		{`"o":101`, `"o":-1`},
		{"2025-01-02T05:00:00Z", "2025-01-09T05:00:00Z"},
		{`"SPY":`, `"OTHER":`},
	} {
		if _, err := decodeETF(bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1), dates); err == nil {
			t.Fatal(pair)
		}
	}
	for _, status := range []int{200, 301, 401, 429, 500, 0} {
		dir := collectorScratch(t)
		calls := 0
		rt := collectTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if status == 0 {
				return nil, os.ErrDeadlineExceeded
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://invalid.invalid/"}, "Content-Type": {"application/json"}, "Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader(fakeETFKey + fakeETFSecret))}, nil
		})
		var out bytes.Buffer
		err := operatorAt([]string{"-op", "collect-etf-bars", "--out", dir}, &out, rt, now)
		files, readErr := os.ReadDir(dir)
		want := 1
		if status == 0 {
			want = 3
		}
		if err != errCollection || out.Len() != 0 || readErr != nil || len(files) != 0 || calls != want {
			t.Fatalf("failure handling %d calls %d", status, calls)
		}
	}
}

func TestETFPrivateInputs(t *testing.T) {
	now, _, _ := etfFixture(t)
	t.Setenv("APCA_API_KEY_ID", "")
	t.Setenv("APCA_API_SECRET_KEY", "")
	rt := collectTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected fetch"); return nil, nil })
	dir := collectorScratch(t)
	if collectETF(t.Context(), dir, "", io.Discard, rt, now) == nil {
		t.Fatal("missing credentials")
	}
	t.Setenv("APCA_API_KEY_ID", fakeETFKey)
	t.Setenv("APCA_API_SECRET_KEY", fakeETFSecret)
	if err := os.Chmod(dir, 0600); err != nil {
		t.Fatal(err)
	}
	if collectETF(t.Context(), dir, "", io.Discard, rt, now) == nil {
		t.Fatal("unsafe directory")
	}
}

func TestETFOperatorIsolation(t *testing.T) {
	rt := collectTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })
	dir := collectorScratch(t)
	for _, flags := range [][]string{nil, {"--out", dir, "--base-url", etfOrigin}, {"--out", dir, "--as-of", "2026-01-01"}, {"--out", dir, "--tape", "x"}, {"--out", dir, "--out", dir}, {"--out", dir, "--paper-journal", dir}} {
		if err := operatorWithTransport(append([]string{"-op", "collect-etf-bars"}, flags...), io.Discard, rt); err != errOperator {
			t.Fatalf("accepted invalid flags %v", flags)
		}
	}
}
