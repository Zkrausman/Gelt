package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"golang.org/x/sys/unix"
)

const (
	quoteAccount = `{"at":"2025-07-02T21:00:00Z","equity":"500.00","free_cash":"500.00","positions":[]}`
	exactBook    = `{"max_age_ms":1000,"quotes":[{"symbol":"ETH/USD","ts_utc":"2025-07-02T20:59:59Z","bid":"99.9","ask":"100.1","bid_size":"1","ask_size":"1"}]}`
)

func quoteDir(t *testing.T) string {
	t.Helper()
	t.Setenv("GOTMPDIR", "/tmp")
	dir := t.TempDir()
	setQuoteDirMode(t, dir, 0700)
	return dir
}

func setQuoteDirMode(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Chmod(".", mode); err != nil {
		t.Fatal(err)
	}
}

func quoteArgs(t *testing.T, dir, account string) []string {
	t.Helper()
	return []string{"--forward", fixture(t, dir, "forward.json", paperForward(t)),
		"--snapshot", fixture(t, dir, "snapshot.json", account), "--quotes"}
}

func quoteRun(t *testing.T, out *bytes.Buffer, args ...string) error {
	t.Helper()
	out.Reset()
	return runWith(t.Context(), args, out, roundTrip(func(*http.Request) (*http.Response, error) {
		panic("unexpected transport")
	}), func() time.Time { panic("unexpected wall clock") })
}

func TestPrivateQuoteFile(t *testing.T) {
	dir := quoteDir(t)
	t.Chdir(dir)
	args := quoteArgs(t, dir, quoteAccount)
	good := fixture(t, dir, "quotes.json", exactBook)
	var out bytes.Buffer
	if err := quoteRun(t, &out, append(args, "quotes.json")...); err != nil || !strings.Contains(out.String(), `"limit_price":"100.100000000"`) {
		t.Fatal(err, out.String())
	}
	refuse := func(path string) {
		t.Helper()
		if err := quoteRun(t, &out, append(args, path)...); err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) {
			t.Fatal(path, err, out.String())
		}
	}
	if os.Symlink(good, "link.json") != nil || os.Symlink(dir, "alias") != nil ||
		unix.Mkfifo("fifo.json", 0600) != nil || os.Mkdir("directory.json", 0700) != nil {
		t.Fatal("unsafe fixture setup")
	}
	for _, path := range []string{"link.json", "alias/quotes.json", "fifo.json", "directory.json", "missing.json",
		"./quotes.json", "directory.json/../quotes.json", fixture(t, dir, ".hidden.json", exactBook),
		fixture(t, dir, "empty.json", ""), fixture(t, dir, "quotes.txt", exactBook)} {
		refuse(path)
	}
	for _, name := range []string{".git", "gelt-datalake", "unsafe"} {
		if err := os.Mkdir(name, 0700); err != nil {
			t.Fatal(err)
		}
		path := fixture(t, name, "q.json", exactBook)
		if name == "unsafe" {
			setQuoteDirMode(t, name, 0755)
		}
		refuse(path)
	}
	for _, mode := range []os.FileMode{0644, 0400, 0700} {
		if err := os.Chmod(good, mode); err != nil {
			t.Fatal(err)
		}
		refuse(good)
	}
	if os.Chmod(good, 0600) != nil || os.Link(good, "hard.json") != nil {
		t.Fatal("hard link setup")
	}
	refuse(good)
	refuse("hard.json")
}

func TestQuoteSnapshotPreflight(t *testing.T) {
	dir := quoteDir(t)
	args := quoteArgs(t, dir, quoteAccount)
	var out bytes.Buffer
	for name, raw := range map[string]string{
		"malformed":    exactBook[:len(exactBook)-1],
		"empty":        `{"max_age_ms":1000,"quotes":[]}`,
		"missing":      strings.Replace(exactBook, "ETH/USD", "BTC/USD", 1),
		"stale":        strings.Replace(exactBook, "20:59:59Z", "20:59:58.999999999Z", 1),
		"future":       strings.Replace(exactBook, "20:59:59Z", "21:00:00.000000001Z", 1),
		"crossed":      strings.Replace(exactBook, "99.9", "100.100000001", 1),
		"locked":       strings.Replace(exactBook, "99.9", "100.1", 1),
		"zero":         strings.Replace(exactBook, "99.9", "0", 1),
		"negative":     strings.Replace(exactBook, "99.9", "-1", 1),
		"precision":    strings.Replace(exactBook, "99.9", "99.9000000001", 1),
		"number":       strings.Replace(exactBook, `"99.9"`, "99.9", 1),
		"duplicate":    strings.Replace(exactBook, `"bid":`, `"bid":"1","bid":`, 1),
		"extraInvalid": strings.Replace(exactBook, "]", `,{"symbol":"BTC/USD"}]`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := quoteRun(t, &out, append(args, fixture(t, dir, "q.json", raw))...); err == nil || out.Len() != 0 {
				t.Fatal(err, out.String())
			}
		})
	}
}

func TestWideQuoteRoutineAndBreaker(t *testing.T) {
	dir := quoteDir(t)
	wide := fixture(t, dir, "wide.json", strings.Replace(exactBook, "99.9", "99.899999999", 1))
	var out bytes.Buffer
	plan := func(account string) barbellpaper.Plan {
		t.Helper()
		var p barbellpaper.Plan
		if err := quoteRun(t, &out, append(quoteArgs(t, dir, account), wide)...); err != nil ||
			json.Unmarshal(out.Bytes(), &p) != nil || !p.Locked || len(p.Intents) != 1 {
			t.Fatal(err, out.String())
		}
		return p
	}
	p := plan(quoteAccount)
	i := p.Intents[0]
	if p.Breaker || i.Order != nil || i.Target.String() != "225.00" || i.Deferred != "SPREAD_SPIKE_VETO" || p.Remaining.String() != "500.00" {
		t.Fatal(p)
	}
	p = plan(`{"at":"2025-07-02T21:00:00Z","equity":"425.00","free_cash":"200.00","positions":[{"symbol":"ETH/USD","qty":"2.250000000","available":"2.250000000","price":"100.000000000"}]}`)
	i = p.Intents[0]
	if !p.Breaker || !i.Priority || i.Deferred != "" || i.Order == nil || i.Order.Side != "sell" ||
		i.Order.Type != "market" || i.Order.LimitPrice != nil || i.Order.Qty.String() != "2.250000000" {
		t.Fatal(p)
	}
}
