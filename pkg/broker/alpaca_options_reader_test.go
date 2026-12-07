package broker

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	optionTestRoot     = "AAPL"
	optionTestDate     = "2026-08-21"
	optionTestCall     = "AAPL260821C00200000"
	optionTestPut      = "AAPL260821P00200000"
	optionTestOther    = "AAPL260821C00210000"
	optionTestKey      = "synthetic-options-key"
	optionTestSecret   = "synthetic-options-secret"
	optionTestContract = `{"symbol":"AAPL260821C00200000","root_symbol":"AAPL","underlying_symbol":"AAPL","expiration_date":"2026-08-21","type":"call","status":"active","style":"american","strike_price":"200.000","multiplier":"100","size":"100","tradable":false,"open_interest":"0","open_interest_date":"2026-08-20"}`
)

//go:embed testdata/m7-synthetic-option-snapshot.json.fixture
var optionTestSnapshot string

type optionFixtureStep struct {
	host, path string
	query      url.Values
	status     int
	body       string
}

// Local TLS fixtures see the original host, request method, path and decoded
// query. A private test transport maps only validated named hosts to loopback.
func optionsFixture(t *testing.T, steps []optionFixtureStep) (*OptionsReader, *atomic.Int32) {
	t.Helper()
	var received atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		i := int(received.Add(1)) - 1
		if i >= len(steps) {
			t.Error("unexpected additional fixture request")
			w.WriteHeader(500)
			return
		}
		step := steps[i]
		if req.Method != "GET" || req.Host != step.host || req.URL.Path != step.path || req.URL.Query().Encode() != step.query.Encode() ||
			req.Header.Get("APCA-API-KEY-ID") != optionTestKey || req.Header.Get("APCA-API-SECRET-KEY") != optionTestSecret || req.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected synthetic request shape at step %d", i)
		}
		data, err := io.ReadAll(req.Body)
		if err != nil || len(data) != 0 {
			t.Error("read request body was not empty")
		}
		w.Header().Set("Content-Type", "application/json")
		if step.status == http.StatusTemporaryRedirect {
			w.Header().Set("Location", "https://example.invalid/redirected")
		}
		if step.status == http.StatusFound {
			w.Header().Set("Location", "/v1beta1/options/snapshots/OTHER")
		}
		if step.status != 0 {
			w.WriteHeader(step.status)
		}
		_, _ = io.WriteString(w, step.body)
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport.(*http.Transport)
	transport.DisableCompression = true
	transport.DisableKeepAlives = true
	reader, err := NewOptionsReader(examplePaperOrigin + "/v2/")
	if err != nil {
		t.Fatal(err)
	}
	attempts := &atomic.Int32{}
	reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		attempts.Add(1)
		if req.URL.Scheme != "https" || (req.URL.Host != "paper-api.alpaca.markets" && req.URL.Host != "data.alpaca.markets") || req.Method != "GET" || req.Body != nil {
			return nil, errors.New("unexpected synthetic destination")
		}
		local := req.Clone(req.Context())
		local.URL.Scheme, local.URL.Host = target.Scheme, target.Host
		local.Host = req.URL.Host
		return transport.RoundTrip(local)
	})
	return reader, attempts
}

func contractQuery(cursor string) url.Values {
	q := url.Values{"underlying_symbols": {optionTestRoot}, "root_symbol": {optionTestRoot}, "expiration_date": {optionTestDate}, "status": {"active"}, "limit": {"50"}}
	if cursor != "" {
		q.Set("page_token", cursor)
	}
	return q
}

func chainQuery(feed, cursor string) url.Values {
	q := url.Values{"root_symbol": {optionTestRoot}, "expiration_date": {optionTestDate}, "feed": {feed}, "limit": {"100"}}
	if cursor != "" {
		q.Set("page_token", cursor)
	}
	return q
}

func filteredChainQuery(feed, cursor, min, max, optionType string) url.Values {
	q := chainQuery(feed, cursor)
	if min != "" {
		q.Set("strike_price_gte", min)
	}
	if max != "" {
		q.Set("strike_price_lte", max)
	}
	if optionType != "" {
		q.Set("type", optionType)
	}
	return q
}

