package broker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func marketClock(t *testing.T, times ...time.Time) func() time.Time {
	t.Helper()
	return func() time.Time {
		t.Helper()
		if len(times) == 0 {
			t.Fatal("unexpected clock sample")
		}
		next := times[0]
		times = times[1:]
		return next
	}
}

func TestMarketChainReceipts(t *testing.T) {
	start := time.Date(2026, 8, 20, 14, 0, 0, 0, time.UTC)
	cursor := "opaque+/=&value"
	step := func(token, body string) optionFixtureStep {
		s := chainStep(token, body)
		s.query.Set("limit", "1000")
		return s
	}
	first := `{"root_symbol":"AAPL","underlying_symbol":"AAPL","type":"put","expiration_date":"2026-08-21","strike_price":"200.000",
		"latestQuote":{"t":"2026-08-20T10:00:00.000000001-04:00","bp":1.230,"ap":1.26,"strike_price":2e2},
		"latestTrade":{"t":"2026-08-20T13:45:00Z","p":10,"type":"put"}}`
	reader, calls := optionsFixture(t, []optionFixtureStep{
		step("", chainPage(optionTestPut, first, `"`+cursor+`"`)),
		step(cursor, chainPage(optionTestCall, `{"latestQuote":null}`, "null")),
	})
	clock := marketClock(t, start, start.Add(time.Millisecond), start.Add(2*time.Millisecond), start.Add(3*time.Millisecond))
	got, err := reader.readIndicativeChain(t.Context(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, []string{optionTestPut, optionTestCall, optionTestOther}, clock)
	if err != nil || calls.Load() != 2 || len(got.Rows) != 2 || got.Feed != "indicative" || !got.Started.Equal(start) || !got.AsOf.Equal(start.Add(3*time.Millisecond)) ||
		!reflect.DeepEqual(got.Receipts, []time.Time{start.Add(time.Millisecond), start.Add(2 * time.Millisecond)}) {
		t.Fatalf("unexpected page result: %v %+v", err, got)
	}
	p := got.Rows[optionTestPut]
	if p.Symbol != optionTestPut || !p.QuotePresent || p.Page != 1 || p.Bid != "1.230" || p.Ask != "1.26" ||
		!p.QuoteAt.Equal(start.Add(time.Nanosecond)) || !p.TradeAt.Equal(start.Add(-15*time.Minute)) {
		t.Fatalf("quote changed: %+v", p)
	}
	if q := got.Rows[optionTestCall]; q.Symbol != optionTestCall || q.Page != 2 || q.QuotePresent {
		t.Fatalf("absent quote was lost: %+v", q)
	}
	if _, exists := got.Rows[optionTestOther]; exists {
		t.Fatal("missing symbol was fabricated")
	}
}

func TestMarketChainRejectsInvalidSelectionBeforeRequest(t *testing.T) {
	r, calls := optionsFixture(t, nil)
	for _, symbols := range [][]string{nil, {"SPY260821C00200000"}, {"AAPL260814C00200000"}, {"AAPL260821X00200000"}, {"AAPL260821C00000000"}} {
		if _, err := r.ReadIndicativeChain(t.Context(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, symbols); err != ErrOptionsReadConfig {
			t.Fatalf("invalid selection admitted: %v", err)
		}
	}
	r.paperOrigin = "https://api.alpaca.markets"
	if _, err := r.ReadIndicativeChain(t.Context(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, []string{optionTestPut}); err != ErrOptionsReadConfig || calls.Load() != 0 {
		t.Fatalf("invalid paper origin reached transport: %v", err)
	}
}

func TestMarketChainNoPartialEvidence(t *testing.T) {
	first := chainPage(optionTestPut, `{}`, `"next"`)
	next := func(row string) string { return chainPage(optionTestCall, row, "null") }
	for _, tc := range []struct {
		name, second string
		status       int
		want         error
	}{
		{"missing terminal token", `{"snapshots":{}}`, 200, ErrOptionsReadResponse},
		{"duplicate across pages", chainPage(optionTestPut, `{}`, "null"), 200, ErrOptionsReadResponse},
		{"wrong root", chainPage("SPY260821C00200000", `{}`, "null"), 200, ErrOptionsReadResponse},
		{"wrong expiry", chainPage("AAPL260828C00200000", `{}`, "null"), 200, ErrOptionsReadResponse},
		{"duplicate object key", next(`{"latestQuote":null,"latestQuote":null}`), 200, ErrOptionsReadResponse},
		{"subnanosecond", next(`{"latestQuote":{"t":"2026-08-20T14:00:00.0000000001Z","bp":1,"ap":2}}`), 200, ErrOptionsReadResponse},
		{"ambiguous offset", next(`{"latestTrade":{"t":"2026-08-20T14:00:00+24:00"}}`), 200, ErrOptionsReadResponse},
		{"leaked cursor", chainPage(optionTestCall, `{}`, `"`+optionTestSecret+`"`), 200, ErrOptionsReadResponse},
		{"repeated cursor", chainPage(optionTestCall, `{}`, `"next"`), 200, ErrOptionsReadResponse},
		{"empty continuation", `{"snapshots":{},"next_page_token":"more"}`, 200, ErrOptionsReadResponse},
		{"wrong feed", next(`{"feed":"opra"}`), 200, ErrOptionsReadResponse},
		{"inner symbol mismatch", next(`{"symbol":"AAPL260821P00200000"}`), 200, ErrOptionsReadResponse},
		{"event symbol mismatch", next(`{"latestQuote":{"S":"AAPL260821P00200000","t":"2026-08-20T14:00:00Z","bp":1,"ap":2}}`), 200, ErrOptionsReadResponse},
		{"contract right", next(`{"type":"put","latestQuote":{"t":"2026-08-20T14:00:00Z","bp":1,"ap":2}}`), 200, ErrOptionsReadResponse},
		{"contract underlying", next(`{"underlying_symbol":"SPY"}`), 200, ErrOptionsReadResponse},
		{"contract root", next(`{"root_symbol":"AAPL1"}`), 200, ErrOptionsReadResponse},
		{"contract expiration", next(`{"expiration_date":"2026-08-28"}`), 200, ErrOptionsReadResponse},
		{"contract strike", next(`{"strike_price":"200.0000000000000001"}`), 200, ErrOptionsReadResponse},
		{"contract strike null", next(`{"strike_price":null}`), 200, ErrOptionsReadResponse},
		{"quote strike", next(`{"latestQuote":{"strike_price":199.99999999999999999,"t":"2026-08-20T14:00:00Z","bp":1,"ap":2}}`), 200, ErrOptionsReadResponse},
		{"trade right", next(`{"latestTrade":{"type":"put","t":"2026-08-20T13:45:00Z"}}`), 200, ErrOptionsReadResponse},
		{"redirect", "", 307, ErrOptionsReadUnavailable},
		{"unauthorized", "", 401, ErrMarketAuthentication},
		{"forbidden", "", 403, ErrMarketForbidden},
		{"rate limited", "", 429, ErrMarketThrottled},
		{"server error", "", 503, ErrOptionsReadUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []optionFixtureStep{chainStep("", first), chainStep("next", tc.second)}
			for i := range steps {
				steps[i].query.Set("limit", "1000")
			}
			steps[1].status = tc.status
			r, calls := optionsFixture(t, steps)
			got, err := r.ReadIndicativeChain(t.Context(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, []string{optionTestPut, optionTestCall})
			if !errors.Is(err, tc.want) || calls.Load() != 2 || !reflect.DeepEqual(got, IndicativeChain{}) {
				t.Fatalf("partial or unbound result, error=%v calls=%d rows=%d", err, calls.Load(), len(got.Rows))
			}
		})
	}
}

func marketResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}

const (
	barOne = `{"t":"2026-12-14T23:50:00Z","o":100,"h":103,"l":99,"c":101.000,"v":0}`
	barTwo = `{"t":"2026-12-14T23:55:00Z","o":101,"h":103,"l":99,"c":102,"v":1.25}`
)

func barsPage(pair, rows, cursor string) string {
	return fmt.Sprintf(`{"bars":{%q:[%s]},"next_page_token":%s}`, pair, rows, cursor)
}

func TestMarketCryptoKeylessFiveMinutePages(t *testing.T) {
	start := time.Date(2026, 12, 15, 0, 0, 1, 0, time.UTC)
	for _, pair := range []string{"BTC/USD", "ETH/USD"} {
		t.Run(pair, func(t *testing.T) {
			ctx := t.Context()
			calls := 0
			client := newAlpacaReadOnlyHTTPClient()
			client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				query := url.Values{"symbols": {pair}, "timeframe": {"5Min"}, "limit": {"2"}, "sort": {"asc"}, "start": {"2026-12-14T23:50:00Z"}, "end": {"2026-12-14T23:59:59.999999999Z"}}
				if calls == 2 {
					query.Set("page_token", "p/=?&")
				}
				if calls > 2 || req.URL.String() != "https://data.alpaca.markets/v1beta3/crypto/us/bars?"+query.Encode() ||
					req.Method != "GET" || req.Body != nil || len(req.Header) != 1 || req.Header.Get("Accept") != "application/json" {
					t.Fatal("crypto destination, query or credential isolation failed")
				}
				if calls == 1 {
					return marketResponse(barsPage(pair, barOne, `"p/=?&"`)), nil
				}
				return marketResponse(barsPage(pair, barTwo, "null")), nil
			})
			reader := observationReader{client: client, now: marketClock(t, start, start.Add(time.Second), start.Add(2*time.Second), start.Add(3*time.Second))}
			got, err := reader.cryptoBars(ctx, pair, 2)
			if err != nil || calls != 2 || len(got.Bars) != 2 || got.Pair != pair || got.Bars[0].Page != 1 || got.Bars[1].Page != 2 ||
				got.Bars[0].Close != "101.000" || got.Bars[0].Volume != "0" || !got.Bars[0].ValidOHLCV() || !got.Bars[1].ValidOHLCV() ||
				!got.Receipts[0].Equal(start.Add(time.Second)) || !got.Receipts[1].Equal(start.Add(2*time.Second)) || !got.AsOf.Equal(start.Add(3*time.Second)) {
				t.Fatalf("unexpected bars: %v %+v", err, got)
			}
		})
	}
}

