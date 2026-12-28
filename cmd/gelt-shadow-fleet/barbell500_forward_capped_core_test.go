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

const cappedFlag = "-strategy=lowvol-capped-core"

// Move the quiet ETH breakout closer to the last open so that the
// control still sees crypto volatility when the receipt is published.
func cappedInputs(t *testing.T) ([]string, time.Time, []shadowfleet.CoinbaseFrame) {
	t.Helper()
	input, now := conjunctionInputs(t, "110")
	raw, err := os.ReadFile(filepath.Clean(input[3]))
	var frames []shadowfleet.CoinbaseFrame
	if err != nil || json.Unmarshal(raw, &frames) != nil {
		t.Fatal(err)
	}
	for i := len(frames) - 1; i >= 55; i-- {
		for j, b := range frames[i-25].Bars {
			to := &frames[i].Bars[j]
			to.O, to.H, to.L, to.C = b.O, b.H, b.L, b.C
		}
	}
	// A second breakout fits the fixed budget. At $150 including
	// fees the InvVol sleeve cannot meet the $150 gross entry floor.
	frames[90].Bars[0].H, frames[90].Bars[0].C = "105", "105"
	input[3] = digestFixture(t, filepath.Dir(input[3]), "late.json", forwardJSON(t, frames))
	return input, now, frames
}

func TestBarbellForwardCappedCoreCLI(t *testing.T) {
	input, now, frames := cappedInputs(t)
	dir := collectorScratch(t)
	base := slices.Concat([]string{"-op", barbellForwardOp, "-json", "-out", dir, cappedFlag}, input)
	for i, name := range []string{"barbell.cappedcore.forward.json", "barbell.cappedcore.invvol.forward.json"} {
		args := slices.Clone(base)
		mode, crypto := "fixed", "225.00"
		if i == 1 {
			args = append(args, "-invvol")
			mode, crypto = "invvol", "150.00"
		}
		stdout := runOperatorCLI(t, 0, args...)
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0600 {
			t.Fatal(info, err)
		}
		raw, err := os.ReadFile(filepath.Clean(path))
		var r barbellReceipt
		if err != nil || !bytes.Equal(stdout, append(raw, '\n')) || json.Unmarshal(raw, &r) != nil ||
			r.Strategy != "barbell500-lowvol-capped-core-"+mode || r.Mode != mode || r.State != "active" ||
			r.ETFCap.String() != "225.00" || r.CryptoCap.String() != crypto || r.Reserve.String() != "50.00" ||
			!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" {
			t.Fatal(string(raw), err)
		}
		rows, err := r.episodes()
		gross := money.Int(225).Quo(money.MustParse("1.0025"))
		if err != nil || len(rows) != 2-i || r.CryptoHeld != []string{"BTC/USD", ""}[i] ||
			!rows[0].Recovered || rows[0].TroughEquity.Decimal() != money.Int(275).Add(gross) {
			t.Fatal(rows, err)
		}
		var out bytes.Buffer
		if err := simulateBarbellForward(args, &out, now); err != nil || !bytes.Equal(out.Bytes(), stdout) {
			t.Fatal("repeat drift", err)
		}
		bad := slices.Clone(args)
		bad[len(base)-1] = digestFixture(t, collectorScratch(t), "short.json", forwardJSON(t, frames[1:]))
		out.Reset()
		if err := simulateBarbellForward(bad, &out, now); err == nil || out.Len() != 0 {
			t.Fatal("accepted truncation")
		}
		if after, err := os.ReadFile(filepath.Clean(path)); err != nil || !bytes.Equal(after, raw) {
			t.Fatal("changed prior receipt", err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestBarbellCappedCoreBudgetIdentity(t *testing.T) {
	input, now, _ := cappedInputs(t)
	dir := collectorScratch(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, selector := range []string{"lowvol-capped-core", "lowvol-conjunction"} {
		args := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, "-invvol", "-strategy", selector}, input)
		var out bytes.Buffer
		if err := simulateBarbellForward(args, &out, now); err != nil {
			t.Fatal(err)
		}
		name := selectForwardBook(selector, true).name
		r, _, err := readBarbellForward(root, name)
		want, other := "300.00", int64(225)
		if selector == "lowvol-capped-core" {
			want, other = "225.00", 300
		}
		if err != nil || r.CryptoCap.String() != "150.00" || r.ETFCap.String() != want {
			t.Fatal(selector, r, err)
		}
		// Swap only the ETF budget. A legacy receipt must still total
		// $450 and capped core must never admit the uncut proposal.
		r.ETFCap, err = money.NewWireDecimal(money.Int(other), 2)
		if err != nil {
			t.Fatal(err)
		}
		digestFixture(t, dir, name, forwardJSON(t, r))
		out.Reset()
		if err := simulateBarbellForward(args, &out, now); err == nil || out.Len() != 0 {
			t.Fatal("replaced invalid prior budget", selector)
		}
	}
}
