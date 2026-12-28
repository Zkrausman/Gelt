package main

import (
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func synthetic() (credentials, error) { return credentials{"fakeKey808", "fakeSecret808"}, nil }

func TestFence(t *testing.T) {
	tr := fixedTLS()
	if tr.TLSClientConfig.MinVersion < tls.VersionTLS12 || tr.TLSClientConfig.InsecureSkipVerify || tr.Proxy != nil {
		t.Fatal("unsafe TLS defaults")
	}
	f := fence{roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("escaped fence")
		return nil, nil
	}), synthetic}
	for _, target := range []string{"http://paper-api.alpaca.markets/v2/account", "https://example.org/v2/account",
		"https://x@paper-api.alpaca.markets/v2/account", paperOrigin + ":443/v2/account", paperV2 + "account#fragment",
		paperV2 + "%61ccount", paperV2 + "orders", paperV2 + "orders?status=open&limit=5", paperV2 + "positions?"} {
		r, err := http.NewRequestWithContext(t.Context(), "GET", target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.RoundTrip(r); err == nil {
			t.Fatal(target)
		}
	}
	r, _ := http.NewRequestWithContext(t.Context(), "GET", paperV2+"account", nil)
	for _, r.Method = range []string{"POST", "PUT", "PATCH", "DELETE", "HEAD", ""} {
		if _, err := f.RoundTrip(r); err == nil {
			t.Fatal("method")
		}
	}
	r.Method, r.Host = "GET", "example.org"
	if _, err := f.RoundTrip(r); err == nil {
		t.Fatal("host override")
	}
	r.Host = r.URL.Host
	for _, c := range []credentials{{}, {"x", ""}, {"", "x"}, {"x", " "}, {"x", "bad\nheader"}} {
		f.authorize = func() (credentials, error) { return c, nil }
		if _, err := f.RoundTrip(r); err == nil {
			t.Fatal("credentials")
		}
	}
}

func TestReadFailures(t *testing.T) {
	for _, code := range []int{0, 200, 301, 302, 303, 307, 308, 403, 422, 429, 503} {
		calls := 0
		f := fence{roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if code == 0 {
				return nil, errors.New("fakeSecret808")
			}
			resp := response(code, "fakeSecret808")
			if code == 200 {
				resp = response(200, strings.Repeat("x", maxResponse+1))
			}
			resp.Header.Set("Location", paperV2+"positions?fakeSecret808")
			resp.Header.Set("Retry-After", "60")
			return resp, nil
		}), synthetic}
		if raw, err := f.get(t.Context(), "account"); err != errFetch || raw != nil || calls != 1 {
			t.Fatalf("unsafe response handling for %d", code)
		}
	}
	calls := 0
	f := fence{roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(503, "unavailable"), nil
		}
		return response(200, "{}"), nil
	}), synthetic}
	if _, err := f.get(t.Context(), "positions"); err != nil || calls != 2 {
		t.Fatal("transient retry")
	}
}
