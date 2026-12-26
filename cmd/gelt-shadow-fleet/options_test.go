package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gelt/internal/options"
)

const fixtureID = "invented-test-id"
const fixtureSecret = "invented-test-secret"

func fixtureFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(collectorScratch(t), "fixture")
	if os.WriteFile(path, []byte("APCA_API_KEY_ID="+fixtureID+"\nAPCA_API_SECRET_KEY="+fixtureSecret+"\n"), 0600) != nil {
		t.Fatal("fixture")
	}
	return path
}

func localChain(t *testing.T, h http.HandlerFunc) http.RoundTripper {
	t.Helper()
	return localOptionTransport(t, h, false)
}

func localOptionTransport(t *testing.T, h http.HandlerFunc, allowWatch bool) http.RoundTripper {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	dst, _ := url.Parse(server.URL)
	return collectTransport(func(r *http.Request) (*http.Response, error) {
		root := r.URL.Query().Get("root_symbol")
		chain := r.URL.Path == "/v1beta1/options/snapshots/"+root && (root == "SPY" || root == "QQQ" || root == "IBIT")
		watch := allowWatch && r.URL.Path == "/v1beta1/options/snapshots" && root == "" && r.URL.Query().Get("symbols") != ""
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "data.alpaca.markets" || (!chain && !watch) || r.Header.Get("APCA-API-KEY-ID") != fixtureID || r.Header.Get("APCA-API-SECRET-KEY") != fixtureSecret || strings.Contains(r.URL.String(), fixtureSecret) {
			t.Error("unexpected options request")
			return nil, errSnapshot
		}
		local := r.Clone(r.Context())
		local.URL.Scheme, local.URL.Host = dst.Scheme, dst.Host
		local.Host = dst.Host
		return server.Client().Transport.RoundTrip(local)
	})
}

