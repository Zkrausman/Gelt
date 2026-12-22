package server

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const journalFixture = `{"State":"expired","Started":"2026-05-08T12:00:00Z","Ended":"2026-05-09T12:00:01Z","Expires":"2026-05-09T12:00:00Z","LastSample":"2026-05-09T11:55:43Z","Decision":"CASH","Pairs":283,"Gaps":5,"Approval":"private-marker","Signal":"private-marker","Account":"private-marker","ClientID":"private-marker","BrokerStatus":"private-marker","InventoryHash":"private-marker","Extra":{"Secret":"private-marker"}}`

func journalFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func journalTerminal(t *testing.T, dir string) http.Handler {
	t.Helper()
	for _, key := range []string{"GELT_LEADERBOARD_FILE", "GELT_REPLAY_FILE", "GELT_TRANSFER_FILE", "GELT_ROBUSTNESS_FILE", "GELT_SWEEP_FILE", "GELT_OBSERVER_STATUS_FILE"} {
		t.Setenv(key, "")
	}
	t.Setenv("GELT_PAPER_JOURNAL_DIR", dir)
	s := TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	return s.mux
}

func TestJournalMethods(t *testing.T) {
	dir := t.TempDir()
	journalFile(t, dir, "terminal", journalFixture)
	h := journalTerminal(t, dir)
	t.Setenv("GELT_PAPER_JOURNAL_DIR", "")
	const want = `{"status":"SNAPSHOT","evidence":{"slot":"2026-05-09","state":"expired","decision":"CASH","pairs":283,"gaps":5,"last_sample_utc":"2026-05-09T11:55:43Z","pair_coverage_pct":"98.26","gap_pct":"1.74"}}`
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/paper-journal?path=ignored", nil))
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable response")
		}
		if method == "GET" || method == "HEAD" {
			if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || (method == "GET" && w.Body.String() != want+"\n") || (method == "HEAD" && w.Body.Len() != 0) {
				t.Fatalf("%s: %d %q", method, w.Code, w.Body.String())
			}
		} else if w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
			t.Fatalf("%s: %d", method, w.Code)
		}
	}
	opsRequest(t, h, "GET", "/api/v1/paper-journal/terminal", 404)
	opsRequest(t, h, "HEAD", "/", 405)
	html := opsRequest(t, h, "GET", "/?path=ignored", 200)
	if !strings.Contains(html, "98.26%") || strings.Contains(html, "private-marker") || strings.Contains(html, dir) {
		t.Fatal("invalid terminal projection")
	}
	t.Chdir(dir)
	raw, err := os.ReadFile("terminal")
	if err != nil || string(raw) != journalFixture {
		t.Fatal("receipt changed")
	}
}

func TestJournalUnavailable(t *testing.T) {
	const missing = `{"status":"UNAVAILABLE"}` + "\n"
	check := func(dir string) {
		t.Helper()
		if got := opsRequest(t, journalTerminal(t, dir), "GET", "/api/v1/paper-journal?dir=ignored", 200); got != missing {
			t.Fatalf("expected unavailable, got %q", got)
		}
	}
	check("")
	check("relative")
	t.Setenv("GELT_PAPER_JOURNAL_DIR", filepath.Join(t.TempDir(), ".gelt-brk150-paper", "synthetic"))
	if configuredJournal() != "" {
		t.Fatal("reserved directory accepted")
	}
	check(t.TempDir())
	dir := t.TempDir()
	check(filepath.Join(dir, "absent"))
	for _, raw := range []string{"", "{", "{}", journalFixture + "{}", journalFixture + strings.Repeat(" ", journalLimit),
		strings.Replace(journalFixture, `"Pairs":283`, `"Pairs":null`, 1),
		strings.Replace(journalFixture, `"Pairs":283`, `"Pairs":-1`, 1),
		strings.Replace(journalFixture, `"Pairs":283`, `"Pairs":285`, 1),
		strings.Replace(journalFixture, `"Gaps":5`, `"Gaps":5,"gaps":0`, 1),
		strings.Replace(journalFixture, `"Gaps":5,`, "", 1),
		strings.Replace(journalFixture, "CASH", "private-marker", 1),
		strings.Replace(journalFixture, "expired", "private-marker", 1),
		strings.Replace(journalFixture, "11:55:43", "12:55:43", 1),
		strings.Replace(journalFixture, "12:00:01", "11:59:59", 1)} {
		journalFile(t, dir, "terminal", raw)
		check(dir)
	}
	for _, name := range []string{"terminal", "progress"} {
		other := t.TempDir()
		if err := os.Mkdir(filepath.Join(other, name), 0700); err != nil {
			t.Fatal(err)
		}
		check(other)
	}
	journalFile(t, dir, "terminal", journalFixture)
	linked := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "terminal"), filepath.Join(linked, "terminal")); err != nil {
		t.Fatal(err)
	}
	check(linked)
	alias := filepath.Join(linked, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	check(alias)
}