func snapshotQuery(feed, cursor string, symbols ...string) url.Values {
	q := url.Values{"symbols": {strings.Join(symbols, ",")}, "feed": {feed}, "limit": {"50"}}
	if cursor != "" {
		q.Set("page_token", cursor)
	}
	return q
}

func chainStep(cursor, body string) optionFixtureStep {
	return optionFixtureStep{"data.alpaca.markets", optionsDataPath + "/" + optionTestRoot, chainQuery("indicative", cursor), 0, body}
}

func chainPage(symbol, record, token string) string {
	return fmt.Sprintf(`{"snapshots":{"%s":%s},"next_page_token":%s}`, symbol, record, token)
}

func assertOptionError(t *testing.T, got OptionsReadReport, err, want error) {
	t.Helper()
	if got != (OptionsReadReport{}) || err != want {
		t.Fatalf("expected sanitized zero report and %v, got %v", want, err)
	}
}

func TestOptionsReaderContractsTwoPages(t *testing.T) {
	var second = strings.ReplaceAll(optionTestContract, optionTestCall, optionTestPut)
	second = strings.Replace(second, `"type":"call"`, `"type":"put"`, 1)
	second = strings.Replace(second, `,"open_interest":"0","open_interest_date":"2026-08-20"`, "", 1)
	cursor := "opaque+/=&value"
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		{"paper-api.alpaca.markets", "/v2/options/contracts", contractQuery(""), 0, `{"option_contracts":[` + second + `],"next_page_token":"` + cursor + `"}`},
		{"paper-api.alpaca.markets", "/v2/options/contracts", contractQuery(cursor), 0, `{"option_contracts":[` + optionTestContract + `],"next_page_token":null}`},
	})
	got, err := reader.ReadContracts(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate)
	if err != nil || got.Pages != 2 || got.Records != 2 || attempts.Load() != 2 {
		t.Fatalf("contracts: %+v, %v", got, err)
	}
	text := got.Text
	for _, want := range []string{"Paper contract metadata", "strike=200.000", "reported-tradable=false", "open-interest=0@2026-08-20", "open-interest=N/A", "close-price=N/A", "not execution authority"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing report text: %s", want)
		}
	}
	if strings.Index(text, optionTestCall) >= strings.Index(text, optionTestPut) || strings.Contains(text, cursor) || strings.Contains(text, optionTestSecret) {
		t.Fatal("contract report sorting or redaction failed")
	}
}

func TestOptionsReaderChainAndMissingObservations(t *testing.T) {
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		chainStep("", chainPage(optionTestPut, `{"latestQuote":null,"greeks":{}}`, `"page-two"`)),
		chainStep("page-two", chainPage(optionTestCall, optionTestSnapshot, "null")),
	})
	got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	if err != nil || got.Pages != 2 || got.Records != 2 || attempts.Load() != 2 {
		t.Fatalf("chain: %+v, %v", got, err)
	}
	for _, want := range []string{"Requested feed: indicative", "delayed trades and modified quotes", "quote bid=0 ask=0.25 bid-size=0 ask-size=2", "2026-08-20T14:03:04.123456789Z", "trade price=0.10 size=1", "IV=0.123456789012345678", "delta=0 gamma=1e-8 theta=-0.125 vega=N/A rho=N/A", "quote=N/A | trade=N/A | IV=N/A"} {
		if !strings.Contains(got.Text, want) {
			t.Fatalf("missing expected chain text: %s", want)
		}
	}
	if strings.Index(got.Text, optionTestCall) >= strings.Index(got.Text, optionTestPut) || strings.Contains(got.Text, optionTestSecret) || strings.Contains(got.Text, "page-two") {
		t.Fatal("chain report ordering or redaction failed")
	}
}

