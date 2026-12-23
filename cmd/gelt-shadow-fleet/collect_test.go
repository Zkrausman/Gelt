package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/shadowfleet"
)

type collectTransport func(*http.Request) (*http.Response, error)

func (fn collectTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// GOTMPDIR may itself be under a Git checkout. Use a private Linux
// scratch directory so the positive cases exercise a valid destination.
func collectorScratch(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "collector-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func collectorPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(collectorScratch(t), "candles.json")
}

func collectorArgs(path string, hours int) []string {
	return []string{"-op", "collect-bars", "-timeframe", "1h", "-from", "2025-01-01T00:00:00Z", "-to", fmt.Sprintf("2025-01-01T%02d:00:00Z", hours), "-out", path}
}

func TestCollectBarsOperator(t *testing.T) {
	ancestor := collectorScratch(t)
	if err := os.Mkdir(filepath.Join(ancestor, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	export, err := os.MkdirTemp(ancestor, "exports")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(export, "candles.json")
	var starts []string
	fail := false
	rt := collectTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.exchange.coinbase.com" || r.Method != "GET" || r.URL.Scheme != "https" || len(r.Header) != 1 || r.Header.Get("User-Agent") == "" {
			t.Fatal("unexpected transport")
		}
		q := r.URL.Query()
		starts = append(starts, q.Get("start"))
		a, err := time.Parse(time.RFC3339, q.Get("start"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := time.Parse(time.RFC3339, q.Get("end"))
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for !b.Before(a) {
			rows = append(rows, fmt.Sprintf("[%d,9,12,10,11,0.000000000000000001]", b.Unix()))
			b = b.Add(-time.Hour)
		}
		if fail && strings.Contains(r.URL.Path, "ETH-USD") {
			rows = nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]"))}, nil
	})
	run := func(n int) []byte {
		t.Helper()
		args := append(collectorArgs(path, n), "-base-url", shadowfleet.CoinbaseOrigin, "-json")
		var out bytes.Buffer
		if !operatorRequested(args) {
			t.Fatal("operator not selected")
		}
		if err := operatorWithTransport(args, &out, rt); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path) // #nosec G304 -- private temp fixture
		if err != nil || !strings.Contains(out.String(), fmt.Sprintf("%x", sha256.Sum256(raw))) || strings.Contains(out.String(), path) {
			t.Fatal("missing digest or unexpected path", err)
		}
		return raw
	}
	first := run(2)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, run(2)) || len(starts) != 6 {
		t.Fatal("repeated request changed tape or refetched")
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || after.Mode().Perm() != 0600 {
		t.Fatal("no-op rewrote file")
	}
	// Simulate an interrupted publish. Only the committed JSON file counts.
	orphan := filepath.Join(filepath.Dir(path), ".coinbase-"+strings.Repeat("A", 26))
	if err := os.WriteFile(orphan, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	second := run(4)
	if len(starts) != 12 || starts[6] != "2025-01-01T02:00:00Z" || !bytes.HasPrefix(second, first[:len(first)-1]) {
		t.Fatal("resume rewrote prefix or requested history")
	}
	after, err = os.Stat(path)
	if err != nil || os.SameFile(before, after) {
		t.Fatal("expected atomic replacement")
	}
	// Exercise the exact strict envelope decoder and bar decoder used by Forward.
	var observations []struct {
		At   time.Time       `json:"as_of"`
		Bars json.RawMessage `json:"bars"`
	}
	if lifecycle.DecodeSimulationInput(second, &observations) != nil || len(observations) != 4 {
		t.Fatal("invalid observation array")
	}
	for _, o := range observations {
		bars, step, err := shadowfleet.DecodeBars(o.Bars)
		if err != nil || step != time.Hour || len(bars) != 6 || !bars[0].T.Add(step).Equal(o.At) || bars[0].V != "0.000000000000000001" {
			t.Fatal(err)
		}
	}
	fail = true
	if err := operatorWithTransport(collectorArgs(path, 5), io.Discard, rt); err == nil {
		t.Fatal("published incomplete frame")
	}
	got, err := os.ReadFile(path) // #nosec G304 -- private temp fixture
	if err != nil || !bytes.Equal(got, second) {
		t.Fatal("lost last committed tape")
	}
	for _, bad := range []string{
		string(second) + " ", strings.Replace(string(second), `"Closed":true`, `"Closed":false`, 1),
		strings.Replace(string(second), "ETH/USD", "BTC/USD", 1),
		strings.Replace(string(second), `"as_of":`, `"as_of":null,"as_of":`, 1),
		strings.Replace(string(second), `"V":"0.000000000000000001"`, `"V":"-1"`, 1),
		strings.Replace(string(second), "received_at=", "other=", 1),
		"[" + string(first[1:len(first)-1]) + "," + string(first[1:]),
	} {
		if _, err := resumeFrames([]byte(bad), "1h", time.Now()); err == nil {
			t.Fatal("resumed corrupt tape")
		}
	}
	if _, err := resumeFrames(second, "1d", time.Now()); err == nil {
		t.Fatal("mixed cadence")
	}
	if _, err := resumeFrames(second, "1h", observations[3].At); err == nil {
		t.Fatal("backdated receipt")
	}
}

func rejectCollector(t *testing.T, args []string) {
	t.Helper()
	var out bytes.Buffer
	err := operatorWithTransport(args, &out, collectTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid request reached exchange")
		return nil, nil
	}))
	if err == nil || out.Len() != 0 {
		t.Fatal("unsafe invocation accepted")
	}
}