func TestJournalCheckpoint(t *testing.T) {
	dir := t.TempDir()
	h := journalTerminal(t, dir)
	get := func() string { return opsRequest(t, h, "GET", "/api/v1/paper-journal", 200) }
	checkpoint := strings.NewReplacer("expired", "", "2026-05-09T12:00:01Z", "0001-01-01T00:00:00Z", "2026-05-09T11:55:43Z", "0001-01-01T00:00:00Z", "CASH", "NO_DECISION", "283", "0", `"Gaps":5`, `"Gaps":0`).Replace(journalFixture)
	signed := fmt.Sprintf("%x%s", sha256.Sum256([]byte(checkpoint)), checkpoint)
	journalFile(t, dir, "progress", signed+" ")
	if get() != `{"status":"UNAVAILABLE"}`+"\n" {
		t.Fatal("accepted damaged checkpoint")
	}
	journalFile(t, dir, "progress", signed)
	if got := get(); got != `{"status":"SNAPSHOT","evidence":{"slot":"2026-05-09","state":"checkpoint","decision":"NO_DECISION","pairs":0,"gaps":0}}`+"\n" {
		t.Fatalf("invented metrics: %s", got)
	}
	journalFile(t, dir, "terminal", "{")
	if get() != `{"status":"UNAVAILABLE"}`+"\n" {
		t.Fatal("masked corrupt terminal with older checkpoint")
	}
	journalFile(t, dir, "terminal", strings.Replace(journalFixture, "283", "284", 1))
	if got := get(); !strings.Contains(got, `"pairs":284`) {
		t.Fatal(got)
	}
	journalFile(t, dir, "terminal", strings.NewReplacer("283", "1", `"Gaps":5`, `"Gaps":2`).Replace(journalFixture))
	if got := get(); !strings.Contains(got, `"pair_coverage_pct":"33.33","gap_pct":"66.67"`) {
		t.Fatal(got)
	}
	journalFile(t, dir, "terminal", strings.Replace(journalFixture, `"Gaps":5`, `"Gaps":0`, 1))
	if got := get(); !strings.Contains(got, `"pair_coverage_pct":"100.00","gap_pct":"0.00"`) {
		t.Fatal(got)
	}
}

func TestJournalExpiredBeforeFirstSample(t *testing.T) {
	dir := t.TempDir()
	h := journalTerminal(t, dir)
	const empty = `{"State":"expired","Started":"2026-05-09T12:01:00Z","Ended":"2026-05-09T12:01:01Z","Expires":"2026-05-09T12:00:00Z","LastSample":"0001-01-01T00:00:00Z","Decision":"NO_DECISION","Pairs":0,"Gaps":0}`
	read := func(raw string) string {
		journalFile(t, dir, "terminal", raw)
		return opsRequest(t, h, "GET", "/api/v1/paper-journal", 200)
	}
	const want = `{"status":"SNAPSHOT","evidence":{"slot":"2026-05-09","state":"expired","decision":"NO_DECISION","pairs":0,"gaps":0}}` + "\n"
	for _, start := range []string{"12:00:00", "12:01:00"} {
		if got := read(strings.Replace(empty, "12:01:00", start, 1)); got != want {
			t.Errorf("start %s: got %s", start, got)
		}
	}
	for _, invalid := range []string{
		strings.Replace(empty, "12:01:01", "12:00:59", 1),
		strings.Replace(empty, "NO_DECISION", "LONG", 1),
		strings.Replace(empty, `"Gaps":0`, `"Gaps":1`, 1),
		strings.Replace(empty, "expired", "stopped", 1),
		strings.Replace(empty, "2026-05-09T12:00:00Z", "0001-01-01T00:00:00Z", 1),
	} {
		if got := read(invalid); got != `{"status":"UNAVAILABLE"}`+"\n" {
			t.Errorf("accepted inconsistent receipt: %s", got)
		}
	}
}

func TestJournalDirectoryIdentity(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, name := range []string{"first", "second"} {
		if err := root.Mkdir(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	expected, err := root.Lstat("first")
	if err != nil {
		t.Fatal(err)
	}
	child := openJournalChild(root, "first", expected)
	if child == nil {
		t.Fatal("matching directory refused")
	}
	if err := child.Close(); err != nil {
		t.Fatal(err)
	}
	if other := openJournalChild(root, "second", expected); other != nil {
		_ = other.Close()
		t.Fatal("different directory accepted")
	}
}