func TestCollectOptions(t *testing.T) {
	dir, file := collectorScratch(t), fixtureFile(t)
	args := []string{"-op", "collect-options", "--out", dir, "--env-file", file}
	var calls atomic.Int32
	tr := localChain(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		first, err := time.Parse(time.DateOnly, q.Get("expiration_date_gte"))
		if err != nil || q.Get("expiration_date_lte") != first.AddDate(0, 0, 31).Format(time.DateOnly) || q.Get("feed") != "indicative" || q.Get("limit") != "100" {
			t.Error("selection")
		}
		offsets, token := []int{-1, 0}, `"page2"`
		if q.Get("page_token") == "page2" {
			offsets, token = []int{31, 32}, "null"
		}
		var rows []string
		for _, offset := range offsets {
			symbol := q.Get("root_symbol") + first.AddDate(0, 0, offset).Format("060102") + "C00100000"
			rows = append(rows, fmt.Sprintf(`%q:{"latestQuote":{"bp":1.10,"ap":1.20,"t":"2025-01-01T00:00:00Z"}}`, symbol))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"snapshots":{%s},"next_page_token":%s,"ignored":%q}`, strings.Join(rows, ","), token, fixtureSecret) // #nosec G705 -- loopback JSON with validated root and formatted dates
	})
	var prev os.FileInfo
	for i := 1; i <= 2; i++ {
		var out bytes.Buffer
		if err := operatorWithTransport(args, &out, tr); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || calls.Load() != int32(6*i) {
			t.Fatal("pagination or inventory")
		}
		info, err := entries[0].Info()
		if err != nil || info.Mode() != 0600 || prev != nil && !os.SameFile(prev, info) {
			t.Fatal("mode or replacement")
		}
		prev = info
		data, err := os.ReadFile(filepath.Join(dir, info.Name())) // #nosec G304 -- entry in isolated test directory
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		if err != nil || info.Name() != digest+".json" || !strings.Contains(out.String(), digest) {
			t.Fatal("digest")
		}
		for _, v := range []string{fixtureID, fixtureSecret, "page2"} {
			if strings.Contains(out.String()+string(data), v) {
				t.Fatal("unprojected data")
			}
		}
		var doc struct {
			Date   string `json:"utc_date"`
			Quotes []struct{ Symbol, Bid, Ask string }
		}
		if json.Unmarshal(data, &doc) != nil || len(doc.Quotes) != 6 {
			t.Fatal("quote count")
		}
		day, err := time.Parse(time.DateOnly, doc.Date)
		if err != nil || day.Sub(time.Now().UTC().Truncate(24*time.Hour)).Abs() > 24*time.Hour {
			t.Fatal("date")
		}
		for j, row := range doc.Quotes {
			want := []string{"IBIT", "QQQ", "SPY"}[j/2] + day.AddDate(0, 0, []int{14, 45}[j%2]).Format("060102") + "C00100000"
			if row.Symbol != want || row.Bid != "1.10" || row.Ask != "1.20" {
				t.Fatal("DTE or precision")
			}
		}
	}
}

func TestOptionsFailures(t *testing.T) {
	for _, code := range []int{302, 401, 429, 501, 503} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			dir := collectorScratch(t)
			var n atomic.Int32
			tr := localChain(t, func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				w.Header().Set("Location", "/forbidden")
				if code == 503 {
					w.Header().Set("Retry-After", "120")
				}
				w.WriteHeader(code)
				_, _ = io.WriteString(w, fixtureSecret)
			})
			var out bytes.Buffer
			err := operatorWithTransport([]string{"-op", "collect-options", "--out", dir, "--env-file", fixtureFile(t)}, &out, tr)
			entries, e := os.ReadDir(dir)
			want := int32(1)
			if code == 429 || code == 501 {
				want = 3
			}
			if err != errSnapshot || out.Len() != 0 || e != nil || len(entries) != 0 || n.Load() != want {
				t.Fatal("retry, redaction or atomicity")
			}
		})
	}
}

func TestOptionsPrivatePaths(t *testing.T) {
	file := fixtureFile(t)
	base := collectorScratch(t)
	dir := filepath.Join(base, "out")
	link := filepath.Join(collectorScratch(t), "alias")
	if os.Mkdir(dir, 0700) != nil || os.Symlink(base, link) != nil {
		t.Fatal("setup")
	}
	deny := func(path, env string, more ...string) {
		t.Helper()
		args := append([]string{"-op", "collect-options", "--out", path, "--env-file", env}, more...)
		if operatorWithTransport(args, io.Discard, collectTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected request")
			return nil, errSnapshot
		})) == nil {
			t.Fatal("unsafe path or flag")
		}
	}
	deny(filepath.Join(link, "out"), file)
	deny(dir, file, "--base-url", "invalid")
	if os.Chmod(dir, 0755) != nil { // #nosec G302 -- exercise refusal of a public directory
		t.Fatal("mode")
	}
	deny(dir, file)
	if os.Chmod(dir, 0700) != nil || os.WriteFile(filepath.Join(base, ".git"), nil, 0600) != nil { // #nosec G302 -- restore private directory mode
		t.Fatal("marker")
	}
	deny(dir, file)
	other := collectorScratch(t)
	if os.Symlink(file, filepath.Join(other, strings.Repeat("a", 64)+".json")) != nil {
		t.Fatal("symlink")
	}
	deny(other, file)
	deny(collectorScratch(t), filepath.Join(other, strings.Repeat("a", 64)+".json"))
	if os.Chmod(file, 0644) != nil { // #nosec G302 -- exercise refusal of a public invented fixture
		t.Fatal("mode")
	}
	deny(collectorScratch(t), file)
}

func TestOptionsTimeout(t *testing.T) {
	n := 0
	tr := collectTransport(func(*http.Request) (*http.Response, error) { n++; return nil, context.DeadlineExceeded })
	if collectOptions(t.Context(), collectorScratch(t), fixtureFile(t), io.Discard, tr, time.Now()) != errSnapshot || n != 3 {
		t.Fatal("timeout attempts")
	}
}

func TestOptionsKeys(t *testing.T) {
	k, s, e := snapshotKeys(fixtureFile(t), nil)
	if e != nil || k != fixtureID || s != fixtureSecret {
		t.Fatal("file lookup")
	}
	k, s, e = snapshotKeys("", func(name string) string {
		return map[string]string{"APCA_API_KEY_ID": fixtureID, "APCA_API_SECRET_KEY": fixtureSecret}[name]
	})
	if e != nil || k != fixtureID || s != fixtureSecret {
		t.Fatal("env lookup")
	}
}

func TestOptionsLateFailure(t *testing.T) {
	dir := collectorScratch(t)
	var calls atomic.Int32
	tr := localChain(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		root := r.URL.Query().Get("root_symbol")
		day, _ := time.Parse(time.DateOnly, r.URL.Query().Get("expiration_date_gte"))
		token := "null"
		if root == "IBIT" {
			token = fmt.Sprintf("%q", fixtureSecret)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"snapshots":{"%s%sC00100000":{"latestQuote":{"bp":1,"ap":2,"t":"2025-01-01T00:00:00Z"}}},"next_page_token":%s}`, root, day.Format("060102"), token) // #nosec G705 -- loopback JSON with validated root and formatted dates
	})
	var out bytes.Buffer
	err := operatorWithTransport([]string{"-op", "collect-options", "--out", dir, "--env-file", fixtureFile(t)}, &out, tr)
	entries, e := os.ReadDir(dir)
	if calls.Load() != 3 || e != nil || len(entries) != 0 || err != errSnapshot || out.Len() != 0 {
		t.Fatal("failed final root published partial data or followed reflected token")
	}
}

