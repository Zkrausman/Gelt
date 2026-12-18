package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gelt/pkg/broker"
)

func TestControls(t *testing.T) {
	s, _ := fixture()
	key := strings.Repeat("b", 43)
	c := &controller{app: s, host: address, bootstrap: key}
	origin := "http://" + address
	post := func(path, host, from, token, nonce string, want int, attempts ...string) reply {
		t.Helper()
		r := httptest.NewRequest("POST", path, nil)
		r.Host = host
		r.Header.Set("Origin", from)
		r.Header.Set("X-Owner", token)
		r.Header.Set("X-Start", nonce)
		for _, a := range attempts {
			r.Header.Add("X-Attempt", a)
		}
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
	post("/start", address, origin, key, v.Challenge, 403, "replacement-1")
	post("/start", address, origin, v.Session, "", 403, "replacement-1")
	post("/start", address, origin, v.Session, v.Challenge, 403)
	post("/start", address, origin, v.Session, v.Challenge, 403, "replacement-2")
	post("/start", address, origin, v.Session, v.Challenge, 403, "replacement-1", "replacement-1")
	post("/start", address, origin, v.Session, v.Challenge, 200, "replacement-1")
	post("/start", address, origin, v.Session, v.Challenge, 403, "replacement-1")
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
	home := t.TempDir()
	s.claim = func() error { return burn(home) }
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
	var log bytes.Buffer
	s.logger = slog.New(slog.NewJSONHandler(&log, nil))
	result := make(chan error, 1)
	go func() { result <- supervise(ctx, s, server.Config, nil, func() bool { return true }) }()
	cmd := exec.CommandContext(ctx, "node", "../../tests/research-browser/attended.mjs", "--offline-test-only")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=/tmp", "ATTENDED_FIXTURE_URL=" + server.URL, "GELT_ATTENDED_SHOTS=" + os.Getenv("GELT_ATTENDED_SHOTS")}
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	cancel()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	t.Log(log.String())
	if burn(home) == nil {
		t.Fatal("browser Start left attempt reusable")
	}
	if v := s.status(); v.State != "stopped" || v.Samples != 1 || v.GETs != 4 || v.Gaps != 1 {
		t.Fatal(v)
	}
}

type blockedWarning struct {
	entered, release chan struct{}
	log              bytes.Buffer
}

func (w *blockedWarning) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("sample gap")) {
		close(w.entered)
		<-w.release
	}
	return w.log.Write(p)
}

// Observe summary admission before the JSON handler's own writer lock.
// Handler serialization alone must not be mistaken for a drained worker.
type summaryProbe struct {
	slog.Handler
	attempted chan struct{}
}

func (p summaryProbe) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == "attended session closed" {
		close(p.attempted)
	}
	return p.Handler.Handle(ctx, r)
}

func TestForegroundGapDrain(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			s, _ := fixture()
			w := &blockedWarning{entered: make(chan struct{}), release: make(chan struct{})}
			attempted := make(chan struct{})
			s.logger = slog.New(summaryProbe{slog.NewJSONHandler(w, nil), attempted})
			s.read = missingETH
			if !s.start(s.now()) {
				t.Fatal("start")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				result <- supervise(ctx, s, &http.Server{ReadHeaderTimeout: 3 * time.Second}, nil, func() bool { return true })
			}()
			<-w.entered
			cancel()
			synctest.Wait()
			if v := s.status(); v.State != "stopped" || v.Gaps != 1 || v.GETs != 2 {
				t.Fatal(v)
			}
			select {
			case <-attempted:
				close(w.release)
				t.Fatal("closing summary attempted before warning returned")
			case err := <-result:
				close(w.release)
				t.Fatalf("shutdown returned before warning: %v", err)
			default:
			}
			if timeout {
				start := time.Now()
				err := <-result
				close(w.release)
				synctest.Wait()
				if err != errDrainTimeout || time.Since(start) != 5*time.Second || strings.Contains(w.log.String(), "session closed") {
					t.Fatal(err, w.log.String())
				}
				return
			}
			close(w.release)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(w.log.String()), "\n")
			if len(lines) != 2 || !strings.Contains(lines[1], "attended session closed") {
				t.Fatal(lines)
			}
			for _, field := range []string{`"reason":"missing"`, `"pair":"ETH/USD"`, `"slot":"2030-01-01T00:00:00Z"`} {
				if !strings.Contains(lines[0], field) {
					t.Fatal(lines)
				}
			}
		})
	}
}

type blockedFault struct {
	entered, release chan struct{}
}

func (w blockedFault) Write(p []byte) (int, error) {
	close(w.entered)
	<-w.release
	return len(p), nil
}

func TestForegroundFaultDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, set := fixture()
		w := blockedFault{make(chan struct{}), make(chan struct{})}
		defer close(w.release)
		s.logger = slog.New(slog.NewJSONHandler(w, nil))
		if !s.start(s.now()) {
			t.Fatal("start")
		}
		set(-time.Nanosecond)
		if v := s.status(); v.State != "clock fault" {
			t.Fatal(v)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start := time.Now()
		result := make(chan error, 1)
		go func() {
			result <- supervise(ctx, s, &http.Server{ReadHeaderTimeout: 3 * time.Second}, nil, func() bool { return true })
		}()
		select {
		case <-w.entered:
		case err := <-result:
			t.Fatalf("fault reporting escaped the bounded drain: %v", err)
		}
		if err := <-result; err != errDrainTimeout || time.Since(start) != 5*time.Second {
			t.Fatal(err, time.Since(start))
		}
		if v := s.status(); v.State != "clock fault" || v.GETs != 0 || v.Gaps != 0 {
			t.Fatal(v)
		}
	})
}

func TestReplacementScope(t *testing.T) {
	const mode = "--attended-public-bars"
	const scope = "--attempt=replacement-1"
	if !replacementArgs([]string{mode, scope}) || address != "127.0.0.1:8766" || marker != ".gelt-fleet-460-attended-replacement-1-used" {
		t.Fatal("wrong replacement identity")
	}
	for _, args := range [][]string{nil, {mode}, {scope}, {mode, scope, scope}, {mode, "--attempt="}, {mode, "--attempt=replacement-2"}, {mode, scope, "--port=0"}, {mode, scope, "--home=other"}} {
		if replacementArgs(args) {
			t.Fatal(args)
		}
	}
}

func TestReplacementParallelAdmission(t *testing.T) {
	home := t.TempDir()
	ready, start := make(chan struct{}, 2), make(chan struct{})
	results := make(chan bool, 2)
	for range 2 {
		s, _ := fixture()
		s.claim = func() error {
			ready <- struct{}{}
			<-start
			return burn(home)
		}
		go func() { results <- s.start(s.now()) }()
	}
	<-ready
	<-ready
	close(start)
	first, second := <-results, <-results
	if first == second {
		t.Fatal("expected exactly one claim")
	}
	cold, _ := fixture()
	cold.claim = func() error { return burn(home) }
	if cold.start(cold.now()) {
		t.Fatal("reused replacement")
	}
	cold.poll()
	if v := cold.status(); v.State != "start refused" || v.GETs != 0 || v.Busy {
		t.Fatal(v)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 || entries[0].Name() != marker || !entries[0].IsDir() {
		t.Fatal("unexpected claim state")
	}
}
