//go:build linux

package shadowfleet

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// Exercise the actual journal writer without 925 disk syncs. The CLI
// suite separately drives Run through the normal file-based entry point.
func syntheticJournal(t *testing.T, cfg VerifyConfig) (State, []byte) {
	t.Helper()
	b, err := parse(cfg.Manifest, "replay")
	if err != nil {
		t.Fatal(err)
	}
	b.TradeFrom = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	for i := range 185 {
		var bars []Bar
		for j, leg := range b.Legs {
			price := 100 + i + j
			if i >= 160 {
				price = 300 - i
			}
			p := fmt.Sprint(price)
			bars = append(bars, Bar{leg.Symbol, b.next(), p, p, p, p, "0"})
		}
		next, line, err := b.record(bars)
		if err != nil {
			t.Fatal(err)
		}
		b.State = next
		buf.Write(line)
	}
	return b.State, buf.Bytes()
}

func TestVerifyJournalWriterParity(t *testing.T) {
	for _, id := range []string{"ab-50-50", "btc-brk150", "btc-ema6-95", "btc-sma20-100", "eth-brk150"} {
		cfg := VerifyConfig{Manifest: read(t, manifests+"/"+id+".json")}
		s, raw := syntheticJournal(t, cfg)
		state, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		want := VerifyReport{Valid: true, Events: 185, StateHash: fmt.Sprintf("%x", sha256.Sum256(state))}
		got, err := VerifyJournal(iotest.OneByteReader(bytes.NewReader(raw)), cfg)
		if err != nil || got != want {
			t.Fatal(s.ID, got, err)
		}
		cfg.Manifest = append(cfg.Manifest, ' ')
		expectJournalError(t, bytes.NewReader(raw), cfg, 1, hashMismatch)
	}
}

func expectJournalError(t *testing.T, r io.Reader, cfg VerifyConfig, n int, code string) {
	t.Helper()
	got, err := VerifyJournal(r, cfg)
	if err == nil || got != (VerifyReport{LineNumber: n, Code: code}) {
		t.Fatalf("want only %d %s, got %+v %v", n, code, got, err)
	}
}

func TestVerifyJournalForwardWarmup(t *testing.T) {
	cfg := VerifyConfig{Manifest: read(t, manifests+"/btc-ema6-95.json")}
	b, err := parse(cfg.Manifest, "live-forward")
	if err != nil {
		t.Fatal(err)
	}
	b.TradeFrom = time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	for i := range 155 {
		price := fmt.Sprint(100 + i)
		s, line, err := b.record([]Bar{{"BTC/USD", b.next(), price, price, price, price, "0"}})
		if err != nil {
			t.Fatal(err)
		}
		b.State = s
		buf.Write(line)
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"Side":"buy"`)) {
		t.Fatal("no warmup transition")
	}
	got, err := VerifyJournal(bytes.NewReader(buf.Bytes()), cfg)
	if err != nil || !got.Valid || got.Events != 155 {
		t.Fatal(got, err)
	}
	cfg.Mode = "replay"
	expectJournalError(t, &buf, cfg, 1, hashMismatch)
}

func TestVerifyJournalRepeatedSecondLeg(t *testing.T) {
	cfg := VerifyConfig{Manifest: read(t, manifests+"/ab-50-50.json")}
	_, raw := syntheticJournal(t, cfg)
	first, _, _ := bytes.Cut(raw, []byte("\n"))
	var ev event
	if err := json.Unmarshal(first, &ev); err != nil {
		t.Fatal(err)
	}
	ev.Bars = append(ev.Bars, ev.Bars[1])
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(ev); err != nil {
		t.Fatal(err)
	}
	expectJournalError(t, &buf, cfg, 1, duplicateBar)
}

func TestVerifyJournalFailClosed(t *testing.T) {
	cfg := VerifyConfig{Manifest: read(t, manifests+"/btc-brk150.json")}
	_, raw := syntheticJournal(t, cfg)
	lines := bytes.SplitAfter(raw, []byte("\n"))
	for _, tail := range []string{"{", "{}\n", "null\n", "\n", strings.Repeat("x", 65536) + "\n", string(bytes.TrimSpace(lines[2])),
		string(lines[2][:len(lines[2])-1]) + "{}\n", `{"Bars":[],` + string(lines[2][1:]), `{"extra":true,` + string(lines[2][1:]),
		strings.Replace(string(lines[2]), "Fills", "fills", 1), strings.Replace(string(lines[2]), `"Fills":null,`, "", 1),
	} {
		expectJournalError(t, io.MultiReader(bytes.NewReader(bytes.Join(lines[:2], nil)), strings.NewReader(tail)), cfg, 3, truncated)
	}
	expectJournalError(t, strings.NewReader(""), cfg, 1, truncated)
	expectJournalError(t, io.MultiReader(bytes.NewReader(raw), iotest.ErrReader(io.ErrUnexpectedEOF)), cfg, 186, truncated)
	for _, tc := range []struct {
		name string
		n    int
		code string
		edit func(*event)
	}{
		{"hash", 5, hashMismatch, func(ev *event) { ev.StateHash = strings.Repeat("0", 64) }},
		{"uppercase", 1, hashMismatch, func(ev *event) { ev.StateHash = strings.ToUpper(ev.StateHash) }},
		{"duplicate", 2, duplicateBar, func(ev *event) { ev.Bars[0].T = ev.Bars[0].T.Add(-day) }},
		{"same frame", 1, duplicateBar, func(ev *event) { ev.Bars = append(ev.Bars, ev.Bars[0]) }},
		{"back", 2, nonMonotonic, func(ev *event) { ev.Bars[0].T = ev.Bars[0].T.Add(-2 * day) }},
		{"gap", 2, nonMonotonic, func(ev *event) { ev.Bars[0].T = ev.Bars[0].T.Add(day) }},
		{"invalid OHLC", 5, truncated, func(ev *event) { ev.Bars[0].H = "0" }},
		{"overdraw", 153, negativeBalance, func(ev *event) { ev.Fills[0].Gross = big.NewRat(10001, 1) }},
		{"oversell", 163, negativeBalance, func(ev *event) { ev.Fills[0].Qty = big.NewRat(10000, 1) }},
		{"missing qty", 153, truncated, func(ev *event) { ev.Fills[0].Qty = nil }},
		{"missing fill", 153, conservationDrift, func(ev *event) { ev.Fills = nil }},
		{"dust", 153, conservationDrift, func(ev *event) { ev.Fills[0].DustUSD = add(ev.Fills[0].DustUSD, big.NewRat(1, 1e18)) }},
		{"sell fee", 163, conservationDrift, func(ev *event) { ev.Fills[0].FeeUSD = add(ev.Fills[0].FeeUSD, big.NewRat(1, 1e18)) }},
		{"balanced forgery", 153, conservationDrift, func(ev *event) {
			ev.Fills[0].FeeUSD = sub(ev.Fills[0].FeeUSD, big.NewRat(1, 1e18))
			ev.Fills[0].DustUSD = add(ev.Fills[0].DustUSD, big.NewRat(1, 1e18))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ev event
			if err := json.Unmarshal(lines[tc.n-1], &ev); err != nil {
				t.Fatal(err)
			}
			tc.edit(&ev)
			var buf bytes.Buffer
			buf.Write(bytes.Join(lines[:tc.n-1], nil))
			if err := json.NewEncoder(&buf).Encode(ev); err != nil {
				t.Fatal(err)
			}
			buf.Write(bytes.Join(lines[tc.n:], nil))
			expectJournalError(t, &buf, cfg, tc.n, tc.code)
		})
	}
}