func TestOptionsGitMarker(t *testing.T) {
	parent := collectorScratch(t)
	dir, marker := filepath.Join(parent, "out"), filepath.Join(parent, ".git")
	if os.Mkdir(dir, 0700) != nil || os.Mkdir(marker, 0700) != nil {
		t.Fatal("setup")
	}
	root, err := snapshotRoot(dir)
	if err != nil {
		t.Fatal("inert ancestor refused")
	}
	_ = root.Close()
	if os.WriteFile(filepath.Join(marker, "HEAD"), []byte("fixture"), 0600) != nil {
		t.Fatal("marker")
	}
	if root, err = snapshotRoot(dir); err == nil {
		_ = root.Close()
		t.Fatal("repository accepted")
	}
}

func TestOptionsMalformedPage(t *testing.T) {
	for _, body := range []string{
		`{"snapshots":{},"next_page_token":null,"next_page_token":"again"}`,
		`{"snapshots":{},"next_page_token":null}{}`,
		`{"snapshots":{"SPY270115P00100000":{"latestQuote":{"bp":1,"ap":0,"t":"2026-12-30T00:00:00Z"}}},"next_page_token":null}`,
		`{"snapshots":{"QQQ270115P00100000":{}},"next_page_token":null}`,
	} {
		tr := localChain(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		})
		day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
		if _, err := readChain(t.Context(), &http.Client{Transport: tr}, fixtureID, fixtureSecret, "SPY", day); err == nil {
			t.Fatal("malformed page accepted")
		}
	}
}

