package broker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func paperPositionsFixture(t *testing.T, handler http.Handler) (*PaperPositionReader, *atomic.Int32) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewPaperPositionReader(examplePaperOrigin + "/v2/")
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport.(*http.Transport)
	transport.DisableCompression = true
	transport.DisableKeepAlives = true
	calls := &atomic.Int32{}
	reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.URL.Scheme != "https" || req.URL.Host != "paper-api.alpaca.markets" ||
			req.Header.Get("APCA-API-KEY-ID") != syntheticPaperKey || req.Header.Get("APCA-API-SECRET-KEY") != syntheticPaperSecret {
			return nil, errors.New("unexpected outbound destination")
		}
		local := req.Clone(req.Context())
		local.URL.Scheme, local.URL.Host = target.Scheme, target.Host
		local.Host = req.URL.Host
		return transport.RoundTrip(local)
	})
	return reader, calls
}

func TestPaperPositionReaderListsOnlyValidatedPaperPositions(t *testing.T) {
	const body = `[{"symbol":"DEMO270115C00100000","asset_class":"us_option","qty":"-1","side":"short","market_value":"-100.00"}]`
	reader, calls := paperPositionsFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.RequestURI != "/v2/positions" || req.Host != "paper-api.alpaca.markets" ||
			req.Header.Get("Accept") != "application/json" || req.Body == nil {
			t.Error("unexpected paper positions request")
		}
		if raw, err := io.ReadAll(req.Body); err != nil || len(raw) != 0 {
			t.Error("positions GET unexpectedly carried a body")
		}
		paperAccountJSON(w, body)
	}))
	got, err := reader.ListPositions(context.Background(), syntheticPaperKey, syntheticPaperSecret)
	want := []PaperPosition{{Symbol: "DEMO270115C00100000", AssetClass: "us_option", Quantity: -1, Side: "short"}}
	if err != nil || len(got) != len(want) || got[0] != want[0] || calls.Load() != 1 {
		t.Fatalf("position snapshot: got=%+v err=%v calls=%d", got, err, calls.Load())
	}
}

func TestPaperPositionReaderFailsClosedOnUnknownOrIncompleteSnapshots(t *testing.T) {
	for _, body := range []string{
		`null`, `[{"symbol":"DEMO270115C00100000","asset_class":"us_option","qty":"0","side":"short"}]`,
		`[{"symbol":"bad-option","asset_class":"us_option","qty":"1","side":"long"}]`,
		`[{"symbol":"AAPL","asset_class":"us_equity","qty":"1","side":"long","symbol":"MSFT"}]`,
	} {
		t.Run(body, func(t *testing.T) {
			reader, calls := paperPositionsFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { paperAccountJSON(w, body) }))
			if got, err := reader.ListPositions(context.Background(), syntheticPaperKey, syntheticPaperSecret); !errors.Is(err, ErrPaperAccountResponse) || got != nil || calls.Load() != 1 {
				t.Fatalf("malformed positions accepted: got=%+v err=%v calls=%d", got, err, calls.Load())
			}
		})
	}
}
