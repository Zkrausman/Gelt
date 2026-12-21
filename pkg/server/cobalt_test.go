package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func terminalFixture(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := root.WriteFile("private-export", []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "private-export")
}

func terminalRequest(t *testing.T, s *TelemetryServer, method, path string, status int) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	if w.Code != status {
		t.Fatalf("%s %s: HTTP %d %.80s", method, path, w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestCobalt(t *testing.T) {
	t.Setenv("GELT_REPLAY_FILE", "testdata/replay.json")
	raw, err := os.ReadFile(boardFixture)
	if err != nil {
		t.Fatal(err)
	}
	board := strings.ReplaceAll(string(raw), `"base"`, `"taker25-slip5"`)
	board = strings.Replace(board, `"range"`, `"trend"`, 1)
	pos := strings.LastIndex(board, "taker25-slip5")
	board = board[:pos] + strings.Replace(board[pos:], "slip5", "slip10", 1)
	t.Setenv("GELT_LEADERBOARD_FILE", terminalFixture(t, board))
	t.Setenv("GELT_SWEEP_FILE", "../../research/intake/public-sweep.jsonl")
	t.Setenv("GELT_ROBUSTNESS_FILE", "../../docs/research/strategy-robustness-report.json")
	t.Setenv("GELT_OBSERVER_STATUS_FILE", terminalFixture(t, `{"View":{"State":"expired","Now":"2026-01-01T00:00:00Z","Samples":0,"Gaps":3},"Session":"hidden-value"}`))
	t.Setenv("GELT_TRANSFER_FILE", terminalFixture(t, `{"schema":"daily-transfer/v1","dataset_sha256":"`+strings.Repeat("a", 64)+`","rows":[{
 "strategy_id":"arXiv:fixture","symbol":"BTC/USD","fee_tier":"taker25-slip5",
 "oos_start":"2026-01-01T00:00:00Z","oos_end":"2026-01-07T00:00:00Z",
 "qualification":"NOT_PROVED","rank":null,"outcome":"beat","net_return":"1/3","annualized_vol":"0","sharpe":null,"max_drawdown":"0","turnover":"0","win_rate":"0"}]}`))
	s := TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	t.Setenv("GELT_REPLAY_FILE", "")
	page := terminalRequest(t, &s, "GET", "/?path=ignored", 200)
	for _, want := range []string{"Terminal · Cobalt", "5 bp · 8.00%", "10 bp · -1.00%", "16.667", "-8.33%", `points="0,6 600,82 "`, `points="0,96 600,144 "`, "16.67", "9007199254740993", "ROBUST_PLATEAU", "MIXED", "FRAGILE_SPIKE", "daily_clock · 9", "17 papers", "arXiv:fixture", "33.33%", "Recorded state · expired", "Samples<b>0", "Possibly stale", "&lt;script&gt;"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"hidden-value", "NaN", "undefined", "ZgotmplZ", "50/3", "<script>", "private-export", "https://", "Invalid or unreadable"} {
		if strings.Contains(page, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	for _, path := range []string{"/", "/index.html", "/cobalt/terminal.js", "/cobalt/terminal.css", "/cobalt/jetbrains-mono.woff2"} {
		for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE"} {
			terminalRequest(t, &s, method, path, 405)
		}
	}
}

func TestCobaltIndependentSources(t *testing.T) {
	t.Setenv("GELT_LEADERBOARD_FILE", "")
	t.Setenv("GELT_REPLAY_FILE", "private-missing")
	t.Setenv("GELT_TRANSFER_FILE", terminalFixture(t, "{}"))
	t.Setenv("GELT_SWEEP_FILE", "../../research/intake/public-sweep-batch2.jsonl")
	t.Setenv("GELT_ROBUSTNESS_FILE", terminalFixture(t, strings.Repeat(" ", replayLimit+1)))
	t.Setenv("GELT_OBSERVER_STATUS_FILE", terminalFixture(t, `{"State":"running"}`))
	s := TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	page := terminalRequest(t, &s, "GET", "/index.html?path=testdata/replay.json", 200)
	for _, want := range []string{"Benchmark unavailable", "Replay<b>Missing", "Benchmark<b>Unset", "9 papers", "Observer<b>Invalid or unreadable", "Robustness<b>Invalid or unreadable", "Transfers<b>Invalid or unreadable"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(page, "private-") || strings.Contains(page, "running") {
		t.Error("leaked path or invalid snapshot")
	}
}