func TestOptionFailureDiagnostics(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	for _, tc := range []struct {
		code                 int
		body, class, excerpt string
		attempts             int
		exhausted            bool
	}{
		{401, `{"message":"unauthorized","extra":"` + fixtureSecret + `"}`, "authentication", "unauthorized", 1, false},
		{403, `{"message":"forbidden ` + fixtureID + `"}`, "forbidden", "[redacted]", 1, false},
		{429, `{"message":"too many requests"}`, "rate_limit", "too many requests", 3, true},
		{500, strings.Repeat("x", 1025) + fixtureSecret, "server", "[redacted]", 3, true},
		{503, "Service unavailable", "server", "service unavailable", 1, true},
		{0, "", "timeout", "[unavailable]", 3, true},
	} {
		t.Run(tc.class+fmt.Sprint(tc.code), func(t *testing.T) {
			logs.Reset()
			tr := localChain(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Private", "header-canary")
				if tc.code == 503 {
					w.Header().Set("Retry-After", "120")
				}
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			})
			if tc.code == 0 {
				tr = collectTransport(func(*http.Request) (*http.Response, error) {
					return nil, fmt.Errorf("transport-canary: %w", context.DeadlineExceeded)
				})
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, optionOrigin+"SPY?root_symbol=SPY&page_token=query-canary", nil)
			if err != nil {
				t.Fatal("fixture")
			}
			req.Header.Set("APCA-API-KEY-ID", fixtureID)
			req.Header.Set("APCA-API-SECRET-KEY", fixtureSecret)
			if _, err := optionPage(&http.Client{Transport: tr}, req); err != errSnapshot {
				t.Fatal("generic refusal changed")
			}
			for _, v := range []string{fixtureSecret, fixtureID, "header-canary", "transport-canary", "query-canary", "page_token", "APCA-", "https://", "xxxxx"} {
				if strings.Contains(logs.String(), v) {
					t.Fatal("sensitive diagnostic")
				}
			}
			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			if len(lines) != tc.attempts {
				t.Fatal("unexpected attempt count")
			}
			for i, line := range lines {
				var event struct {
					Class, Excerpt  string
					Status, Attempt int
					Exhausted       *bool `json:"retry_exhausted"`
				}
				if len(line) > 320 || json.Unmarshal([]byte(line), &event) != nil || event.Class != tc.class || event.Status != tc.code || event.Attempt != i+1 || event.Excerpt != tc.excerpt || len(event.Excerpt) > 32 || event.Exhausted == nil || *event.Exhausted != (i+1 == tc.attempts && tc.exhausted) {
					t.Fatal("diagnostic contract")
				}
			}
		})
	}
}

func watchFixture(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(collectorScratch(t), "watch.txt")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionWatchValidation(t *testing.T) {
	day := time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC)
	valid := "SPY260102C00100000"
	var lines strings.Builder
	for i := 1; i <= 64; i++ {
		fmt.Fprintf(&lines, "SPY260102C%08d\n", i)
	}
	body := lines.String() + "SPY260102C00000001\n"
	if watch, err := optionWatch(watchFixture(t, body), day); err != nil || len(watch) != 64 {
		t.Fatal("unique symbol limit")
	}
	args := []string{"-op", "collect-options", "-out", collectorScratch(t), "-env-file", fixtureFile(t)}
	tr := collectTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, errSnapshot })
	refuse := func(path string) {
		t.Helper()
		if err := watchedOptions(append(args, "-watch-file", path), io.Discard, tr, day); err != errSnapshot {
			t.Fatalf("expected watch refusal, got %v", err)
		}
	}
	refuse("relative")
	for _, bad := range []string{"", fixtureSecret, "AAPL260102C00100000", "SPY260231C00100000", "SPY260102C00000000", valid + " # inline", body + valid, "#" + strings.Repeat("x", 16<<10)} {
		refuse(watchFixture(t, bad))
	}
	path := watchFixture(t, valid)
	if os.Symlink(path, path+".link") != nil {
		t.Fatal("symlink")
	}
	refuse(path + ".link")
	if os.Chmod(path, 0644) != nil { // #nosec G302 -- public synthetic watchlist must be refused.
		t.Fatal("permissions")
	}
	refuse(path)
	repo := watchFixture(t, valid)
	if os.WriteFile(filepath.Join(filepath.Dir(repo), ".git"), []byte("fixture"), 0600) != nil {
		t.Fatal("marker")
	}
	refuse(repo)
	for _, bad := range [][]string{
		{"-op", "collect-etf-bars", "-out", collectorScratch(t), "--watch-file=" + path},
		append(args, "-watch-file", path, "--watch-file", path),
		append(args, "-watch-file", path, "--base-url", "invalid"),
		append(args, "-watch-file"),
	} {
		if !watchRequested(bad) || watchedOptions(bad, io.Discard, tr, day) != errOperator {
			t.Fatal("flag isolation")
		}
	}
}

