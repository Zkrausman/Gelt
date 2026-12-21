//go:build linux

package shadowfleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const manifests = "../../cmd/gelt-shadow-fleet/manifests"

func fixture(t *testing.T, n int) Options {
	t.Helper()
	var bars []Bar
	for i := range n {
		for j, symbol := range []string{"BTC/USD", "ETH/USD"} {
			price := 100 + i + j
			if i >= 160 {
				price = 300 - i
			}
			p := fmt.Sprint(price)
			b := Bar{symbol, time.Date(2024, 1, 1+i, 0, 0, 0, 0, time.UTC), p, p, p, p, "0"}
			bars = append(bars, b, b)
		}
	}
	raw, err := json.Marshal(bars)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Mode: "replay", Dir: t.TempDir(), Manifests: manifests, Tape: filepath.Join(t.TempDir(), "bars.json")}
	write(t, o.Tape, raw)
	return o
}
func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func run(t *testing.T, o Options) []State {
	t.Helper()
	states, err := Run(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return states
}

func TestReplayIsolationDuplicateAndRestart(t *testing.T) {
	o := fixture(t, 185)
	states := run(t, o)
	if len(states) != 5 {
		t.Fatal(states)
	}
	for _, s := range states {
		if s.Bars != 185 || s.check() != nil || s.Freshness != "current" || s.Drawdown.Sign() <= 0 {
			t.Fatal(s)
		}
		for _, p := range s.Legs {
			if p.Fees.Sign() <= 0 || p.Turnover.Sign() <= 0 || p.Realized.Sign() == 0 || p.Qty.Sign() != 0 {
				t.Fatal(p)
			}
			if s.ID == "ab-50-50" && p.Initial.Cmp(big.NewRat(5000, 1)) != 0 {
				t.Fatal(p)
			}
		}
	}
	path := filepath.Join(o.Dir, "btc-brk150.jsonl")
	ledger := read(t, path)
	lines := bytes.Split(ledger, []byte("\n"))
	if len(lines) != 186 || !bytes.Contains(lines[152], []byte(`"Side":"buy"`)) || !bytes.Contains(lines[162], []byte(`"Side":"sell"`)) {
		t.Fatal("D-2 lag or duplicate bar")
	}
	// Interrupted after the first buy was synced but before snapshot replace.
	write(t, path, append(bytes.Join(lines[:153], []byte("\n")), []byte("\n{\"Bars\":")...))
	write(t, filepath.Join(o.Dir, "btc-brk150.json"), []byte("{"))
	if !reflect.DeepEqual(states, run(t, o)) || !bytes.Equal(read(t, path), ledger) {
		t.Fatal("recovery changed receipts")
	}
	if !reflect.DeepEqual(states, run(t, o)) || !bytes.Equal(read(t, path), ledger) {
		t.Fatal("restart duplicated bars")
	}
	o.SHA256 = "wrong"
	if _, err := Run(t.Context(), o); err == nil {
		t.Fatal("accepted wrong pin")
	}
	o.SHA256 = ""
	write(t, path, append(ledger, []byte("{}\n")...))
	for _, s := range run(t, o) {
		if (s.ID == "btc-brk150") != (s.Freshness == "halted") {
			t.Fatal(s)
		}
	}
}

func TestExactConservationAndQuarantine(t *testing.T) {
	o := fixture(t, 1)
	o.Manifests = t.TempDir()
	raw := read(t, filepath.Join(manifests, "btc-brk150.json"))
	write(t, filepath.Join(o.Manifests, "a.json"), raw)
	write(t, filepath.Join(o.Manifests, "b.json"), []byte("{"))
	write(t, filepath.Join(o.Manifests, "c.json"), bytes.Replace(raw, []byte(`"version": 1`), []byte(`"version": 2`), 1))
	books, err := load(o.Manifests, "replay")
	if err != nil || len(books) != 1 {
		t.Fatal(err, books)
	}
	b := books[0]
	p := &b.Legs[0]
	f, err := p.trade(true, number("100"), 25, 5)
	if err != nil || f.FeeUSD.Cmp(number("25")) != 0 || p.Qty.Cmp(number("99.700149925")) != 0 {
		t.Fatal(f, p, err)
	}
	f, err = p.trade(false, number("101.123456789"), 25, 5)
	if err != nil || !p.valid() || f.DustUSD.Sign() <= 0 {
		t.Fatal(f, p, err)
	}
	p.Cash = add(p.Cash, number("0.000000000000000001"))
	if !errors.Is(b.check(), errInvariant) {
		t.Fatal("missed imbalance")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFeedRetryAndFatal(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, status := range []int{401, 429, 503, 500} {
		calls := 0
		var waits []time.Duration
		a := alpaca{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.Host != "data.alpaca.markets" || r.URL.Path != "/v1beta3/crypto/us/bars" || r.URL.Query().Get("end") != "2024-01-01T23:59:59.999999999Z" {
				t.Fatal(r)
			}
			code := status
			body := "{}"
			if calls == 2 && status != 500 {
				code = 200
				body = `{"bars":{"BTC/USD":[{"t":"2024-01-01T00:00:00Z","o":1,"h":2,"l":1,"c":1.000000000000000001,"v":1}]}}`
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Retry-After": {"5"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}, wait: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
		data, err := a.read(t.Context(), "BTC/USD", now, now)
		switch status {
		case 401:
			if !errors.Is(err, errFatalHTTP) || calls != 1 {
				t.Fatal(err, calls)
			}
		case 500:
			if err == nil || calls != 4 || len(waits) != 3 || waits[2] < 4*time.Second {
				t.Fatal(err, calls, waits)
			}
		default:
			if err != nil || calls != 2 || waits[0] != 5*time.Second || data[now].C != "1.000000000000000001" {
				t.Fatal(data, err, waits)
			}
		}
	}
}

func TestGapAndMissingSymbol(t *testing.T) {
	o := fixture(t, 3)
	feed, err := replay(o.Tape, "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []Bar
	for _, series := range feed.data {
		for _, b := range series {
			if b.Symbol == "ETH/USD" && b.T.Equal(feed.start.Add(day)) {
				continue
			}
			rows = append(rows, b)
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	write(t, o.Tape, raw)
	for _, s := range run(t, o) {
		if s.ID == "ab-50-50" || s.ID == "eth-brk150" {
			if s.Bars != 1 || s.Freshness != "gap" {
				t.Fatal(s)
			}
		} else if s.Bars != 3 || s.Freshness != "current" {
			t.Fatal(s)
		}
	}
}

type mockDaily struct {
	tape
	calls   chan string
	failETH bool
}

func (m mockDaily) read(_ context.Context, symbol string, _, _ time.Time) (series, error) {
	m.calls <- symbol
	if symbol == "ETH/USD" && m.failETH {
		return nil, errors.New("exhausted")
	}
	return m.data[symbol], nil
}

func TestForwardWarmupAndIndependentCatchup(t *testing.T) {
	o := fixture(t, 153)
	data, err := replay(o.Tape, "")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.OpenRoot(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	lease, err := lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Close() }()
	if _, err = lock(dir); err == nil {
		t.Fatal("two owners")
	}
	books, err := load(manifests, "live-forward")
	if err != nil {
		t.Fatal(err)
	}
	src, err := pinSource(dir, source{Mode: "live-forward", Start: data.end.Add(-2 * day)}, books)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range books {
		if err = b.recover(dir); err != nil {
			t.Fatal(err)
		}
	}
	m := mockDaily{data, make(chan string, 32), false}
	states, err := poll(t.Context(), dir, m, books, src, data.end.Add(-day))
	if err != nil || len(m.calls) != 2 {
		t.Fatal(err, len(m.calls))
	}
	for _, s := range states {
		if s.Bars != 152 || s.Equity.Cmp(s.Initial) != 0 || s.Legs[0].Turnover.Sign() != 0 {
			t.Fatal("credited historical performance", s)
		}
	}
	m.failETH = true
	states, err = poll(t.Context(), dir, m, books, src, data.end)
	if err != nil || len(m.calls) != 4 {
		t.Fatal(err, len(m.calls))
	}
	for _, s := range states {
		if s.ID == "ab-50-50" || s.ID == "eth-brk150" {
			if s.Freshness != "gap" || s.Bars != 152 {
				t.Fatal(s)
			}
		} else if s.Bars != 153 || s.Legs[0].Turnover.Sign() == 0 {
			t.Fatal(s)
		}
	}
	if _, e := dir.Stat("fleet.export.json"); !os.IsNotExist(e) {
		t.Fatal("forward mode published a synthetic export")
	}
	raw, err := dir.ReadFile("fleet.forward.json")
	if err != nil {
		t.Fatal(err)
	}
	var pretty bytes.Buffer
	if err = json.Indent(&pretty, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	if !bytes.Equal(pretty.Bytes(), read(t, "testdata/forward-gap.json")) {
		t.Fatal("forward fixture drift")
	}
	m.failETH = false
	states, err = poll(t.Context(), dir, m, books, src, data.end)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if s.Bars != 153 || s.Freshness != "current" || s.Legs[0].Turnover.Sign() == 0 {
			t.Fatal(s)
		}
	}
}

func TestRetryAfterAcrossPolls(t *testing.T) {
	calls := 0
	a := alpaca{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}, wait: func(context.Context, time.Duration) error { t.Fatal("wait exceeds deadline"); return nil }}
	now := time.Now().UTC().Truncate(day)
	for _, symbol := range []string{"ETH/USD", "ETH/USD", "BTC/USD"} {
		if _, err := a.read(t.Context(), symbol, now, now); err == nil {
			t.Fatal("expected unavailable")
		}
	}
	if calls != 2 {
		t.Fatalf("got %d requests, expected one per symbol", calls)
	}
}
