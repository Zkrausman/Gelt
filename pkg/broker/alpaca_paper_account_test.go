package broker

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	syntheticPaperKey    = "synthetic-paper-key"
	syntheticPaperSecret = "synthetic-paper-secret"
	examplePaperOrigin   = "https://paper-api.alpaca.markets"
	examplePaperAccount  = `{"id":"11111111-2222-4333-8444-555555555555","status":"ACTIVE","currency":"USD","cash":"100.000000000000000001","equity":"101.25","buying_power":"-0.5","options_approved_level":2,"account_blocked":false,"trading_blocked":true,"account_number":"synthetic-not-returned","unknown":{"value":1}}`
)

type paperFixtureTransport func(*http.Request) (*http.Response, error)

func (f paperFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// This loopback-only transport exists in tests. It checks the actual outgoing
// request before routing it to the TLS fixture. Production does not expose a
// host, TLS-policy or transport override.
func paperReaderFixture(t *testing.T, rawBase string, handler http.Handler) (*PaperAccountReader, *atomic.Int32) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	fixtureTransport := srv.Client().Transport.(*http.Transport)
	fixtureTransport.DisableCompression = true
	fixtureTransport.DisableKeepAlives = true
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewPaperAccountReader(rawBase)
	if err != nil {
		t.Fatal(err)
	}
	attempts := &atomic.Int32{}
	reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		attempts.Add(1)
		if req.URL.String() != examplePaperOrigin+"/v2/account" ||
			req.Method != http.MethodGet || req.Body != nil ||
			req.Header.Get("APCA-API-KEY-ID") != syntheticPaperKey ||
			req.Header.Get("APCA-API-SECRET-KEY") != syntheticPaperSecret ||
			req.Header.Get("Accept") != "application/json" {
			return nil, errors.New("synthetic invalid request")
		}
		local := req.Clone(req.Context())
		local.URL.Scheme, local.URL.Host = target.Scheme, target.Host
		local.Host = req.URL.Host
		return fixtureTransport.RoundTrip(local)
	})
	return reader, attempts
}

func paperAccountJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestPaperAccountReaderFixedGET(t *testing.T) {
	for _, suffix := range []string{"", "/", "/v2", "/v2/"} {
		t.Run("base"+suffix, func(t *testing.T) {
			reader, calls := paperReaderFixture(t, examplePaperOrigin+suffix, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "GET" || req.RequestURI != "/v2/account" || req.Host != "paper-api.alpaca.markets" ||
					req.Header.Get("APCA-API-KEY-ID") != syntheticPaperKey ||
					req.Header.Get("APCA-API-SECRET-KEY") != syntheticPaperSecret ||
					req.Header.Get("Accept") != "application/json" {
					t.Error("TLS fixture received unexpected request")
				}
				body, err := io.ReadAll(req.Body)
				if err != nil || len(body) != 0 {
					t.Error("GET unexpectedly carried a body")
				}
				paperAccountJSON(w, examplePaperAccount)
			}))
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			want := PaperAccountSnapshot{
				ID: "11111111-2222-4333-8444-555555555555", Status: "ACTIVE", Currency: "USD",
				Cash: "100.000000000000000001", Equity: "101.25", BuyingPower: "-0.5",
				OptionsApprovedLevel: 2, AccountBlocked: false, TradingBlocked: true,
			}
			if err != nil || got != want || calls.Load() != 1 {
				t.Fatalf("unexpected synthetic result: %+v, %v; attempts=%d", got, err, calls.Load())
			}
		})
	}
}

func TestPaperAccountReaderConfigurationFailsClosed(t *testing.T) {
	for _, raw := range []string{"", "http://paper-api.alpaca.markets", "https://api.alpaca.markets", examplePaperOrigin + ":443", examplePaperOrigin + "/v2/account", examplePaperOrigin + "?secret=" + syntheticPaperSecret} {
		if reader, err := NewPaperAccountReader(raw); reader != nil || err != ErrPaperAccountConfig {
			t.Fatal("invalid base did not fail closed")
		}
	}
	reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		t.Error("invalid configuration reached fixture")
	}))
	for _, invalid := range []string{"", " ", "a\nb", "a\rb", "a\t", "a b", "é", strings.Repeat("x", 257)} {
		for _, pair := range [][2]string{{invalid, syntheticPaperSecret}, {syntheticPaperKey, invalid}} {
			got, err := reader.ReadAccount(context.Background(), pair[0], pair[1])
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountConfig {
				t.Fatal("invalid credential did not fail closed")
			}
		}
	}
	var nilContext context.Context
	if got, err := reader.ReadAccount(nilContext, syntheticPaperKey, syntheticPaperSecret); got != (PaperAccountSnapshot{}) || err != ErrPaperAccountConfig {
		t.Fatal("nil context did not fail closed")
	}
	if got, err := (*PaperAccountReader)(nil).ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret); got != (PaperAccountSnapshot{}) || err != ErrPaperAccountConfig {
		t.Fatal("nil reader did not fail closed")
	}
	if got, err := (&PaperAccountReader{}).ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret); got != (PaperAccountSnapshot{}) || err != ErrPaperAccountConfig {
		t.Fatal("zero reader did not fail closed")
	}
	if attempts.Load() != 0 {
		t.Fatal("invalid configuration attempted transport")
	}
}