func TestWatchOptionCapture(t *testing.T) {
	day := time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC)
	const quote = `{"latestQuote":{"bp":1.10,"ap":1.20,"t":"2026-01-01T20:00:00Z"}}`
	const one = "SPY260102C00100000"
	const thirteen = "IBIT260114P00100000"
	const missing = "QQQ260103P00100000"
	const covered = "SPY260115C00100000"
	const inactive = "SPY260101C00100000\nSPY251231C00100000\nSPY260216C00100000"
	list := " # private\r\n\n" + one + "\n" + covered + "\n" + one + "\n" + thirteen + "\n" + missing + "\n" + inactive
	for _, tc := range []struct {
		name, watch string
		count       int
	}{
		{"retained", watchFixture(t, list), 4}, {"covered", watchFixture(t, covered+"\n"+inactive), 3}, {"empty", "", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := collectorScratch(t)
			var calls atomic.Int32
			tr := localOptionTransport(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				q := r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				if q.Get("feed") != "indicative" {
					t.Error("feed")
				}
				if root := q.Get("root_symbol"); root != "" {
					if n > 3 || q.Get("expiration_date_gte") != "2026-01-15" || q.Get("expiration_date_lte") != "2026-02-15" {
						t.Error("discovery window")
					}
					_, _ = fmt.Fprintf(w, `{"snapshots":{%q:%s},"next_page_token":null}`, root+"260115C00100000", quote) // #nosec G705 -- fixed fixture with allowlisted root
					return
				}
				if n != 4 || len(q) != 2 || q.Get("symbols") != thirteen+","+missing+","+one {
					t.Error("unexpected batch")
				}
				_, _ = fmt.Fprintf(w, `{"snapshots":{%q:%s,%q:{"latestQuote":null},%q:%s},"ignored":%q}`, one, quote, missing, thirteen, quote, fixtureSecret)
			}, true)
			var out bytes.Buffer
			args := []string{"--watch-file=" + tc.watch, "-op", "collect-options", "-out", dir, "-env-file", fixtureFile(t)}
			if !watchRequested(args) || watchedOptions(args, &out, tr, day) != nil || int(calls.Load()) != tc.count {
				t.Fatal("capture")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatal("inventory")
			}
			raw, err := os.ReadFile(filepath.Join(dir, entries[0].Name())) // #nosec G304 -- isolated synthetic export
			digest := fmt.Sprintf("%x", sha256.Sum256(raw))
			var record chainRecord
			if err != nil || entries[0].Name() != digest+".json" || !strings.Contains(out.String(), digest) || json.Unmarshal(raw, &record) != nil || record.Feed != "indicative" || record.Date != "2026-01-01" {
				t.Fatal("snapshot")
			}
			for _, secret := range []string{fixtureSecret, fixtureID, tc.watch} {
				if secret != "" && strings.Contains(string(raw)+out.String(), secret) {
					t.Fatal("private input leaked")
				}
			}
			want := []string{"IBIT260115C00100000", "QQQ260115C00100000", covered}
			if tc.count == 4 {
				want = append(want, one, thirteen)
				slices.Sort(want)
			}
			var got []string
			for _, row := range record.Quotes {
				got = append(got, row.Symbol)
			}
			if !slices.Equal(got, want) {
				t.Fatal("wrong membership or order")
			}
		})
	}
}