func TestCollectorArguments(t *testing.T) {
	path := collectorPath(t)
	args := collectorArgs(path, 1)
	for _, url := range []string{"http://api.exchange.coinbase.com", "https://api.exchange.coinbase.com/", "https://api.exchange.coinbase.com:443", "https://api.exchange.coinbase.com@invalid", "https://invalid", "http://127.0.0.1:8080"} {
		rejectCollector(t, append(args, "--base-url", url))
	}
	for _, key := range []string{"-dir", "-period", "-addr", "-fleet", "-tape", "-from", "-paper-journal", "-op", "-mode"} {
		rejectCollector(t, append(args, key, "other"))
	}
	for _, key := range []string{"-base-url", "-timeframe", "-out", "-from", "-to"} {
		rejectCollector(t, []string{"-op", "digest", key, "x", "-period", "daily", "-as-of", args[5], "-fleet", "unused"})
	}
	for _, value := range []string{"2025-01-01T00:00:00Z", "2025-01-01T00:59:00Z", "2025-01-01T02:00:00+01:00", "2026-01-01T00:00:00Z", "bad"} {
		bad := collectorArgs(path, 1)
		bad[7] = value
		rejectCollector(t, bad)
	}
	args[3] = "5m"
	rejectCollector(t, args)
	args = collectorArgs(path, 1)
	args[5], args[7] = "2999-01-01T00:00:00Z", "2999-01-01T01:00:00Z"
	rejectCollector(t, args)
}

func TestCollectorDestination(t *testing.T) {
	path := collectorPath(t)
	dir := filepath.Dir(path)
	for _, bad := range []string{"relative.json", dir + "/../unsafe.json", dir + "/.hidden.json", dir + "/manifest.csv"} {
		rejectCollector(t, collectorArgs(bad, 1))
	}
	alias := filepath.Join(collectorScratch(t), "link")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, collectorArgs(filepath.Join(alias, "bars.json"), 1))
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), path); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, collectorArgs(path, 1))
	path = collectorPath(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "manifest.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, collectorArgs(path, 1))
	path = collectorPath(t)
	f, err := os.Create(path) // #nosec G304 -- private temp fixture
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Chmod(0600); err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(tapeBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, collectorArgs(path, 1))
	path = collectorPath(t)
	lock, err := os.Open(filepath.Dir(path)) // #nosec G304 -- private temp fixture
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, collectorArgs(path, 1))
}

func TestCollectorCancelledPublish(t *testing.T) {
	path := collectorPath(t)
	root, err := tapeRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := writeCollectorTape(ctx, root, dir, filepath.Base(path), nil, []byte("partial")); err == nil {
		t.Fatal("cancelled publication")
	}
	if names, err := dir.Readdirnames(-1); err != nil || len(names) != 0 {
		t.Fatal("temporary files remained", names)
	}
}

func TestCollectorRejectsCheckout(t *testing.T) {
	for _, linked := range []bool{false, true} {
		checkout := collectorScratch(t)
		marker := filepath.Join(checkout, ".git")
		if linked {
			if err := os.WriteFile(marker, []byte("gitdir: elsewhere"), 0600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Mkdir(marker, 0700); err != nil {
			t.Fatal(err)
		} else if err := os.WriteFile(filepath.Join(marker, "HEAD"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		export, err := os.MkdirTemp(checkout, "exports")
		if err != nil {
			t.Fatal(err)
		}
		rejectCollector(t, collectorArgs(filepath.Join(export, "candles.json"), 1))
	}
}

func TestCollectorMarkerReplacement(t *testing.T) {
	ancestor := collectorScratch(t)
	root, err := os.OpenRoot(ancestor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	before, err := root.Lstat(".git")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Rename(".git", "old"); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	if emptyGitMarker(root, before) {
		t.Fatal("accepted replacement directory")
	}
}

func TestCollectorUnsafeAncestors(t *testing.T) {
	for _, name := range []string{".git", "forward", ".gelt-brk150-paper"} {
		dir := filepath.Join(collectorScratch(t), name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		rejectCollector(t, collectorArgs(filepath.Join(dir, "bars.json"), 1))
	}
	ancestor := collectorScratch(t)
	export, err := os.MkdirTemp(ancestor, "exports")
	if err != nil {
		t.Fatal(err)
	}
	args := collectorArgs(filepath.Join(export, "bars.json"), 1)
	marker := filepath.Join(ancestor, ".git")
	if err := os.Symlink("empty", marker); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, args) // dangling
	if err := os.Mkdir(filepath.Join(ancestor, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, args) // resolves to an empty sibling
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(marker, 0000); err != nil {
		t.Fatal(err)
	}
	rejectCollector(t, args)
}