func TestPaperAccountReaderTransportPolicy(t *testing.T) {
	reader, err := NewPaperAccountReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := reader.client.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil || transport.TLSClientConfig == nil ||
		transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.MinVersion < tls.VersionTLS12 ||
		!transport.DisableKeepAlives || !transport.DisableCompression ||
		transport.MaxResponseHeaderBytes != 64*1024 || reader.client.Timeout != 10*time.Second ||
		transport.TLSHandshakeTimeout != 5*time.Second || transport.ResponseHeaderTimeout != 5*time.Second {
		t.Fatal("paper account transport is not bounded and direct")
	}
}

func TestPaperAccountReaderRejectsRedirect(t *testing.T) {
	for _, location := range []string{"/v2/account", "/v2/orders", "https://api.alpaca.markets/v2/account", "https://example.invalid/"} {
		t.Run(location, func(t *testing.T) {
			reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Location", location)
				w.WriteHeader(http.StatusTemporaryRedirect)
				_, _ = io.WriteString(w, syntheticPaperSecret)
			}))
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountUnavailable || attempts.Load() != 1 {
				t.Fatalf("redirect did not stop after initial request: %v, attempts=%d", err, attempts.Load())
			}
		})
	}
}

func TestPaperAccountReaderSanitizedHTTPFailures(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusNoContent} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, syntheticPaperSecret)
			}))
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountUnavailable || attempts.Load() != 1 {
				t.Fatal("HTTP failure did not produce sanitized empty result")
			}
		})
	}
	reader, err := NewPaperAccountReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	reader.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("synthetic transport detail: " + syntheticPaperSecret)
	})
	if got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret); got != (PaperAccountSnapshot{}) || err != ErrPaperAccountUnavailable {
		t.Fatal("transport detail escaped sanitized error")
	}
}

func TestPaperAccountReaderTimeoutAndCancellation(t *testing.T) {
	for _, stage := range []string{"headers", "body"} {
		t.Run(stage, func(t *testing.T) {
			reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if stage == "body" {
					w.Header().Set("Content-Type", "application/json")
					// Keep the declared body incomplete so timeout interrupts a body read, not a clean EOF.
					w.Header().Set("Content-Length", "2")
					w.WriteHeader(http.StatusOK)
					_, _ = io.WriteString(w, "{")
					w.(http.Flusher).Flush()
				}
				select {
				case <-req.Context().Done():
				case <-time.After(3 * time.Second):
				}
			}))
			reader.client.Timeout = 200 * time.Millisecond
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountUnavailable || attempts.Load() != 1 {
				t.Fatalf("timed-out %s did not fail closed: %v", stage, err)
			}
		})
	}
	reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		paperAccountJSON(w, examplePaperAccount)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := reader.ReadAccount(ctx, syntheticPaperKey, syntheticPaperSecret); got != (PaperAccountSnapshot{}) || err != ErrPaperAccountUnavailable || attempts.Load() != 0 {
		t.Fatal("cancelled read did not fail closed before transport")
	}
}