func TestWatchOptionFailures(t *testing.T) {
	const symbol = "SPY260102C00100000"
	var log bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	defer slog.SetDefault(prev)
	for _, body := range []string{
		`{"snapshots":{"SPY260102C00100000":{"latestQuote":{"bp":2,"ap":1,"t":"2026-01-01T00:00:00Z"}}}}`,
		`{"snapshots":{"QQQ260102C00100000":{}}}`,
		`{"snapshots":{},"next_page_token":"more"}`,
		`{"snapshots":{},"snapshots":{}}`,
		fixtureSecret,
	} {
		tr := localOptionTransport(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if body == fixtureSecret {
				w.WriteHeader(http.StatusUnauthorized)
			}
			_, _ = io.WriteString(w, body)
		}, true)
		if _, err := readWatchQuotes(t.Context(), &http.Client{Transport: tr}, fixtureID, fixtureSecret, map[string]bool{symbol: true}); err != errSnapshot {
			t.Fatal("invalid watch response accepted")
		}
	}
	if strings.Contains(log.String(), fixtureSecret) || strings.Contains(log.String(), fixtureID) {
		t.Fatal("credential leak")
	}
}

// Return two pages per root. The first page has an old quote, the last
// arrives after the invocation clock. No request leaves this transport.
func clockedCapture(t *testing.T, args []string, start, finish time.Time) (string, error) {
	t.Helper()
	calls, reads := 0, 0
	tr := collectTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		root := q.Get("root_symbol")
		strike, token, stamp := "00100000", `"more"`, start.Add(-16*time.Minute)
		if q.Get("page_token") == "more" {
			strike, token, stamp = "00105000", "null", start.Add(time.Second)
		}
		symbol := root + start.AddDate(0, 0, 15).Format("060102") + "C" + strike
		body := fmt.Sprintf(`{"snapshots":{%q:{"latestQuote":{"bp":1,"ap":1.1,"t":%q}}},"next_page_token":%s}`,
			symbol, stamp.Format(time.RFC3339Nano), token)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	now := func() time.Time {
		reads++
		if reads == 1 {
			return start
		}
		if calls != 6 || reads != 2 {
			t.Fatal("completion clock not sampled exactly once after pagination", calls, reads)
		}
		return finish
	}
	var out bytes.Buffer
	if !optionsReplayRequested(args) || !observedCollectionRequested(args) {
		t.Fatal("missing collector dispatch")
	}
	err := observedCollection(args, &out, tr, now)
	if err != nil {
		if out.Len() != 0 {
			t.Fatal("receipt on failure")
		}
		return "", err
	}
	var receipt struct {
		Digest string `json:"sha256"`
	}
	if reads != 2 || json.Unmarshal(out.Bytes(), &receipt) != nil || len(receipt.Digest) != 64 {
		t.Fatal("missing completion or receipt", out.String())
	}
	return receipt.Digest + ".json", nil
}

