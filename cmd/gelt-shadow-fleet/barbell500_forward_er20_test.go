//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func publishER20(t *testing.T, dir string, input []string, now time.Time, inverse bool) []byte {
	t.Helper()
	args := slices.Concat([]string{"-op", barbellForwardOp, "-out", dir, "-strategy=er20-capped-core"}, input)
	name := "barbell.er20.cappedcore.forward.json"
	if inverse {
		args = append(args, "-invvol")
		name = "barbell.er20.cappedcore.invvol.forward.json"
	}
	var out bytes.Buffer
	if err := simulateBarbellForward(append(args, "-json"), &out, now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil || !bytes.Equal(out.Bytes(), append(slices.Clone(raw), '\n')) {
		t.Fatal("published bytes differ", name, err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0600 {
		t.Fatal(info, err)
	}
	out.Reset()
	if err := simulateBarbellForward(args, &out, now); err != nil || out.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(raw)) {
		t.Fatal("repeat drift", name, out.String(), err)
	}
	return raw
}

// Captured with books818 and the unmodified producers at a87e3a6.
// Pin actual private bytes, including the absence of ER-only fields.
func TestER20LegacyBytes(t *testing.T) {
	root, now, _ := books818(t)
	dir := filepath.Join(root, "barbell-forward")
	check := func() {
		t.Helper()
		for name, want := range map[string]string{
			"barbell.forward.json":                   "c15e487911c2e7cea068e6b54133b1feec8c10944f7a6205c3972c04055ddc01",
			"barbell.invvol.forward.json":            "d114c61d5e1591fcf4c9ed6349469bd29eceb1c11422863e83a0e217cab66152",
			"barbell.cappedcore.forward.json":        "7bbd5db0bb5914469772f296496da5b1279e8ef7bad4bb86ce98d3d23652eda8",
			"barbell.cappedcore.invvol.forward.json": "bc116e611b805b5687ca5956ef978905e997aa298f1d8aa8f8375459bb7ad437",
		} {
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != want {
				t.Fatal("legacy receipt drift", name, err)
			}
		}
	}
	check()
	for format, want := range map[string]string{
		"json": "b51b091583794c4e0236407cf959869eee2ccfa3cb8999537ea9b34819d4cfe2",
		"md":   "e9f7a86cf31a2d0ba73c056fbdf4c46bc6e098df6654738c92969f4ab0aacb7b",
	} {
		if got := fmt.Sprintf("%x", sha256.Sum256(digestOutput818(t, root, now, format))); got != want {
			t.Fatal("digest changed without ER20", format, got)
		}
	}
	input, _, _ := cappedInputs(t)
	for i, mode := range []string{"fixed", "invvol"} {
		raw := publishER20(t, dir, input, now, i == 1)
		var r barbellReceipt
		if err := json.Unmarshal(raw, &r); err != nil || r.Schema != "gelt.barbell.forward.v1" || r.Mode != mode ||
			r.Strategy != "barbell500-er20-capped-core-"+mode || r.State != "active" || !r.Tier3Locked ||
			r.Route != "ROUTE_SHADOW_ONLY" || r.Status != "NOT_QUALIFIED" || r.OwnerBTCFloor != "0.000207247" ||
			r.HardStopUSD != "425.00" || r.Reserve.String() != "50.00" || r.ETFCap.String() != "225.00" ||
			r.CryptoCap.String() != []string{"225.00", "150.00"}[i] || r.CryptoHeld != []string{"BTC/USD", ""}[i] ||
			r.BarsProcessed != 92 || r.ETFBarsProcessed != 130 || r.BreakerTrips != 0 {
			t.Fatal(string(raw), err)
		}
		if episodes, err := r.episodes(); err != nil || len(episodes) != 2-i || !episodes[0].Recovered {
			t.Fatal(episodes, err)
		}
	}
	check()
}

// On the last open a positive LowVol winner misses ER. A current close
// cannot rescue the trade. A one-dollar change to the prior close can.
func TestER20ForwardSelector(t *testing.T) {
	input, now, _ := cappedInputs(t)
	etf := forwardFixture(t, 130)
	for _, rows := range etf.Bars {
		for i := range rows {
			rows[i].Close = money.Int(100)
		}
	}
	gld := etf.Bars["GLD"]
	gld[127].Close, gld[128].Close, gld[129].Close = money.Int(90), money.Int(104), money.Int(200)
	for _, closeUSD := range []int64{104, 105} {
		gld[128].Close = money.Int(closeUSD)
		dir := collectorScratch(t)
		input[1] = digestFixture(t, collectorScratch(t), "macro.json", forwardJSON(t, etf))
		raw := publishER20(t, dir, input, now, false)
		var r barbellReceipt
		if err := json.Unmarshal(raw, &r); err != nil || (r.ETFHeld == "GLD") != (closeUSD == 105) {
			t.Fatal(closeUSD, string(raw), err)
		}
	}
	args := slices.Concat([]string{"-op", barbellLifecycleOp, "-strategy", er20Selector, "-receipts", collectorScratch(t)}, input)
	if _, err := barbellLifecycleArgs(args); err != errOperator {
		t.Fatal("companion leaked into lifecycle", err)
	}
}

func TestER20ForwardAppendAndRollback(t *testing.T) {
	input, now, frames := cappedInputs(t)
	dir := collectorScratch(t)
	short := slices.Clone(input)
	short[3] = digestFixture(t, collectorScratch(t), "prefix.json", forwardJSON(t, frames[:91]))
	publishER20(t, dir, short, now, true)
	current := publishER20(t, dir, input, now, true)
	args := []string{"-op", barbellForwardOp, "-out", dir, "-strategy", er20Selector, "-invvol"}
	if err := simulateBarbellForward(slices.Concat(args, short), io.Discard, now); err == nil {
		t.Fatal("accepted shorter history")
	}
	altered := slices.Clone(input)
	altered[3] = digestFixture(t, collectorScratch(t), "changed.json", append(forwardJSON(t, frames), '\n'))
	if err := simulateBarbellForward(slices.Concat(args, altered), io.Discard, now); err == nil {
		t.Fatal("accepted same-date hash change")
	}
	after, err := os.ReadFile(filepath.Clean(filepath.Join(dir, selectForwardBook(er20Selector, true).name)))
	if err != nil || !bytes.Equal(current, after) {
		t.Fatal("overwrote prior receipt", err)
	}
}

func TestER20ForwardWarmup(t *testing.T) {
	e := forwardFixture(t, 2)
	now := e.AsOf.AddDate(0, 0, 1)
	end := now.Truncate(24 * time.Hour)
	frames := []shadowfleet.CoinbaseFrame{daily734(end.AddDate(0, 0, -1)), daily734(end)}
	dir := collectorScratch(t)
	args := []string{"-etf-tape", digestFixture(t, dir, "macro.json", forwardJSON(t, e)),
		"-crypto-tape", digestFixture(t, dir, "frames.json", forwardJSON(t, frames))}
	raw := publishER20(t, dir, args, now, true)
	var r barbellReceipt
	if err := json.Unmarshal(raw, &r); err != nil || r.State != "warmup" || r.Equity.String() != "500.00" ||
		r.BarsProcessed != 2 || r.ETFBarsProcessed != 2 || r.AsOf != end || r.DrawdownEpisodes != "[]" {
		t.Fatal(string(raw), err)
	}
}

func TestER20FirstOpenReceipt(t *testing.T) {
	e := forwardFixture(t, 122)
	first := e.Bars["GLD"][121].At.UTC().Truncate(24 * time.Hour)
	now := first.Add(25 * time.Hour)
	dir := collectorScratch(t)
	args := []string{"-etf-tape", digestFixture(t, dir, "macro.json", forwardJSON(t, e)),
		"-crypto-tape", digestFixture(t, dir, "frames.json", forwardJSON(t, []shadowfleet.CoinbaseFrame{daily734(first.Add(24 * time.Hour))}))}
	raw := publishER20(t, dir, args, now, true)
	var r barbellReceipt
	if err := json.Unmarshal(raw, &r); err != nil || r.ETFHeld != "GLD" || r.Equity.String() != "499.89" || r.BarsProcessed != 1 {
		t.Fatal(string(raw), err)
	}
	rows, err := r.episodes()
	if err != nil || len(rows) != 1 || rows[0].PeakDate != first.Format(time.DateOnly) || rows[0].DurationSessions != 0 ||
		rows[0].PeakToTroughSessions != 0 || rows[0].Recovered {
		t.Fatal(rows, err)
	}
	r.OwnerBTCFloor = ""
	if _, err := r.episodes(); err == nil {
		t.Fatal("accepted same-session legacy episode")
	}
}