func TestPaperAccountReaderRejectsInvalidResponses(t *testing.T) {
	replace := func(old, next string) string { return strings.Replace(examplePaperAccount, old, next, 1) }
	tests := []struct{ name, body, contentType string }{
		{"wrong-content-type", examplePaperAccount, "text/plain"},
		{"missing-content-type", examplePaperAccount, ""},
		{"invalid-json", "{" + syntheticPaperSecret, "application/json"},
		{"non-object", "[]", "application/json"},
		{"trailing-json", examplePaperAccount + "{}", "application/json"},
		{"invalid-utf8", replace("synthetic-not-returned", "\xff"), "application/json"},
		{"duplicate", replace(`"status":"ACTIVE"`, `"status":"ACTIVE","status":"LIMITED"`), "application/json"},
		{"escaped-duplicate", replace(`"status":"ACTIVE"`, `"status":"ACTIVE","st\u0061tus":"LIMITED"`), "application/json"},
		{"missing-id", replace(`"id":"11111111-2222-4333-8444-555555555555",`, ""), "application/json"},
		{"null-id", replace(`"11111111-2222-4333-8444-555555555555"`, "null"), "application/json"},
		{"bad-id", replace("11111111-2222-4333-8444-555555555555", syntheticPaperSecret), "application/json"},
		{"zero-id", replace("11111111-2222-4333-8444-555555555555", "00000000-0000-0000-0000-000000000000"), "application/json"},
		{"unknown-status", replace("ACTIVE", syntheticPaperSecret), "application/json"},
		{"wrong-currency", replace("USD", "EUR"), "application/json"},
		{"missing-cash", replace(`"cash":"100.000000000000000001",`, ""), "application/json"},
		{"null-cash", replace(`"100.000000000000000001"`, "null"), "application/json"},
		{"numeric-cash", replace(`"100.000000000000000001"`, "100"), "application/json"},
		{"exponent", replace("101.25", "1e2"), "application/json"},
		{"long-money", replace("101.25", strings.Repeat("9", 49)), "application/json"},
		{"whitespace-money", replace("101.25", " 101.25"), "application/json"},
		{"non-finite-money", replace("101.25", "NaN"), "application/json"},
		{"null-flag", replace(`"trading_blocked":true`, `"trading_blocked":null`), "application/json"},
		{"string-flag", replace(`"account_blocked":false`, `"account_blocked":"false"`), "application/json"},
		{"missing-flag", replace(`"account_blocked":false,`, ""), "application/json"},
		{"missing-options-level", replace(`"options_approved_level":2,`, ""), "application/json"},
		{"null-options-level", replace(`"options_approved_level":2`, `"options_approved_level":null`), "application/json"},
		{"string-options-level", replace(`"options_approved_level":2`, `"options_approved_level":"2"`), "application/json"},
		{"fractional-options-level", replace(`"options_approved_level":2`, `"options_approved_level":2.5`), "application/json"},
		{"out-of-range-options-level", replace(`"options_approved_level":2`, `"options_approved_level":4`), "application/json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if tc.contentType == "" {
					w.Header()["Content-Type"] = nil
				} else {
					w.Header().Set("Content-Type", tc.contentType)
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountResponse || attempts.Load() != 1 {
				t.Fatalf("invalid response did not produce empty sanitized result: %v", err)
			}
		})
	}
}

func TestPaperAccountReaderResponseSizeLimit(t *testing.T) {
	for _, streamed := range []bool{false, true} {
		t.Run(fmt.Sprintf("streamed=%t", streamed), func(t *testing.T) {
			reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if streamed {
					w.(http.Flusher).Flush()
				} else {
					w.Header().Set("Content-Length", fmt.Sprint(paperAccountBodyLimit+1))
				}
				_, _ = io.WriteString(w, strings.Repeat("x", paperAccountBodyLimit+1))
			}))
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountResponse || attempts.Load() != 1 {
				t.Fatalf("oversized response did not fail closed: %v", err)
			}
		})
	}
}

func TestPaperAccountReaderRejectsAmbiguousResponseHeaders(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(http.Header)
	}{
		{"duplicate-content-type", func(h http.Header) { h.Add("Content-Type", "text/plain") }},
		{"unexpected-content-encoding", func(h http.Header) { h.Set("Content-Encoding", "gzip") }},
		{"duplicate-content-encoding", func(h http.Header) { h.Add("Content-Encoding", "identity"); h.Add("Content-Encoding", "identity") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				tc.edit(w.Header())
				_, _ = io.WriteString(w, examplePaperAccount)
			}))
			got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
			if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountResponse || attempts.Load() != 1 {
				t.Fatal("ambiguous response framing did not fail closed")
			}
		})
	}
}

func TestPaperAccountReaderTLSVerification(t *testing.T) {
	var received atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		received.Add(1)
		paperAccountJSON(w, examplePaperAccount)
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewPaperAccountReader(examplePaperOrigin)
	if err != nil {
		t.Fatal(err)
	}
	// Test-only socket routing; leave the original HTTPS URL and TLS
	// verification unchanged. The fixture certificate is not valid for it.
	transport := reader.client.Transport.(*http.Transport)
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "paper-api.alpaca.markets:443" {
			return nil, errors.New("unexpected test address")
		}
		return (&net.Dialer{}).DialContext(ctx, network, target.Host)
	}
	got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
	if got != (PaperAccountSnapshot{}) || err != ErrPaperAccountUnavailable || received.Load() != 0 {
		t.Fatal("untrusted TLS peer received account request or error was not sanitized")
	}
}

func TestPaperAccountReaderExactBodyBoundary(t *testing.T) {
	prefix := strings.TrimSuffix(examplePaperAccount, "}") + `,"padding":"`
	suffix := `"}`
	body := prefix + strings.Repeat("x", paperAccountBodyLimit-len(prefix)-len(suffix)) + suffix
	reader, attempts := paperReaderFixture(t, examplePaperOrigin, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Encoding", "identity")
		_, _ = io.WriteString(w, body)
	}))
	got, err := reader.ReadAccount(context.Background(), syntheticPaperKey, syntheticPaperSecret)
	if err != nil || got.ID != "11111111-2222-4333-8444-555555555555" || attempts.Load() != 1 {
		t.Fatalf("valid exact-size response was not accepted: %v", err)
	}
}
