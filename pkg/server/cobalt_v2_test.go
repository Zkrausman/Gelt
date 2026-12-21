package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const opsDir = "testdata/ops/"

func opsFixture(t *testing.T, name string) string {
	t.Helper()
	root, err := os.OpenRoot(opsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func opsRequest(t *testing.T, h http.Handler, method, path string, status int) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	if w.Code != status {
		t.Fatalf("%s %s: got %d", method, path, w.Code)
	}
	return w.Body.String()
}

func TestCobaltOps(t *testing.T) {
	replay := strings.Replace(opsFixture(t, "fleet.export.json"), `"Realized":"0","Unrealized"`, `"Realized":"-50/3","Unrealized"`, 1)
	replay = strings.ReplaceAll(replay, `"Cash":"0","Qty"`, `"Cash":"1000000000000001/3","Qty"`)
	files := CobaltFiles{
		Fleet: terminalFixture(t, replay), Lifecycle: opsDir + "snapshot.json", Funnel: opsDir + "funnel.json",
		Observer: terminalFixture(t, `{"View":{"Now":"2024-01-01T00:00:00Z","Samples":0,"Gaps":0,"State":"expired"},"session":"private"}`),
		Audit:    opsDir + "alerts.jsonl", Benchmark: boardFixture,
	}
	h := NewCobaltConsole(files)
	for _, path := range []string{"/", "/api/state", "/events"} {
		for _, method := range []string{"POST", "PATCH", "PUT", "HEAD", "DELETE", "OPTIONS"} {
			opsRequest(t, h, method, path, 405)
		}
	}
	opsRequest(t, h, "GET", "/api/stop", 404)
	body := opsRequest(t, h, "GET", "/api/state?path=private", 200)
	if !json.Valid([]byte(body)) {
		t.Fatal("invalid JSON")
	}
	for _, value := range []string{"-16.67", "333333333333333.67", "REPLAY", `"Unit":"ETH"`, `"Unit":"BTC"`, `"Gaps":0`, "0.18000000", "0.10000000", "paper_allocated", "daily_clock", "strategy_promoted", "0,6 600,82", "-8.33%"} {
		if !strings.Contains(body, value) {
			t.Errorf("missing %s", value)
		}
	}
	for _, bad := range []string{"50/3", "1000000000000001/3", "private", "NaN", "undefined", "rule_digest", "ConfigSHA256"} {
		if strings.Contains(body, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	files.Fleet = "../../internal/shadowfleet/testdata/forward-gap.json"
	s := files.state()
	if len(s.Fleet) != 5 || s.Fleet[0].Mode != "LIVE-FORWARD" || s.Correlations[0][1] != "Unavailable" || s.Correlations[0][0] != "1.00" {
		t.Fatal("forward or interval mismatch")
	}
}

func TestCobaltOpsUnavailable(t *testing.T) {
	empty := opsRequest(t, NewCobaltConsole(CobaltFiles{}), "GET", "/api/state?fleet=testdata/ops/fleet.export.json", 200)
	for _, raw := range []string{"private-corruption", strings.Repeat(" ", leaderboardLimit+1), strings.Replace(opsFixture(t, "fleet.export.json"), `"mode":"replay"`, `"mode":"live-forward"`, 1)} {
		file := terminalFixture(t, raw)
		h := NewCobaltConsole(CobaltFiles{Fleet: file, Lifecycle: file, Funnel: file, Observer: file, Audit: file, Benchmark: file})
		if got := opsRequest(t, h, "GET", "/api/state", 200); got != empty {
			t.Fatalf("unavailable state mismatch %.100s", got)
		}
	}
	if decodeAllocation([]byte(strings.Replace(opsFixture(t, "snapshot.json"), "0.18", "1.18", 1))) != nil {
		t.Fatal("overallocated")
	}
	if decodeFunnel([]byte(strings.Replace(opsFixture(t, "funnel.json"), `"duplicate_count": 0`, `"duplicate_count": -1`, 1))) != nil {
		t.Fatal("negative duplicates")
	}
}

func TestCobaltOpsTail(t *testing.T) {
	var b strings.Builder
	b.WriteString(strings.Repeat("x", 300000) + "\n")
	for i := range 40 {
		fmt.Fprintf(&b, `{"event_type":"feed_gap","timestamp":"2026-01-01T00:00:00Z","severity":"warning","decision":"send","strategy_id":"id-%d","message":"secret"}`+"\n", i)
	}
	a := decodeAlerts(auditTail(terminalFixture(t, b.String())))
	if len(a) != 25 || a[0].StrategyID != "id-39" || a[24].StrategyID != "id-15" || a[0].Message != "[redacted]" {
		t.Fatal("tail mismatch")
	}
}

func TestCobaltOpsStream(t *testing.T) {
	path := terminalFixture(t, "one")
	c := NewCobaltConsole(CobaltFiles{Fleet: path}).(*console)
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		c.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	scanner := bufio.NewScanner(resp.Body)
	read := func() string {
		t.Helper()
		if !scanner.Scan() || scanner.Text() != "event: state_updated" || !scanner.Scan() {
			t.Fatal("missing event", scanner.Err())
		}
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") || len(line) != 70 || !scanner.Scan() || scanner.Text() != "" {
			t.Fatal("invalid event")
		}
		return line
	}
	first := read()
	start := time.Now()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if read() == first || time.Since(start) < 1800*time.Millisecond {
		t.Fatal("SHA change or rate limit")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handler did not return on cancel")
	}
	if len(c.slots) != 0 {
		t.Fatal("stream slot leaked")
	}
	for range cap(c.slots) {
		c.slots <- struct{}{}
	}
	opsRequest(t, c, "GET", "/events", 503)
}
