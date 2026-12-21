package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func replayRequest(t *testing.T, path, method string, status int) string {
	t.Helper()
	t.Setenv("GELT_REPLAY_FILE", path)
	s := TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest(method, "/replay?path=ignored", nil))
	if w.Code != status || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("HTTP %d: %.100s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestReplayViewer(t *testing.T) {
	const fixture = "testdata/replay.json"
	page := replayRequest(t, fixture, "GET", 200)
	cards := strings.Split(page, "<article>")
	if len(cards) != 5 {
		t.Fatalf("expected three books and one transition")
	}
	for i, want := range [][]string{
		{"Global Stop active", "Gap events <b>1", "missing · 2", "Restart verification <b>Unavailable", "207247"},
		{"BRK150", "candidate", "2018d0b3"},
		{"momentum", "shadow", "50/3", "9007199254740993", "17f581cb"},
		{"roc", "paused", "10000000.00", "bfbc79d2"},
		{"paper-allocated → paused", "2026-01-02T02:03:04.007Z", "drift &lt;script&gt;", "bfbc79d2"},
	} {
		for _, v := range want {
			if !strings.Contains(cards[i], v) {
				t.Errorf("section %d missing %q", i, v)
			}
		}
	}
	for _, bad := range []string{"NaN", "undefined", "<script", "<button", "<form", "ignored metadata"} {
		if strings.Contains(page, bad) {
			t.Errorf("unexpected %s", bad)
		}
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH", "HEAD"} {
		replayRequest(t, fixture, m, 405)
	}
}

func TestReplayFileStates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	for _, p := range []string{"", path} {
		if !strings.Contains(replayRequest(t, p, "GET", 200), "No replay available") {
			t.Fatal("missing empty state")
		}
	}
	data, err := os.ReadFile("testdata/replay.json")
	if err != nil {
		t.Fatal(err)
	}
	valid := string(data)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{"secret{", 422}, {valid + "{}", 422}, {"{}", 422}, {strings.Repeat("x", replayLimit+1), 413},
		{strings.Replace(valid, "50/3", "NaN", 1), 422},
		{strings.Replace(valid, "BRK150", "roc", 1), 422},
		{strings.Replace(valid, "true", "false", 1), 200},
	} {
		if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		body := replayRequest(t, path, "GET", tc.status)
		if strings.Contains(body, "secret") || strings.Contains(body, "private.json") || strings.Contains(body, "Global Stop active") {
			t.Fatalf("unexpected response %.120s", body)
		}
	}
}

func TestReplayHistoryPresence(t *testing.T) {
	raw, err := os.ReadFile("testdata/replay.json")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "history.json")
	for _, key := range []string{"Gaps", "Transitions"} {
		delete(fields, key)
		for _, status := range []int{422, 200} {
			body, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			replayRequest(t, path, "GET", status)
			fields[key] = json.RawMessage("null")
		}
	}
}
