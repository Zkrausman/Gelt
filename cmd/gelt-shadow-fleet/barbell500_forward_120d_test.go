//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func inputs120d(t *testing.T, crash bool) ([]string, time.Time) {
	t.Helper()
	tape := forwardFixture(t, 130)
	// Session index 125 selects GLD. QQQ leads the next
	// morning, but the five-session position must last through Friday.
	tape.Bars["GLD"][124].Close = money.Int(110)
	end := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC)
	frames := make([]shadowfleet.CoinbaseFrame, 92)
	for i := range frames {
		f := daily734(end.AddDate(0, 0, i+1-len(frames)))
		p := fmt.Sprint(100 + i)
		if i >= 66 && i <= 70 {
			p = "160"
		}
		if crash && i == 90 {
			p = "10"
		}
		b := &f.Bars[0]
		b.O, b.H, b.L, b.C = p, p, p, p
		frames[i] = f
	}
	dir := collectorScratch(t)
	ep := digestFixture(t, dir, "etf.json", forwardJSON(t, tape))
	cp := digestFixture(t, dir, "crypto.json", forwardJSON(t, frames))
	return []string{"-etf-tape", ep, "-crypto-tape", cp}, end.Add(time.Hour)
}

func TestBarbellForward120dCLI(t *testing.T) {
	input, now := inputs120d(t, false)
	out := collectorScratch(t)
	args := slices.Concat([]string{"-op", barbellForwardOp, "-out", out, "-json"}, input)
	for _, extra := range [][]string{{"-strategy="}, {"-strategy", "120D"}, {"-strategy=120d", "-strategy=lowvol"}} {
		var buf bytes.Buffer
		if err := simulateBarbellForward(slices.Concat(args, extra), &buf, now); err == nil || buf.Len() != 0 {
			t.Fatal("accepted invalid strategy", extra)
		}
	}
	for _, tc := range []struct{ name, strategy, mode string }{
		{"barbell.120d.forward.json", "barbell500-120d-volcap-fixed", "fixed"},
		{"barbell.120d.invvol.forward.json", "barbell500-120d-volcap-invvol", "invvol"},
	} {
		flags := args
		if tc.mode == "invvol" {
			flags = append(flags, "-invvol")
		}
		legacy := runOperatorCLI(t, 0, flags...)
		if got := runOperatorCLI(t, 0, append(flags, "-strategy=lowvol")...); !bytes.Equal(legacy, got) {
			t.Fatal("changed default forward bytes")
		}
		stdout := runOperatorCLI(t, 0, append(flags, "-strategy=120d")...)
		path := filepath.Join(out, tc.name)
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 {
			t.Fatal(info, err)
		}
		raw, err := os.ReadFile(filepath.Clean(path))
		var r barbellReceipt
		if err != nil || !bytes.Equal(stdout, append(raw, '\n')) || json.Unmarshal(raw, &r) != nil ||
			r.Mode != tc.mode || r.Strategy != tc.strategy || r.ETFHeld != "GLD" || r.CryptoHeld != "BTC/USD" ||
			!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" ||
			!bytes.Contains(raw, []byte(`"denominator"`)) {
			t.Fatal(string(raw), err)
		}
		rows, err := r.episodes()
		if err != nil || len(rows) < 2 || !rows[1].Recovered || rows[1].DurationSessions != 6 {
			t.Fatal(rows, err)
		}
		var repeat bytes.Buffer
		if err := simulateBarbellForward(append(flags, "-strategy", "120d"), &repeat, now); err != nil || !bytes.Equal(stdout, repeat.Bytes()) {
			t.Fatal("failed to replace identical receipt", err)
		}
	}
	if files, err := os.ReadDir(out); err != nil || len(files) != 4 {
		t.Fatal("missing book or stray staging file", files, err)
	}
}
