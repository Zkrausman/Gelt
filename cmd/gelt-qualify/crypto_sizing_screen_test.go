//go:build legacy_batches

package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"gelt/internal/barbell500"
)

func TestSizingCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{sizingFlag, "-etf-tape", "", "-coinbase-crypto-tape", "", "-alpaca-crypto-tape", ""}
	for k, name := range []string{"macro", "coinbase", "alpaca"} {
		tape := weeklyFixture(k != 0)
		raw, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("%s/%s-%x.json", dir, name, sha256.Sum256(raw))
		writeFixture(t, path, tape)
		args[2*k+2] = path
	}
	// The only synthetic export triplet permitted by readSwitchInputs
	// breaches on a weekend. Never print a divergent reference account.
	if _, err := barbell500.CryptoSizingScreen(args[2], args[4], args[6]); !errors.Is(err, barbell500.ErrCompressionParity) {
		t.Fatal("expected control parity refusal", err)
	}
	runManifest(t, 2, args...)
	runManifest(t, 2, append(slices.Clone(args), "-markdown")...)
	for _, bad := range [][]string{
		args[:5], append(slices.Clone(args), "-window", "20"),
		append(slices.Clone(args[:5]), "-etf-tape", args[6]),
		{"bad", sizingFlag, "bad", "bad"}, {"--crypto-sizing-screen=true"},
		append(slices.Clone(args[:6]), args[4]),
	} {
		if !sizingRequested(bad) || cryptoSizing(bad) != 2 {
			t.Fatal("malformed selector", bad)
		}
	}
	for _, k := range []int{2, 4, 6} {
		bad := slices.Clone(args)
		for _, path := range []string{dir + "/SEALED-HOLDOUT-X/macro.json", dir + "/../macro.json", dir + "/trainval-coinbase-1d"} {
			bad[k] = path
			if cryptoSizing(bad) != 2 {
				t.Fatal("unsafe path", path)
			}
		}
		tape := weeklyFixture(k != 2)
		tape.Sessions[len(tape.Sessions)-1] = 1757548800
		writeFixture(t, args[k], tape)
		if _, err := barbell500.CryptoSizingScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrCompressionParity) {
			t.Fatal("late calendar reached scoring", k, err)
		}
		writeFixture(t, args[k], weeklyFixture(k != 2))
	}
	// Change one price without changing the pinned size or calendar.
	tape := weeklyFixture(true)
	tape.Bars["BTC/USD"][0][0] = "101"
	writeFixture(t, args[6], tape)
	if _, err := barbell500.CryptoSizingScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrCompressionParity) {
		t.Fatal("payload pin bypassed", err)
	}
}

func TestSizingSelectorAndMarkdown(t *testing.T) {
	if sizingRequested([]string{compressionFlag}) || sizingRequested([]string{"-crypto-sizing-screen-extra"}) {
		t.Fatal("hijacked another operation")
	}
	var report barbell500.CryptoSizingReport
	const fixture = `{"synthetic":true,"status":"NOT_QUALIFIED","route":"ROUTE_SHADOW_ONLY","tier3_locked":true,
		"rows":[{"venue":"coinbase","stress":2,"id":"control_fixed_225","metrics":{"net_pct":"0.000000000001"}}]}`
	if err := json.Unmarshal([]byte(fixture), &report); err != nil {
		t.Fatal(err)
	}
	md := sizingMarkdown(report)
	if md != sizingMarkdown(report) {
		t.Fatal("unstable markdown")
	}
	for _, part := range []string{"Synthetic fixtures only", "NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", "tier3_locked: true", "coinbase | 2× | control_fixed_225 | 0.000000000001"} {
		if !strings.Contains(md, part) {
			t.Fatal(part)
		}
	}
}