func TestCollectOptionsObservedRoundTrip(t *testing.T) {
	dir, audit := collectorScratch(t), collectorScratch(t)
	path, report := filepath.Join(audit, "observed-at.txt"), filepath.Join(audit, "options.audit.json")
	args := []string{"-op", "collect-options", "-out", dir, "-env-file", fixtureFile(t), "-observed-at-file", path}
	check := []string{"-op", optionsAuditOp, "-dir", dir, "-observed-at-file", path, "-out", report}
	read := func(folder, file string) string {
		t.Helper()
		root, err := os.OpenRoot(folder)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		data, err := root.ReadFile(file)
		info, statErr := root.Lstat(file)
		if err != nil || statErr != nil || info.Mode() != 0600 {
			t.Fatal("missing or unsafe publication", err, statErr)
		}
		return string(data)
	}
	first := time.Date(2025, 2, 6, 15, 0, 0, 0, time.UTC)
	var rows []string
	for _, start := range []time.Time{first, first.Add(4*time.Hour + 45*time.Minute)} {
		finish := start.Add(2*time.Second + 123456789*time.Nanosecond)
		name, err := clockedCapture(t, args, start, finish)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, name+"="+finish.Format(time.RFC3339Nano)+"\n")
		slices.Sort(rows)
		if read(audit, "observed-at.txt") != strings.Join(rows, "") {
			t.Fatal("unexpected observation mapping", read(audit, "observed-at.txt"))
		}
		raw := read(dir, name)
		var snapshot chainRecord
		if json.Unmarshal([]byte(raw), &snapshot) != nil || len(snapshot.Quotes) != 6 ||
			snapshot.Quotes[0].Timestamp != start.Add(-16*time.Minute).Format(time.RFC3339Nano) ||
			snapshot.Quotes[1].Timestamp != start.Add(time.Second).Format(time.RFC3339Nano) {
			t.Fatal("individual quote times lost")
		}
		if again, err := clockedCapture(t, args, start, finish.Add(time.Minute)); err != nil || again != name ||
			read(audit, "observed-at.txt") != strings.Join(rows, "") {
			t.Fatal("retry replaced original observation", err)
		}
	}
	good := string(runOperatorCLI(t, 0, check...))
	var result options.CorpusAudit
	if read(audit, "options.audit.json") != good || json.Unmarshal([]byte(good), &result) != nil ||
		result.Aggregate.Captures != 2 || result.Aggregate.Quotes != 12 || result.Aggregate.RejectedStale != 6 {
		t.Fatal("audit lost intraday captures or accepted stale quotes", good)
	}
	refuse := func() {
		t.Helper()
		tr := collectTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("invalid inventory reached transport")
			return nil, errSnapshot
		})
		if observedCollection(args, io.Discard, tr, time.Now) != errSnapshot ||
			len(runOperatorCLI(t, 1, check...)) != 0 || read(audit, "options.audit.json") != good {
			t.Fatal("bad observation accepted or report overwritten")
		}
	}
	valid := read(audit, "observed-at.txt")
	for _, bad := range []string{rows[0], valid + rows[0], valid + "broken\n", strings.Repeat("x", (32<<10)+1),
		valid + strings.Repeat("a", 64) + ".json=2025-02-06T20:00:00Z\n",
		strings.Replace(valid, "2025-02-06", "2025-02-05", 1),
		strings.Replace(valid, "15:00:02.123456789", "15:00:00", 1)} {
		if os.WriteFile(path, []byte(bad), 0600) != nil {
			t.Fatal("invalid fixture")
		}
		refuse()
		if read(audit, "observed-at.txt") != bad {
			t.Fatal("corruption overwritten")
		}
	}
	if os.Remove(path) != nil {
		t.Fatal("remove fixture")
	}
	refuse()
	// Model a crash after the snapshot link, before the clock rename.
	if os.WriteFile(path, []byte(valid), 0600) != nil {
		t.Fatal("restore fixture")
	}
	writeReplayDay(t, dir, 15, "20:00:00")
	refuse()
	if read(audit, "observed-at.txt") != valid {
		t.Fatal("invented missing clock")
	}
}

func TestCaptureClocksPrivatePaths(t *testing.T) {
	dir, parent, env := collectorScratch(t), collectorScratch(t), fixtureFile(t)
	path := filepath.Join(parent, "observed.txt")
	link := filepath.Join(collectorScratch(t), "link")
	if os.Symlink(parent, link) != nil || os.Symlink(env, path) != nil {
		t.Fatal("link fixture")
	}
	args := []string{"--op=collect-options", "-out", dir, "-env-file", env}
	tr := collectTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unsafe flags reached transport")
		return nil, errSnapshot
	})
	deny := func(file string, extra ...string) {
		t.Helper()
		request := append(append(slices.Clone(args), "--observed-at-file="+file), extra...)
		if !optionsReplayRequested(request) || observedCollection(request, io.Discard, tr, time.Now) == nil {
			t.Fatal("unsafe sidecar", file)
		}
	}
	for _, file := range []string{"", "relative", path, parent + "/./clock", link + "/clock", env, dir, dir + "/clock", dir + "/sub/clock"} {
		deny(file)
	}
	for _, flags := range [][]string{{"-observed-at-file", path}, {"-op", optionsReplayOp}, {"-mode", "live-forward"}, {"-paper"}, {"--"}} {
		deny(parent+"/clock", flags...)
	}
	if os.Chmod(parent, 0750) != nil { // #nosec G302 -- non-private test directory
		t.Fatal("chmod")
	}
	deny(parent + "/clock")
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("staging inside corpus")
	}
}

