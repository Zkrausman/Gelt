package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gelt/pkg/broker"
)

func TestControls(t *testing.T) {
	s, _ := fixture()
	key := strings.Repeat("b", 43)
	c := &controller{app: s, host: address, bootstrap: key}
	origin := "http://" + address
	post := func(path, host, from, token, nonce string, want int) reply {
		t.Helper()
		r := httptest.NewRequest("POST", path, nil)
		r.Host = host
		r.Header.Set("Origin", from)
		r.Header.Set("X-Owner", token)
		r.Header.Set("X-Start", nonce)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(path, w.Code)
		}
		var out reply
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("invalid response")
		}
		return out
	}
	post("/unlock", "localhost", origin, key, "", 403)
	post("/unlock", address, "null", key, "", 403)
	post("/unlock", address, origin, "", "", 403)
	v := post("/unlock", address, origin, key, "", 200)
	post("/unlock", address, origin, key, "", 403)
	post("/start", address, origin, key, v.Challenge, 403)
	post("/start", address, origin, v.Session, "", 403)
	post("/start", address, origin, v.Session, v.Challenge, 200)
	post("/start", address, origin, v.Session, v.Challenge, 403)
	post("/stop", address, origin, key, "", 403)
	if s.status().State != "running" {
		t.Fatal("unauthorized stop")
	}
	post("/stop", address, origin, v.Session, "", 200)
	if s.status().State != "stopped" {
		t.Fatal("stop failed")
	}
}
func TestAttendedBrowser(t *testing.T) {
	if os.Getenv("GELT_ATTENDED_BROWSER_TEST") != "fixture-only" {
		t.Skip("opt-in local synthetic Chrome check")
	}
	s, set := fixture()
	c := &controller{app: s, bootstrap: strings.Repeat("b", 43)}
	// Reload advances the synthetic clock to a slot with no ETH bar.
	s.read = func(ctx context.Context, g broker.CryptoShadowGuard, p string) (broker.CryptoWindow, error) {
		if g.Now().Minute() == 5 {
			return missingETH(ctx, g, p)
		}
		return synthetic(ctx, g, p)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/observer" && s.status().Samples == 1 {
			for d := 5 * time.Second; d <= 280*time.Second; d += 5 * time.Second {
				set(d)
				s.poll()
			}
		}
		c.ServeHTTP(w, r)
	}))
	c.host = server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	go func() {
		timer := time.NewTicker(25 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.poll()
			}
		}
	}()
	cmd := exec.CommandContext(ctx, "node", "../../tests/research-browser/attended.mjs", "--offline-test-only")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=/tmp", "ATTENDED_FIXTURE_URL=" + server.URL, "GELT_ATTENDED_SHOTS=" + os.Getenv("GELT_ATTENDED_SHOTS")}
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if v := s.status(); v.State != "stopped" || v.Samples != 1 || v.GETs != 4 || v.Gaps != 1 {
		t.Fatal(v)
	}
}
