package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/observer"
	"gelt/internal/shadowfleet"
)

// Freeze independently specified warmup receipts across the July 3 half
// day, Independence Day and weekend. Only the crypto clock advances.
func frozenParity(t *testing.T, future bool) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("audit.json", []byte(`{"schema":"gelt.synthetic.shadow-parity.v1","first_as_of":"2025-07-04","last_as_of":"2025-07-06","owner_btc_floor":"0.000207247","route":"ROUTE_SHADOW_ONLY","tier3_locked":true}`))
	first := time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC)
	tape := etfshadow.Tape{AsOf: first.Add(-7 * time.Hour), Tier3Locked: true, Calendar: etfshadow.Calendar, Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{}}
	for _, s := range etfshadow.Symbols() {
		tape.Bars[s] = []etfshadow.Bar{{At: first.Add(-20 * time.Hour), Open: money.Int(100), Close: money.Int(100)}}
	}
	etf, err := json.Marshal(tape)
	if err != nil {
		t.Fatal(err)
	}
	var crypto []byte
	for i := range 3 {
		at := first.AddDate(0, 0, i)
		day := at.Format(time.DateOnly)
		if err := os.Mkdir(filepath.Join(dir, day), 0700); err != nil {
			t.Fatal(err)
		}
		received := at.Add(time.Minute)
		if future && i == 0 {
			received = time.Date(2025, 9, 10, 0, 1, 0, 0, time.UTC)
		}
		f := shadowfleet.CoinbaseFrame{At: at}
		for _, s := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
			f.Bars = append(f.Bars, shadowfleet.CoinbaseBar{
				Bar:       shadowfleet.Bar{Symbol: s, T: at.AddDate(0, 0, -1), O: "100", H: "101", L: "99", C: "100", V: "2"},
				Timeframe: "1d", Closed: true, Provenance: "coinbase-exchange received_at=" + received.Format(time.RFC3339),
			})
		}
		line, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		crypto = append(append(crypto, line...), '\n')
		write(day+"/crypto.json", crypto)
		write(day+"/etf.json", etf)
		for _, b := range []struct{ name, strategy, mode string }{
			{"barbell.forward.json", "barbell500-volcap-lowvol", "fixed"},
			{"barbell.invvol.forward.json", "barbell500-volcap-lowvol-invvol", "invvol"},
			{"barbell.cappedcore.forward.json", "barbell500-lowvol-capped-core-fixed", "fixed"},
			{"barbell.cappedcore.invvol.forward.json", "barbell500-lowvol-capped-core-invvol", "invvol"},
		} {
			raw := fmt.Sprintf(`{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":"%x","etf_tape_sha256":"%x","strategy":"%s","mode":"%s","state":"warmup","as_of":"%sT00:00:00Z","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","equity":"500.00","reserve_cash":"50.00","etf_cap":"225.00","crypto_cap":"225.00","max_dd_pct":"0.000000","breaker_trips":0,"etf_held":"","crypto_held":"","bars_processed":%d,"etf_bars_processed":1,"crypto_first_date":"2025-07-03T00:00:00Z","etf_first_date":"2025-07-03T00:00:00Z","drawdown_episodes":[]}`,
				sha256.Sum256(crypto), sha256.Sum256(etf), b.strategy, b.mode, day, i+1)
			write(day+"/"+b.name, []byte(raw))
		}
	}
	return dir
}

func TestShadowParityCLI(t *testing.T) {
	dir := frozenParity(t, false)
	var out bytes.Buffer
	call := func(extra ...string) error {
		out.Reset()
		return run(append([]string{"-shadow-parity-audit", dir}, extra...), nil, &out, nil)
	}
	var r observer.ShadowParity
	if err := call(); err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Verdict != "PASS" ||
		r.Coverage != "daily" || r.Checkpoints != 3 || r.Receipts != 12 || r.Drift != "0.000000" ||
		r.Floor != "0.000207247" || !r.Locked || r.Route != "ROUTE_SHADOW_ONLY" {
		t.Fatal(err, out.String())
	}
	first := out.String()
	t.Log(first)
	if call() != nil || first != out.String() || call("--markdown") != nil || !strings.Contains(out.String(), "matched checkpoints 3") {
		t.Fatal(out.String())
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	const path = "2025-07-05/barbell.cappedcore.invvol.forward.json"
	data, err := root.ReadFile(path)
	if err != nil || root.WriteFile(path, bytes.Replace(data, []byte("500.00"), []byte("500.01"), 1), 0600) != nil {
		t.Fatal("mutation")
	}
	if call() == nil || !strings.Contains(out.String(), "equity_drift") || !strings.Contains(out.String(), "2025-07-05") {
		t.Fatal(out.String())
	}
	if call("--terminal-only") != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Verdict != "TERMINAL_MATCH" ||
		r.Coverage != "terminal_only" || r.Checkpoints != 1 || r.ReplayBars != 3 || r.Receipts != 4 {
		t.Fatal(out.String())
	}
	if root.Remove(path) != nil || call("--markdown") == nil || !strings.Contains(out.String(), "missing_receipt") {
		t.Fatal(out.String())
	}
	if call("--markdown", "--markdown") == nil || call("--unknown") == nil {
		t.Fatal("invalid flags accepted")
	}
}

func TestShadowParityFiles(t *testing.T) {
	dir := frozenParity(t, false)
	reject := func(path string) {
		var out bytes.Buffer
		if run([]string{"-shadow-parity-audit", path}, nil, &out, nil) == nil || !strings.Contains(out.String(), `"verdict":"FAIL"`) ||
			strings.Contains(out.String(), dir) {
			t.Fatal(out.String())
		}
	}
	link := filepath.Join(t.TempDir(), "alias")
	if os.Symlink(dir, link) != nil {
		t.Fatal("symlink")
	}
	reject(link)
	path := filepath.Join(dir, "2025-07-04", "crypto.json")
	if os.Rename(path, path+".orig") != nil || os.Symlink("crypto.json.orig", path) != nil {
		t.Fatal("symlink")
	}
	reject(dir)
	if os.Remove(path) != nil || os.Link(path+".orig", path) != nil {
		t.Fatal("hard link")
	}
	reject(dir)
	if os.Remove(path) != nil || syscall.Mkfifo(path, 0600) != nil {
		t.Fatal("fifo")
	}
	reject(dir)
}

// All four receipts have the correct hashes of the altered tapes.
func TestShadowParityFutureProvenance(t *testing.T) {
	dir := frozenParity(t, true)
	var out bytes.Buffer
	err := run([]string{"-shadow-parity-audit", dir}, nil, &out, nil)
	if err == nil || !strings.Contains(out.String(), "invalid_tape") || !strings.Contains(out.String(), "2025-07-04") {
		t.Fatal(err, out.String())
	}
}
