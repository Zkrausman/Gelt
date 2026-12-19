package broker

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDailyBTCNative(t *testing.T) {
	end := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, fault := range []string{"ok", "gap", "overlap", "incomplete", "wrong-feed", "wrong-frame", "wrong-pair", "zero", "cursor", "guard"} {
		t.Run(fault, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: paperFixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				q := r.URL.Query()
				if calls > 2 || r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "data.alpaca.markets" || r.URL.Path != "/v1beta3/crypto/us/bars" || q.Get("timeframe") != "1Day" || q.Get("symbols") != "BTC/USD" || q.Get("start") != end.AddDate(0, 0, -150).Format(time.RFC3339) || q.Get("end") != end.Add(-1).Format(time.RFC3339Nano) || q.Get("limit") != "150" || q.Get("sort") != "asc" || len(r.Header) != 1 || r.Header.Get("Accept") != "application/json" {
					t.Fatal("route")
				}
				if calls == 2 && q.Get("page_token") != "opaque+/" {
					t.Fatal("cursor")
				}
				rows := []string{}
				for j := (calls - 1) * 75; j < calls*75; j++ {
					at := end.AddDate(0, 0, j-150)
					extra := ""
					price := "100.00000000000000001"
					if j == 149 {
						switch fault {
						case "gap":
							continue
						case "overlap":
							at = at.AddDate(0, 0, -1)
						case "incomplete":
							at = end
						case "wrong-feed":
							extra = `,"feed":"other"`
						case "wrong-frame":
							extra = `,"timeframe":"5Min"`
						case "wrong-pair":
							extra = `,"symbol":"ETH/USD"`
						case "zero":
							price = "0"
						}
					}
					rows = append(rows, fmt.Sprintf(`{"t":%q,"c":%s,"unused":null%s}`, at.Format(time.RFC3339), price, extra))
				}
				cursor := "null"
				if calls == 1 || fault == "cursor" {
					cursor = `"opaque+/"`
				}
				body := fmt.Sprintf(`{"bars":{"BTC/USD":[%s]},"next_page_token":%s,"metadata":42}`, strings.Join(rows, ","), cursor)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
			})}
			g := CryptoShadowGuard{Check: func() error {
				if fault == "guard" && calls == 1 {
					return ErrOptionsReadUnavailable
				}
				return nil
			}}
			r := observationReader{client: g.wrap(client), now: func() time.Time { return end.Add(time.Minute) }}
			w, e := r.btcDaily(t.Context(), end, 150)
			if fault == "ok" {
				if e != nil || calls != 2 || len(w.Receipts) != 2 || len(w.Closes) != 150 || w.Closes[149] != "100.00000000000000001" {
					t.Fatal("native", e)
				}
			} else if e == nil || fault == "guard" && calls != 1 {
				t.Fatal("accepted invalid page")
			}
		})
	}
}

func TestHeadlessPairEnvelope(t *testing.T) {
	at := time.Date(2026, 12, 15, 0, 0, 30, 0, time.UTC)
	for _, symbol := range []string{"BTC/USD", "ETH/USD"} {
		body := strings.Replace(barsPage(symbol, barTwo, "null"), "{", `{"metadata":{"future":true},`, 1)
		for _, tc := range []struct {
			name, body string
			valid      bool
		}{
			{"metadata", body, true},
			{"missing token", strings.Replace(body, "next_page_token", "unknown", 1), false},
			{"missing bars", strings.Replace(body, "bars", "other", 1), false},
			{"wrong pair", strings.Replace(body, symbol, "OTHER/USD", 1), false},
			{"bad close", strings.Replace(body, `"c":`, `"c":null,"unused":`, 1), false},
		} {
			t.Run(symbol+"/"+tc.name, func(t *testing.T) {
				r := observationReader{client: &http.Client{Transport: paperFixtureTransport(func(*http.Request) (*http.Response, error) { return marketResponse(tc.body), nil })}, now: func() time.Time { return at }}
				if _, err := r.cryptoBars(t.Context(), symbol, 1); err == nil {
					t.Fatal("legacy envelope changed")
				}
				got, err := r.headlessBars(t.Context(), symbol)
				if (err == nil) != tc.valid || tc.valid && (got.Pair != symbol || len(got.Bars) != 1 || !got.Bars[0].ValidOHLCV()) {
					t.Fatal(err)
				}
			})
		}
	}
}