func TestOptionsReaderChainFiltersAreQueriedAndEnforced(t *testing.T) {
	filters := OptionsChainFilters{StrikeMin: "200", StrikeMax: "210", Type: "call", MaxPages: 2}
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		{"data.alpaca.markets", optionsDataPath + "/" + optionTestRoot, filteredChainQuery("indicative", "", "200", "210", "call"), 0, chainPage(optionTestCall, `{}`, `"filtered-page-two"`)},
		{"data.alpaca.markets", optionsDataPath + "/" + optionTestRoot, filteredChainQuery("indicative", "filtered-page-two", "200", "210", "call"), 0, chainPage(optionTestOther, `{}`, "null")},
	})
	got, err := reader.ReadChainFiltered(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative", filters)
	if err != nil || got.Pages != 2 || got.Records != 2 || attempts.Load() != 2 || !strings.Contains(got.Text, optionTestCall) || !strings.Contains(got.Text, optionTestOther) ||
		!strings.Contains(got.Text, "strike-min>=200 strike-max<=210 type=call") {
		t.Fatalf("filtered chain: %+v, %v", got, err)
	}

	// The provider is expected to apply the query filters. An inconsistent page
	// is rejected in full instead of silently rendering a misleading subset.
	for _, symbol := range []string{optionTestPut, "AAPL260821C00211000"} {
		reader, attempts = optionsFixture(t, []optionFixtureStep{{
			"data.alpaca.markets", optionsDataPath + "/" + optionTestRoot,
			filteredChainQuery("indicative", "", "200", "210", "call"), 0,
			chainPage(symbol, `{}`, "null"),
		}})
		got, err = reader.ReadChainFiltered(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative", filters)
		assertOptionError(t, got, err, ErrOptionsReadResponse)
		if attempts.Load() != 1 {
			t.Fatal("inconsistent filtered response attempted fallback")
		}
	}
}

func TestOptionsReaderChainFilterValidationDoesNotRequest(t *testing.T) {
	reader, attempts := optionsFixture(t, nil)
	for _, filters := range []OptionsChainFilters{
		{StrikeMin: "NaN"}, {StrikeMin: "1e2"}, {StrikeMax: "-1"},
		{StrikeMin: "210", StrikeMax: "200"}, {Type: "CALL"},
		{MaxPages: -1}, {MaxPages: optionsChainMaxPages + 1},
	} {
		got, err := reader.ReadChainFiltered(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative", filters)
		assertOptionError(t, got, err, ErrOptionsReadConfig)
	}
	if attempts.Load() != 0 {
		t.Fatal("invalid filters touched transport")
	}
}

func TestOptionsReaderChainDefaultAndMaximumPages(t *testing.T) {
	for _, pageCount := range []int{optionsChainDefaultPages, optionsChainMaxPages} {
		t.Run(fmt.Sprintf("%d-pages", pageCount), func(t *testing.T) {
			steps := make([]optionFixtureStep, 0, pageCount)
			for page := 1; page <= pageCount; page++ {
				cursor := ""
				if page > 1 {
					cursor = fmt.Sprintf("page-%d", page)
				}
				next := "null"
				if page < pageCount {
					next = fmt.Sprintf(`"page-%d"`, page+1)
				}
				symbol := fmt.Sprintf("AAPL260821C%08d", 200000+page)
				steps = append(steps, optionFixtureStep{
					"data.alpaca.markets", optionsDataPath + "/" + optionTestRoot,
					chainQuery("indicative", cursor), 0, chainPage(symbol, `{}`, next),
				})
			}
			reader, attempts := optionsFixture(t, steps)
			filters := OptionsChainFilters{}
			if pageCount != optionsChainDefaultPages {
				filters.MaxPages = pageCount
			}
			got, err := reader.ReadChainFiltered(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative", filters)
			if err != nil || got.Pages != pageCount || got.Records != pageCount || int(attempts.Load()) != pageCount {
				t.Fatalf("page boundary: report=%+v err=%v requests=%d", got, err, attempts.Load())
			}
		})
	}
}

func TestOptionsReaderSelectedSnapshots(t *testing.T) {
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		{"data.alpaca.markets", optionsDataPath, snapshotQuery("opra", "", optionTestPut, optionTestCall), 0, chainPage(optionTestCall, `{}`, "null")},
	})
	got, err := reader.ReadSnapshots(context.Background(), optionTestKey, optionTestSecret, []string{optionTestPut, optionTestCall}, "opra")
	if err != nil || got.Records != 1 || got.MissingSnapshots != 1 || got.Pages != 1 || attempts.Load() != 1 {
		t.Fatalf("snapshots: %+v, %v", got, err)
	}
	if !strings.Contains(got.Text, "Requested feed: opra (entitlement and freshness unverified)") || !strings.Contains(got.Text, optionTestPut+" snapshot=N/A (not returned)") {
		t.Fatal("missing requested snapshot was not reported")
	}
}

func TestOptionsReaderInvalidInputDoesNotRequest(t *testing.T) {
	for _, origin := range []string{"", "http://paper-api.alpaca.markets", "https://api.alpaca.markets", "https://data.alpaca.markets", examplePaperOrigin + ":443"} {
		if r, err := NewOptionsReader(origin); r != nil || err != ErrOptionsReadConfig {
			t.Fatal("unexpected accepted origin")
		}
	}
	reader, attempts := optionsFixture(t, nil)
	ctx := context.Background()
	for _, root := range []string{"", "AAPL/SPY", "aapl", "AAPL?feed=x", "AAPL\n", "ABCD123"} {
		got, err := reader.ReadChain(ctx, optionTestKey, optionTestSecret, root, optionTestDate, "indicative")
		assertOptionError(t, got, err, ErrOptionsReadConfig)
	}
	for _, date := range []string{"", "2026-02-29", "2026-8-1", "1999-08-21", "2026-13-01"} {
		got, err := reader.ReadContracts(ctx, optionTestKey, optionTestSecret, optionTestRoot, date)
		assertOptionError(t, got, err, ErrOptionsReadConfig)
	}
	for _, feed := range []string{"", "OPRA", "all", "indicative&feed=opra"} {
		got, err := reader.ReadChain(ctx, optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, feed)
		assertOptionError(t, got, err, ErrOptionsReadConfig)
	}
	for _, symbols := range [][]string{nil, {optionTestCall, optionTestCall}, {"AAPL260231C00200000"}, {"AAPL260821X00200000"}, {"AAPL260821C00000000"}, {optionTestCall + ",X"}} {
		got, err := reader.ReadSnapshots(ctx, optionTestKey, optionTestSecret, symbols, "indicative")
		assertOptionError(t, got, err, ErrOptionsReadConfig)
	}
	got, err := reader.ReadContracts(ctx, "", optionTestSecret, optionTestRoot, optionTestDate)
	assertOptionError(t, got, err, ErrOptionsReadConfig)
	got, err = reader.ReadContracts(ctx, optionTestKey, "bad\nsecret", optionTestRoot, optionTestDate)
	assertOptionError(t, got, err, ErrOptionsReadConfig)
	got, err = (*OptionsReader)(nil).ReadChain(ctx, optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	assertOptionError(t, got, err, ErrOptionsReadConfig)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	got, err = reader.ReadChain(cancelled, optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	assertOptionError(t, got, err, ErrOptionsReadUnavailable)
	if attempts.Load() != 0 {
		t.Fatal("invalid inputs touched transport")
	}
}

func TestOptionsReaderPaginationFailuresNoPartialReport(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps []optionFixtureStep
		want  error
		pages int
	}{
		{"missing-token", []optionFixtureStep{chainStep("", `{"snapshots":{}}`)}, ErrOptionsReadResponse, 0},
		{"empty-token", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `""`))}, ErrOptionsReadResponse, 0},
		{"credential-echo", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `"`+optionTestSecret+`"`))}, ErrOptionsReadResponse, 0},
		{"long-token", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `"`+strings.Repeat("a", 513)+`"`))}, ErrOptionsReadResponse, 0},
		{"blank-token", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `" a"`))}, ErrOptionsReadResponse, 0},
		{"nonterminal-empty", []optionFixtureStep{chainStep("", `{"snapshots":{},"next_page_token":"more"}`)}, ErrOptionsReadResponse, 0},
		{"repeated-token", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `"p2"`)), chainStep("p2", chainPage(optionTestPut, `{}`, `"p2"`))}, ErrOptionsReadResponse, 0},
		{"duplicate-symbol", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `"p2"`)), chainStep("p2", chainPage(optionTestCall, `{}`, "null"))}, ErrOptionsReadResponse, 0},
		{"cap", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `"p2"`)), chainStep("p2", chainPage(optionTestPut, `{}`, `"p3"`)), chainStep("p3", chainPage(optionTestOther, `{}`, `"p4"`))}, ErrOptionsReadPageLimit, 3},
		{"later-unavailable", []optionFixtureStep{chainStep("", chainPage(optionTestCall, `{}`, `"p2"`)), {"data.alpaca.markets", optionsDataPath + "/" + optionTestRoot, chainQuery("indicative", "p2"), 403, optionTestSecret}}, ErrOptionsReadUnavailable, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, attempts := optionsFixture(t, tc.steps)
			got, err := reader.ReadChainFiltered(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative", OptionsChainFilters{MaxPages: tc.pages})
			assertOptionError(t, got, err, tc.want)
			if int(attempts.Load()) != len(tc.steps) {
				t.Fatalf("unexpected transport attempts: %d", attempts.Load())
			}
		})
	}
	// A null cursor exactly at the local cap is a complete response.
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		chainStep("", chainPage(optionTestCall, `{}`, `"p2"`)),
		chainStep("p2", chainPage(optionTestPut, `{}`, `"p3"`)),
		chainStep("p3", chainPage(optionTestOther, `{}`, "null")),
	})
	got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	if err != nil || got.Pages != 3 || got.Records != 3 || attempts.Load() != 3 {
		t.Fatal("complete cap boundary did not succeed")
	}
}

