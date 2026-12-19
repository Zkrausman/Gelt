package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPanel(t *testing.T) {
	const host = "device.example.test:8444"
	const owner = "owner@example.test"
	calls := 0
	app := panel(host, owner, fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "http://127.0.0.1:8770"+r.URL.Path || r.Host != "127.0.0.1:8770" ||
			r.Header.Get("X-Gelt-Token") != "csrf" || r.Header.Get("X-Gelt-Click") != "click" {
			t.Fatal("unexpected destination or tokens")
		}
		if r.Method == "POST" && r.Header.Get("Origin") != "http://127.0.0.1:8770" {
			t.Fatal("origin")
		}
		for k := range r.Header {
			switch k {
			case "X-Gelt-Click", "X-Gelt-Token", "Origin", "User-Agent":
			default:
				t.Fatal("unexpected header")
			}
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Cache-Control": {"no-store"}}, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}))
	for _, tc := range []struct{ method, path, change string }{
		{"GET", "/", ""}, {"GET", "/state", ""}, {"POST", "/buy", ""}, {"POST", "/sell", ""},
		{"GET", "/", "missing"}, {"GET", "/state", "other"}, {"POST", "/buy", "twice"},
		{"POST", "/sell", "host"}, {"POST", "/buy", "origin"}, {"POST", "/sell", "absent"}, {"POST", "/buy", "duplicate"},
		{"GET", "/", "missing-host"}, {"GET", "/state", "wrong-host"}, {"POST", "/buy", "duplicate-host"},
		{"GET", "/", "missing-proto"}, {"POST", "/buy", "wrong-proto"}, {"POST", "/sell", "duplicate-proto"},
		{"GET", "/buy", "route"}, {"POST", "/state", "route"}, {"GET", "/state?x", "route"}, {"POST", "/%62uy", "route"}, {"POST", "/buy", "body"},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Host = "localhost"
		r.Header.Set("X-Forwarded-Host", host)
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("Tailscale-User-Login", owner)
		r.Header.Set("Origin", "https://"+host)
		r.Header.Set("X-Gelt-Token", "csrf")
		r.Header.Set("X-Gelt-Click", "click")
		for _, k := range []string{"Authorization", "Cookie", "X-Forwarded-For", "Tailscale-User-Name", "Forwarded"} {
			r.Header.Set(k, "private")
		}
		switch tc.change {
		case "missing":
			r.Header.Del("Tailscale-User-Login")
		case "other":
			r.Header.Set("Tailscale-User-Login", "other@example.test")
		case "twice":
			r.Header.Add("Tailscale-User-Login", owner)
		case "host":
			r.Host = host
		case "missing-host":
			r.Header.Del("X-Forwarded-Host")
		case "wrong-host":
			r.Header.Set("X-Forwarded-Host", "device.example.test")
		case "duplicate-host":
			r.Header.Add("X-Forwarded-Host", host)
		case "missing-proto":
			r.Header.Del("X-Forwarded-Proto")
		case "wrong-proto":
			r.Header.Set("X-Forwarded-Proto", "http")
		case "duplicate-proto":
			r.Header.Add("X-Forwarded-Proto", "https")
		case "origin":
			r.Header.Set("Origin", "http://"+host)
		case "absent":
			r.Header.Del("Origin")
		case "duplicate":
			r.Header.Add("Origin", "https://"+host)
		case "body":
			r.ContentLength = 1
		}
		before := calls
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if tc.change == "" {
			if calls != before+1 || w.Code != 200 || w.Body.String() != "ok" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("forward", tc.path)
			}
		} else if calls != before || w.Code != 403 {
			t.Fatal("gate", tc.change)
		}
	}
}

func TestSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "sock-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "ui")
	l, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	st, err := os.Lstat(path)
	if err != nil || st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0600 {
		t.Fatal("socket permissions")
	}
	// #nosec G302 -- deliberately invalid mode on a disposable test directory.
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	if _, err := listen(filepath.Join(dir, "other")); err == nil {
		t.Fatal("shared directory")
	}
}