func TestMarketBarsRejectPartialOrAmbiguousResponse(t *testing.T) {
	start := time.Date(2026, 12, 15, 0, 0, 1, 0, time.UTC)
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"other asset", barsPage("ETH/USD", barTwo, "null"), ErrOptionsReadResponse},
		{"two pairs", `{"bars":{"BTC/USD":[],"ETH/USD":[]},"next_page_token":null}`, ErrOptionsReadResponse},
		{"missing volume", barsPage("BTC/USD", strings.Replace(barTwo, `,"v":1.25`, "", 1), "null"), ErrOptionsReadResponse},
		{"number string", barsPage("BTC/USD", strings.Replace(barTwo, `"h":103`, `"h":"103"`, 1), "null"), ErrOptionsReadResponse},
		{"ambiguous keys", barsPage("BTC/USD", strings.Replace(barTwo, `"h":103`, `"h":103,"h":105`, 1), "null"), ErrOptionsReadResponse},
		{"wrong embedded pair", barsPage("BTC/USD", strings.Replace(barTwo, `"o":101`, `"o":101,"S":"ETH/USD"`, 1), "null"), ErrOptionsReadResponse},
		{"wrong location", barsPage("BTC/USD", strings.Replace(barTwo, `"o":101`, `"o":101,"loc":"eu-1"`, 1), "null"), ErrOptionsReadResponse},
		{"wrong interval", barsPage("BTC/USD", strings.Replace(barTwo, `"o":101`, `"o":101,"timeframe":"1Min"`, 1), "null"), ErrOptionsReadResponse},
		{"repeated cursor", barsPage("BTC/USD", barTwo, `"cursor"`), ErrOptionsReadResponse},
		{"too many bars", barsPage("BTC/USD", barTwo+","+barTwo, "null"), ErrOptionsReadResponse},
		{"unexpected envelope", `{"bars":{"BTC/USD":[]},"next_page_token":null,"error":"partial"}`, ErrOptionsReadResponse},
		{"body limit", strings.Repeat(" ", optionsBodyLimit+1), ErrOptionsReadResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			reader := observationReader{client: newAlpacaReadOnlyHTTPClient(), now: func() time.Time { return start }}
			reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return marketResponse(barsPage("BTC/USD", barOne, `"cursor"`)), nil
				}
				return marketResponse(tc.body), nil
			})
			got, err := reader.cryptoBars(t.Context(), "BTC/USD", 2)
			if !errors.Is(err, tc.want) || calls != 2 || !reflect.DeepEqual(got, CryptoWindow{}) {
				t.Fatalf("unexpected result: error=%v calls=%d bars=%d", err, calls, len(got.Bars))
			}
		})
	}
}