func TestOptionsReaderInvalidResponses(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"invalid-json", "{" + optionTestSecret},
		{"trailing-json", chainPage(optionTestCall, `{}`, "null") + "{}"},
		{"null-snapshots", `{"snapshots":null,"next_page_token":null}`},
		{"duplicate-key", `{"snapshots":{"` + optionTestCall + `":{},"` + optionTestCall + `":{}},"next_page_token":null}`},
		{"duplicate-nested", chainPage(optionTestCall, `{"greeks":{"delta":1,"d\u0065lta":2}}`, "null")},
		{"unknown-root", chainPage("SPY260821C00200000", `{}`, "null")},
		{"wrong-expiry", chainPage("AAPL260822C00200000", `{}`, "null")},
		{"bad-symbol", chainPage("AAPL260831C00000000", `{}`, "null")},
		{"null-row", chainPage(optionTestCall, "null", "null")},
		{"negative-bid", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, `"bp":0`, `"bp":-1`, 1), "null")},
		{"crossed-quote", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, `"bp":0`, `"bp":1`, 1), "null")},
		{"incomplete-quote", chainPage(optionTestCall, `{"latestQuote":{"bp":0}}`, "null")},
		{"invalid-time", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, "2026-08-20T14:03:00Z", "bad-time", 1), "null")},
		{"fractional-size", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, `"s":1`, `"s":1.5`, 1), "null")},
		{"string-greek", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, `"delta":0`, `"delta":"0"`, 1), "null")},
		{"huge-exponent", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, "1e-8", "1e-999999", 1), "null")},
		{"negative-iv", chainPage(optionTestCall, strings.Replace(optionTestSnapshot, "0.123456789012345678", "-0.1", 1), "null")},
		{"excess-depth", chainPage(optionTestCall, `{"unknown":`+strings.Repeat("[", 20)+"0"+strings.Repeat("]", 20)+"}", "null")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, attempts := optionsFixture(t, []optionFixtureStep{chainStep("", tc.body)})
			got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
			assertOptionError(t, got, err, ErrOptionsReadResponse)
			if attempts.Load() != 1 {
				t.Fatal("invalid response attempted fallback")
			}
		})
	}
	for _, raw := range []string{
		strings.Replace(optionTestContract, `"strike_price":"200.000"`, `"strike_price":"201"`, 1),
		strings.Replace(optionTestContract, `"tradable":false`, `"tradable":"false"`, 1),
		strings.Replace(optionTestContract, `"root_symbol":"AAPL"`, `"root_symbol":"SPY"`, 1),
		strings.Replace(optionTestContract, `"expiration_date":"2026-08-21"`, `"expiration_date":"2026-08-22"`, 1),
		strings.Replace(optionTestContract, `"open_interest":"0"`, `"open_interest":"1.5"`, 1),
		strings.Replace(optionTestContract, `,"open_interest_date":"2026-08-20"`, "", 1),
	} {
		reader, attempts := optionsFixture(t, []optionFixtureStep{{"paper-api.alpaca.markets", "/v2/options/contracts", contractQuery(""), 0, `{"option_contracts":[` + raw + `],"next_page_token":null}`}})
		got, err := reader.ReadContracts(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate)
		assertOptionError(t, got, err, ErrOptionsReadResponse)
		if attempts.Load() != 1 {
			t.Fatal("invalid contract attempted fallback")
		}
	}
}

