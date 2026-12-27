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

// Use the same invented prices as the signed-only CLI except for a
// quiet initial ETH breakout. BTC then closes the gate at open 57.
func conjunctionInputs(t *testing.T, exit string) ([]string, time.Time) {
	t.Helper()
	input, now := signedForwardInputs(t, exit)
	raw, err := os.ReadFile(filepath.Clean(input[3]))
	var frames []shadowfleet.CoinbaseFrame
	if err != nil || json.Unmarshal(raw, &frames) != nil || len(frames) != 92 {
		t.Fatal(err)
	}
	frames[55].Bars[1].H, frames[55].Bars[1].C = "105", "105"
	input[3] = digestFixture(t, filepath.Dir(input[3]), "quiet.json", forwardJSON(t, frames))
	return input, now
}

func TestBarbellForwardConjunctionCLI(t *testing.T) {
	input, now := conjunctionInputs(t, "110")
	dir := collectorScratch(t)
	for _, plan := range []string{"120d", "lowvol"} {
		for _, mode := range []string{"fixed", "invvol"} {
			args := slices.Concat([]string{"-op", barbellForwardOp, "-json", "-out", dir, "-strategy", plan + "-conjunction"}, input)
			name := "barbell." + plan + ".conjunction"
			if mode == "invvol" {
				args = append(args, "-invvol")
				name += ".invvol"
			}
			name += ".forward.json"
			stdout := runOperatorCLI(t, 0, args...)
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if err != nil || info.Mode() != 0600 {
				t.Fatal(info, err)
			}
			raw, err := os.ReadFile(filepath.Clean(path))
			var r barbellReceipt
			if err != nil || !bytes.Equal(stdout, append(raw, '\n')) || json.Unmarshal(raw, &r) != nil ||
				r.Strategy != "barbell500-"+plan+"-signedvar-volcap-"+mode || r.Mode != mode ||
				!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" ||
				r.CryptoHeld != "" || r.State != "active" {
				t.Fatal(string(raw), err)
			}
			rows, err := r.episodes()
			gross := money.Int(225).Quo(money.MustParse("1.0025"))
			want := money.Int(275).Add(gross.Mul(money.MustParse("1.10")).Mul(money.MustParse("0.9975")))
			if err != nil || r.Equity.String() != want.Fixed(2) || len(rows) != 1 || !rows[0].Recovered ||
				rows[0].TroughEquity.Decimal() != money.Int(275).Add(gross) || rows[0].DurationSessions != 2 {
				t.Fatal("exit or exact trough", r, err)
			}
			var repeat bytes.Buffer
			if err := simulateBarbellForward(args, &repeat, now); err != nil || !bytes.Equal(repeat.Bytes(), stdout) {
				t.Fatal("receipt drift", err)
			}
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 4 {
		t.Fatal(files, err)
	}
}

func TestBarbellConjunctionDistinctSelectors(t *testing.T) {
	input, now := signedForwardInputs(t, "110")
	dir := collectorScratch(t)
	for _, plan := range []string{"120d", "lowvol"} {
		for _, suffix := range []string{"", "-signedvar", "-conjunction"} {
			var out bytes.Buffer
			var r barbellReceipt
			args := slices.Concat([]string{"-op", barbellForwardOp, "-json", "-out", dir, "-strategy", plan + suffix}, input)
			if err := simulateBarbellForward(args, &out, now); err != nil || json.Unmarshal(out.Bytes(), &r) != nil ||
				(r.Equity.String() == "500.00") != (suffix != "-signedvar") {
				t.Fatal("volatile entry or legacy drift", plan, suffix, r, err)
			}
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 6 {
		t.Fatal("strategy collision", files, err)
	}
}
