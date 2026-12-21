package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const origin = "https://operator.invalid"

func request() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("Origin", origin)
	return r
}

func check(t *testing.T, g *Guard, r *http.Request, want int, actor string) {
	t.Helper()
	w := httptest.NewRecorder()
	g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Actor(r.Context()) != actor {
			t.Error("wrong actor")
		}
		w.WriteHeader(204)
	})).ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("got %d want %d", w.Code, want)
	}
}

func TestBearer(t *testing.T) {
	c := Config{Origin: origin, Limit: 1, Window: time.Minute, TokenEnv: "TEST_OPERATOR", ExpiresAt: time.Now().Add(time.Hour)}
	if _, err := New(c); err == nil {
		t.Fatal("default enabled")
	}
	check(t, &Guard{}, request(), 401, "")
	c.Mode = BearerEnv
	for _, n := range []int{0, 23} {
		t.Setenv(c.TokenEnv, strings.Repeat("x", n))
		if _, err := New(c); err == nil {
			t.Fatal("short token")
		}
	}
	value := strings.Repeat("x", 24)
	t.Setenv(c.TokenEnv, value)
	g, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	r := request()
	check(t, g, r, 401, "")
	r.Header.Set("Authorization", "Bearer "+value+"z")
	check(t, g, r, 401, "")
	r.Header.Add("Authorization", "Bearer "+value)
	check(t, g, r, 401, "")
	r.Header.Set("Authorization", "Bearer "+value)
	r.Header.Del("Origin")
	check(t, g, r, 403, "")
	r.Header.Set("Origin", origin+".invalid")
	check(t, g, r, 403, "")
	r.Header.Add("Origin", origin)
	check(t, g, r, 403, "")
	r.Header.Set("Origin", origin)
	check(t, g, r, 204, "operator")
	g.config.ExpiresAt = time.Now()
	check(t, g, r, 401, "")
}

func TestProxyAndSlidingLimit(t *testing.T) {
	c := Config{Mode: ProxyHeader, Origin: origin, Limit: 1, Window: time.Minute, IdentityHeader: "X-Operator", Actors: []string{"alpha", "beta"}}
	if _, err := New(c); err == nil {
		t.Fatal("empty allowlist")
	}
	c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}
	g, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	r := request()
	r.RemoteAddr = "192.0.2.2:80"
	r.Header.Set("X-Forwarded-For", "192.0.2.1")
	r.Header.Set(c.IdentityHeader, "alpha")
	check(t, g, r, 401, "")
	r.RemoteAddr = "192.0.2.1:80"
	r.Header.Add(c.IdentityHeader, "alpha")
	check(t, g, r, 401, "")
	r.Header.Set(c.IdentityHeader, "other")
	check(t, g, r, 401, "")
	r.Header.Set(c.IdentityHeader, "alpha")
	check(t, g, r, 204, "alpha")
	check(t, g, r, 429, "")
	r.Header.Set(c.IdentityHeader, "beta")
	check(t, g, r, 204, "beta")
	g.hits["beta"][0] = time.Now().Add(-time.Minute)
	check(t, g, r, 204, "beta")
}

func TestAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "actions.jsonl")
	ctx := context.WithValue(t.Context(), actorKey{}, "alpha")
	for _, outcome := range []string{"requested", "denied"} {
		if err := (Audit{Path: path}).Append(ctx, "pause", "sample", outcome, "stopped"); err != nil {
			t.Fatal(err)
		}
	}
	if err := (Audit{Path: path}).Append(ctx, "pause", "sample", "failed", "Bearer "+strings.Repeat("x", 24)); err == nil {
		t.Fatal("free text accepted")
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != 2 {
		t.Fatal("wrong record count")
	}
	for i, line := range lines {
		var row map[string]string
		if json.Unmarshal(line, &row) != nil || row["who"] != "alpha" || row["strategy_id"] != "sample" || row["what"] != "pause" || row["reason"] != "stopped" || row["outcome"] != []string{"requested", "denied"}[i] || row["timestamp"] == "" {
			t.Fatal("invalid audit record")
		}
	}
}