func TestOptionsReaderEmptyAndPageSize(t *testing.T) {
	reader, attempts := optionsFixture(t, []optionFixtureStep{chainStep("", `{"snapshots":{},"next_page_token":null}`)})
	got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	if err != nil || got.Pages != 1 || got.Records != 0 || !strings.Contains(got.Text, "No records returned; coverage and eligibility are unverified.") || attempts.Load() != 1 {
		t.Fatal("empty result was not truthfully reported")
	}
	var entries []string
	for i := 1; i <= optionsChainPageSize+1; i++ {
		entries = append(entries, fmt.Sprintf(`"AAPL260821C%08d":{}`, i))
	}
	reader, attempts = optionsFixture(t, []optionFixtureStep{chainStep("", `{"snapshots":{`+strings.Join(entries, ",")+`},"next_page_token":null}`)})
	got, err = reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	assertOptionError(t, got, err, ErrOptionsReadResponse)
	if attempts.Load() != 1 {
		t.Fatal("overfull page attempted retry")
	}
}

func TestOptionsReaderHTTPAndBodyFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"forbidden", 403, optionTestSecret, ErrOptionsReadUnavailable},
		{"rate-limited", 429, optionTestSecret, ErrOptionsReadUnavailable},
		{"server-error", 500, optionTestSecret, ErrOptionsReadUnavailable},
		{"redirect-external", 307, optionTestSecret, ErrOptionsReadUnavailable},
		{"redirect-same-host", 302, optionTestSecret, ErrOptionsReadUnavailable},
		{"oversize", 200, strings.Repeat("x", optionsBodyLimit+1), ErrOptionsReadResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step := chainStep("", tc.body)
			step.status = tc.status
			reader, attempts := optionsFixture(t, []optionFixtureStep{step})
			got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
			assertOptionError(t, got, err, tc.want)
			if attempts.Load() != 1 {
				t.Fatal("HTTP failure attempted fallback")
			}
		})
	}
	reader, err := NewOptionsReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, errors.New(optionTestSecret)
	})
	reader.client.Timeout = 20 * time.Millisecond
	got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	assertOptionError(t, got, err, ErrOptionsReadUnavailable)
}

