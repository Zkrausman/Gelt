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
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	dst, _ := url.Parse(server.URL)
	return collectTransport(func(r *http.Request) (*http.Response, error) {
		root := r.URL.Query().Get("root_symbol")
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "data.alpaca.markets" || r.URL.Path != "/v1beta1/options/snapshots/"+root || (root != "SPY" && root != "QQQ" && root != "IBIT") || r.Header.Get("APCA-API-KEY-ID") != fixtureID || r.Header.Get("APCA-API-SECRET-KEY") != fixtureSecret || strings.Contains(r.URL.String(), fixtureSecret) {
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
