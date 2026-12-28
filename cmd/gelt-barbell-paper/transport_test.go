package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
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

func TestTransportRecovery(t *testing.T) {
	for name, cause := range map[string]error{
		"EOF": io.EOF, "reset": syscall.ECONNRESET, "timeout": syscall.ETIMEDOUT,
		"temporary": &net.DNSError{IsTemporary: true}, "truncated body": io.ErrUnexpectedEOF,
		"resolver timeout": &net.DNSError{IsTemporary: true, IsTimeout: true, UnwrapErr: context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls, approvals := 0, 0
				f := fence{roundTrip(func(r *http.Request) (*http.Response, error) {
					calls++
					deadline, ok := r.Context().Deadline()
					if !ok || !deadline.Equal(start.Add(12*time.Second)) || r.Method != "GET" || r.URL.String() != paperV2+"account" {
						t.Fatal("changed deadline or request")
					}
					if calls == 1 {
						failure := fmt.Errorf("fakeSecret808: %w", cause)
						if cause == io.ErrUnexpectedEOF {
							res := response(200, "")
							res.Body = io.NopCloser(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(failure)))
							return res, nil
						}
						return nil, failure
					}
					return response(200, "{}"), nil
				}), func() (credentials, error) { approvals++; return synthetic() }}
				data, err := f.get(t.Context(), "account")
				if err != nil || string(data) != "{}" || calls != 2 || approvals != 2 || time.Since(start) < 100*time.Millisecond {
					t.Fatal("expected a fresh authorized read after backoff")
				}
			})
		})
	}
}

func TestTransportRetryBounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		f := fence{roundTrip(func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 2 {
				return response(503, "fakeSecret808"), nil
			}
			return nil, fmt.Errorf("fakeSecret808: %w", io.EOF)
		}), synthetic}
		start := time.Now()
		if raw, err := f.get(t.Context(), "positions"); raw != nil || err != errFetch || calls != 3 ||
			time.Since(start) < 300*time.Millisecond || time.Since(start) >= 400*time.Millisecond {
			t.Fatal("transport and status retries must share one budget")
		}
		calls = 0
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if raw, err := f.get(ctx, "positions"); raw != nil || err != errFetch || calls != 1 {
			t.Fatal("retried beyond parent deadline")
		}
		calls = 0
		authCtx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		f.authorize = func() (credentials, error) {
			<-authCtx.Done()
			return synthetic()
		}
		if _, err := f.get(authCtx, "positions"); err != errFetch || calls != 0 {
			t.Fatal("sent after deadline during authorization")
		}
		f.authorize = synthetic
		f.next = roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			<-r.Context().Done()
			return nil, io.EOF
		})
		start = time.Now()
		if _, err := f.get(t.Context(), "positions"); err != errFetch || calls != 1 || time.Since(start) != 12*time.Second {
			t.Fatal("read exceeded its total deadline")
		}
	})
}

func TestTransportRefusals(t *testing.T) {
	for _, failure := range []error{context.Canceled, context.DeadlineExceeded, errors.New("fakeSecret808"), errFetch} {
		calls := 0
		f := fence{roundTrip(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, failure
		}), synthetic}
		if raw, err := f.get(t.Context(), "positions"); raw != nil || err != errFetch || calls != 1 {
			t.Fatal("retried permanent failure")
		}
	}
	synctest.Test(t, func(t *testing.T) {
		calls, approvals := 0, 0
		f := fence{roundTrip(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, fmt.Errorf("fakeSecret808: %w", io.EOF)
		}), func() (credentials, error) {
			approvals++
			if approvals > 1 {
				return credentials{}, io.EOF
			}
			return synthetic()
		}}
		r, _ := http.NewRequestWithContext(t.Context(), "GET", paperV2+"account", nil)
		if _, err := f.RoundTrip(r); err != errTransient || errors.Unwrap(err) != nil {
			t.Fatal("underlying error escaped fence")
		}
		calls, approvals = 0, 0
		if _, err := f.get(t.Context(), "account"); err != errFetch || calls != 1 || approvals != 2 {
			t.Fatal("authorization failure retried")
		}
	})
}