func TestOptionsReaderSnapshotRejectsExtraSymbol(t *testing.T) {
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		{"data.alpaca.markets", optionsDataPath, snapshotQuery("indicative", "", optionTestCall), 0, chainPage(optionTestPut, `{}`, "null")},
	})
	got, err := reader.ReadSnapshots(context.Background(), optionTestKey, optionTestSecret, []string{optionTestCall}, "indicative")
	assertOptionError(t, got, err, ErrOptionsReadResponse)
	if attempts.Load() != 1 {
		t.Fatal("unexpected snapshot fallback")
	}
}

func TestOptionsReaderExactPageAndBodyBoundaries(t *testing.T) {
	var entries []string
	for i := 1; i <= optionsChainPageSize; i++ {
		entries = append(entries, fmt.Sprintf(`"AAPL260821C%08d":{}`, i))
	}
	prefix := `{"snapshots":{` + strings.Join(entries, ",") + `},"next_page_token":null,"padding":"`
	suffix := `"}`
	body := prefix + strings.Repeat("x", optionsBodyLimit-len(prefix)-len(suffix)) + suffix
	reader, attempts := optionsFixture(t, []optionFixtureStep{chainStep("", body)})
	got, err := reader.ReadChain(context.Background(), optionTestKey, optionTestSecret, optionTestRoot, optionTestDate, "indicative")
	if err != nil || got.Records != optionsChainPageSize || got.Pages != 1 || attempts.Load() != 1 {
		t.Fatal("exact local page/body boundary rejected")
	}
}