func TestMarketPagesCancellationAndBound(t *testing.T) {
	at := time.Date(2026, 12, 15, 0, 0, 1, 0, time.UTC)
	for _, mode := range []string{"cancel", "over-cap", "clock-reversal", "final-reversal", "deadline", "bad-scope"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			reader := observationReader{client: newAlpacaReadOnlyHTTPClient(), now: func() time.Time { return at }}
			reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if mode == "cancel" {
					cancel()
				}
				token := "null"
				if mode == "over-cap" {
					token = fmt.Sprintf(`"cursor%d"`, calls)
				}
				return marketResponse(barsPage("BTC/USD", barOne, token)), nil
			})
			want, callsWant := ErrOptionsReadResponse, 1
			switch mode {
			case "bad-scope":
				reader.key = optionTestKey
				want, callsWant = ErrOptionsReadConfig, 0
			case "over-cap":
				want, callsWant = ErrOptionsReadPageLimit, 3
			case "cancel":
				want = ErrOptionsReadUnavailable
			case "clock-reversal":
				reader.now = marketClock(t, at, at.Add(-time.Nanosecond))
			case "final-reversal":
				reader.now = marketClock(t, at, at.Add(time.Millisecond), at)
			case "deadline":
				reader.now = marketClock(t, at, at, at.Add(20*time.Second+time.Nanosecond))
			}
			got, err := reader.cryptoBars(ctx, "BTC/USD", 4)
			if err != want || calls != callsWant || !reflect.DeepEqual(got, CryptoWindow{}) {
				t.Fatalf("unexpected calls or result: %d %v", calls, err)
			}
		})
	}
}

