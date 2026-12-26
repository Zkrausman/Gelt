//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

// The breakout is deliberately too volatile for legacy VolCap. BTC
// reverses at close 56, while ETH still qualifies for an ordinary hold.
func signedForwardInputs(t *testing.T, exit string) ([]string, time.Time) {
	t.Helper()
	etf := forwardFixture(t, 130)
	for _, rows := range etf.Bars {
		for i := range rows {
			rows[i].Close = money.Int(100)
		}
	}
	end := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC)
	frames := make([]shadowfleet.CoinbaseFrame, 92)
	for i := range frames {
		f := daily734(end.AddDate(0, 0, i+1-len(frames)))
		btc, eth := &f.Bars[0], &f.Bars[1]
		if i >= 56 {
			btc.L, btc.C = "95", "95"
		}
		switch i {
		case 55:
			btc.C, eth.H, eth.C = "101", "140", "140"
		case 56:
			eth.H, eth.C = "141", "141"
		case 57:
			eth.O, eth.H, eth.L, eth.C = exit, exit, exit, exit
		}
		frames[i] = f
	}
	dir := collectorScratch(t)
	ep := digestFixture(t, dir, "etf.json", forwardJSON(t, etf))
	cp := digestFixture(t, dir, "crypto.json", forwardJSON(t, frames))
	return []string{"-etf-tape", ep, "-crypto-tape", cp}, end.Add(time.Hour)
}

func TestBarbellForwardSignedVarCLI(t *testing.T) {
	input, now := signedForwardInputs(t, "110")
	dir := collectorScratch(t)
	base := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, "-json"}, input)
	for _, flags := range [][]string{{"-strategy=signedvar"}, {"-strategy=120d-signedvar", "-strategy=lowvol-signedvar"}} {
		var out bytes.Buffer
		if err := simulateBarbellForward(slices.Concat(base, flags), &out, now); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid selector", flags)
		}
	}
	for _, tc := range []struct{ selector, name, strategy, mode string }{
		{"120d-signedvar", "barbell.120d.signedvar.forward.json", "barbell500-120d-signedvar-fixed", "fixed"},
		{"120d-signedvar", "barbell.120d.signedvar.invvol.forward.json", "barbell500-120d-signedvar-invvol", "invvol"},
		{"lowvol-signedvar", "barbell.lowvol.signedvar.forward.json", "barbell500-lowvol-signedvar-fixed", "fixed"},
		{"lowvol-signedvar", "barbell.lowvol.signedvar.invvol.forward.json", "barbell500-lowvol-signedvar-invvol", "invvol"},
	} {
		args := append(base, "-strategy="+tc.selector)
		if tc.mode == "invvol" {
			args = append(args, "-invvol")
		}
		stdout := runOperatorCLI(t, 0, args...)
		path := filepath.Join(dir, tc.name)
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 {
			t.Fatal(info, err)
		}
		raw, err := os.ReadFile(filepath.Clean(path))
		var r barbellReceipt
		if err != nil || !bytes.Equal(stdout, append(raw, '\n')) || json.Unmarshal(raw, &r) != nil ||
			r.Strategy != tc.strategy || r.Mode != tc.mode || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
			r.Status != "NOT_QUALIFIED" || r.CryptoHeld != "" || r.State != "active" {
			t.Fatal(string(raw), err)
		}
		rows, err := r.episodes()
		gross := money.Int(225).Quo(money.MustParse("1.0025"))
		want := money.Int(275).Add(gross.Mul(money.MustParse("1.10")).Mul(money.MustParse("0.9975")))
		if err != nil || r.Equity.String() != want.Fixed(2) || len(rows) != 1 || !rows[0].Recovered ||
			rows[0].TroughEquity.Decimal() != money.Int(275).Add(gross) || rows[0].DurationSessions != 2 {
			t.Fatal("signed exit or exact episode", r, err)
		}
		var repeat bytes.Buffer
		if err := simulateBarbellForward(args, &repeat, now); err != nil || !bytes.Equal(stdout, repeat.Bytes()) {
			t.Fatal("repeat changed receipt", err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 4 {
		t.Fatal(files, err)
	}
}

func TestBarbellForwardSignedVarETFClock(t *testing.T) {
	input, now := inputs120d(t, false)
	dir := collectorScratch(t)
	for _, tc := range []struct{ selector, held string }{{"120d-signedvar", "GLD"}, {"lowvol-signedvar", ""}} {
		args := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, "-json", "-strategy", tc.selector}, input)
		var out bytes.Buffer
		var r barbellReceipt
		if err := simulateBarbellForward(args, &out, now); err != nil || json.Unmarshal(out.Bytes(), &r) != nil ||
			r.ETFHeld != tc.held || r.CryptoHeld != "BTC/USD" {
			t.Fatal(tc, r, err)
		}
	}
}