func TestCaptureClocksCompletionBoundary(t *testing.T) {
	dir, parent := collectorScratch(t), collectorScratch(t)
	path := filepath.Join(parent, "observed.txt")
	args := []string{"-op", "collect-options", "-out", dir, "-env-file", fixtureFile(t), "-observed-at-file", path}
	start := time.Date(2025, 2, 6, 23, 59, 57, 0, time.UTC)
	for _, end := range []time.Time{start.Add(time.Millisecond), start.Add(3 * time.Second)} {
		if _, err := clockedCapture(t, args, start, end); err == nil {
			t.Fatal("accepted future quote or acquisition crossing UTC date")
		}
	}
	for _, folder := range []string{dir, parent} {
		if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
			t.Fatal("published invalid observation")
		}
	}
}

func TestCaptureClocksCapacity(t *testing.T) {
	dir, parent := collectorScratch(t), collectorScratch(t)
	path := filepath.Join(parent, "observed.txt")
	var rows strings.Builder
	for i := range 255 {
		stamp := fmt.Sprintf("14:00:00.%09d", 10*i+1)
		name := filepath.Base(writeReplayDay(t, dir, 15, stamp))
		fmt.Fprintf(&rows, "%s=2025-02-06T%sZ\n", name, stamp)
	}
	if os.WriteFile(path, []byte(rows.String()), 0600) != nil {
		t.Fatal("full clock fixture")
	}
	args := []string{"--op=collect-options", "-out", dir, "-env-file", fixtureFile(t), "--observed-at-file=" + path,
		"-watch-file", watchFixture(t, "SPY250221C00100000\n")}
	start := time.Date(2025, 2, 6, 15, 0, 0, 0, time.UTC)
	finish := start.Add(2*time.Second + 1)
	name, err := clockedCapture(t, args, start, finish)
	if err != nil {
		t.Fatal(err)
	}
	if retry, err := clockedCapture(t, args, start, finish.Add(time.Minute)); err != nil || retry != name {
		t.Fatal("retry at capacity", err)
	}
	if _, err := clockedCapture(t, args, start.Add(time.Hour), finish.Add(time.Hour)); err == nil {
		t.Fatal("accepted capture 257")
	}
	times, err := readObservationTimes(path)
	if err != nil || len(times) != 256 || !times[name].Equal(finish) {
		t.Fatal("lost original observation at capacity", err)
	}
	raw := runOperatorCLI(t, 0, "-op", optionsAuditOp, "-dir", dir, "-observed-at-file", path)
	var report options.CorpusAudit
	if json.Unmarshal(raw, &report) != nil || report.Aggregate.Captures != 256 {
		t.Fatal("incomplete full-corpus audit")
	}
}

func TestCaptureClocksRejectCorruptSnapshotBeforeFetch(t *testing.T) {
	dir, parent := collectorScratch(t), collectorScratch(t)
	path := filepath.Join(parent, "observed.txt")
	raw := []byte(`{"utc_date":"2025-02-06","quotes":[{"timestamp":"2025-02-06T14:00:00Z"}]}`)
	name := fmt.Sprintf("%x.json", sha256.Sum256(raw))
	row := name + "=2025-02-06T15:00:00Z\n"
	if os.WriteFile(filepath.Join(dir, name), raw, 0600) != nil || os.WriteFile(path, []byte(row), 0600) != nil {
		t.Fatal("corrupt snapshot fixture")
	}
	args := []string{"-op", "collect-options", "-out", dir, "-observed-at-file", path, "-env-file", fixtureFile(t)}
	tr := collectTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("digest-valid malformed capture reached acquisition")
		return nil, errSnapshot
	})
	var out bytes.Buffer
	if err := observedCollection(args, &out, tr, time.Now); err != errSnapshot || out.Len() != 0 {
		t.Fatal("accepted malformed prior capture", err)
	}
}