type marketTestBody struct {
	io.Reader
	close func() error
}

func (b marketTestBody) Close() error { return b.close() }

func TestMarketReceiptAtBodyCompletion(t *testing.T) {
	for _, closeFails := range []bool{false, true} {
		start := time.Date(2026, 12, 15, 0, 0, 1, 0, time.UTC)
		now := start
		reader := observationReader{client: newAlpacaReadOnlyHTTPClient(), now: func() time.Time { return now }}
		reader.client.Transport = paperFixtureTransport(func(*http.Request) (*http.Response, error) {
			body := barsPage("BTC/USD", barTwo, "null")
			resp := marketResponse(body)
			resp.Body = marketTestBody{Reader: io.MultiReader(strings.NewReader(body), marketEOF(func() { now = start.Add(time.Second) })), close: func() error {
				now = start.Add(2 * time.Second)
				if closeFails {
					return errors.New("synthetic close failure")
				}
				return nil
			}}
			return resp, nil
		})
		got, err := reader.cryptoBars(t.Context(), "BTC/USD", 1)
		if closeFails {
			if err != ErrOptionsReadUnavailable || !reflect.DeepEqual(got, CryptoWindow{}) {
				t.Fatalf("close failure escaped: %v", err)
			}
		} else if err != nil || !got.Receipts[0].Equal(start.Add(time.Second)) || !got.AsOf.Equal(start.Add(2*time.Second)) {
			t.Fatalf("receipt was sampled before EOF or after Close: %v %+v", err, got.MarketRead)
		}
	}
}

type marketEOF func()

func (f marketEOF) Read([]byte) (int, error) {
	f()
	return 0, io.EOF
}
