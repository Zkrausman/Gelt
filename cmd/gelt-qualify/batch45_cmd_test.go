//go:build legacy_batches

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestBatch45CLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{batch45Flag, "-etf-tape", "", "-coinbase-crypto-tape", "", "-alpaca-crypto-tape", ""}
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
	// This pinned synthetic weekend shock changes the liquidation date
	// under immediate breaker enforcement. Both formats must fail closed.
	if _, err := barbell500.EfficiencyVetoScreen(args[2], args[4], args[6]); !errors.Is(err, barbell500.ErrEfficiencyParity) {
		t.Fatal("expected control parity refusal", err)
	}
	runManifest(t, 2, args...)
	runManifest(t, 2, append(slices.Clone(args), "-markdown")...)
	plateau := append(slices.Clone(args), "-plateau")
	if _, err := barbell500.EfficiencyPlateauScreen(args[2], args[4], args[6]); !errors.Is(err, barbell500.ErrEfficiencyParity) {
		t.Fatal("plateau control parity", err)
	}
	runManifest(t, 2, plateau...)
	runManifest(t, 2, append(slices.Clone(plateau), "-markdown")...)
	for _, bad := range [][]string{
		{"-plateau"}, {"-plateau=true"}, append(slices.Clone(plateau), "-plateau"),
		append(slices.Clone(plateau), "-period", "21"), append(slices.Clone(args), "--plateau"),
		args[:5], {"--batch45-efficiency-veto=true"}, {"bad", batch45Flag, "bad", "bad"},
		append(slices.Clone(args), "-minimum", "0.40"),
		append(slices.Clone(args[:5]), "-etf-tape", args[6]),
		append(slices.Clone(args[:6]), args[4]),
	} {
		if !batch45Requested(bad) || batch45(bad) != 2 {
			t.Fatal("malformed invocation", bad)
		}
	}
	for _, i := range []int{2, 4, 6} {
		tape := weeklyFixture(i != 2)
		for _, ts := range []int64{1757548800, 1757635200} {
			tape.Sessions[len(tape.Sessions)-1] = ts
			writeFixture(t, args[i], tape)
			if _, err := barbell500.EfficiencyVetoScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrEfficiencyParity) {
				t.Fatal("bad prefix reached replay", i, err)
			}
			runManifest(t, 2, args...)
			if _, err := barbell500.EfficiencyPlateauScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrEfficiencyParity) {
				t.Fatal("plateau accepted invalid prefix", i, err)
			}
			runManifest(t, 2, plateau...)
		}
		writeFixture(t, args[i], weeklyFixture(i != 2))
	}
}

func TestBatch45Rendering(t *testing.T) {
	t.Parallel()
	var report barbell500.EfficiencyReport
	err := json.Unmarshal([]byte(`{"synthetic":true,"rules":[{"id":"a","minimum_er20":0.2}],
 "rows":[{"id":"a","metrics":{"net_pct":"1/3","max_dd_pct":"0","etf_fees_usd":"0"},
 "delta_vs_control":{"net_pct":"-1/7","max_dd_pct":"0","etf_fees_usd":"0"}}]}`), &report)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := writeBatch45(&output, report, true); err != nil ||
		!bytes.Contains(output.Bytes(), []byte("0.20 | 0.333333 | -0.142857 | 0.000000 | 0.000000 | —")) ||
		!bytes.Contains(output.Bytes(), []byte("Synthetic fixtures only")) {
		t.Fatal(err, output.String())
	}
	output.Reset()
	if err := writeBatch45(&output, report, false); err != nil || !json.Valid(output.Bytes()) ||
		!bytes.Contains(output.Bytes(), []byte(`"net_pct":"1/3"`)) {
		t.Fatal(err, output.String())
	}
}

func TestERPlateauRendering(t *testing.T) {
	t.Parallel()
	var report barbell500.EfficiencyPlateauReport
	err := json.Unmarshal([]byte(`{"synthetic":true,"rules":[{"id":"er15_020","changes":15,"minimum_er":0.20}],
 "rows":[{"venue":"etf_only","stress":2,"id":"er15_020","metrics":{"net_pct":"1/3","max_dd_pct":"1","etf_fees_usd":"2"},
 "delta_vs_control":{"net_pct":"1/7","max_dd_pct":"-1/4"},"delta_vs_center":{"net_pct":"-1/3","max_dd_pct":"0"}}],
 "venue_concordance":[{"id":"er15_020","same_net_direction":true}]}`), &report)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := writePlateau(&output, report, true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Synthetic fixtures only", "er15_020 | 15 | 0.20 | 1/9 | 1/9 | 1/9 | 1/3 | 0/3",
		"2022 | 2× | er15_020 | 0.333333 | 1.000000 | — | 0.142857 | -0.250000 | -0.333333 | 0.000000"} {
		if !bytes.Contains(output.Bytes(), []byte(want)) {
			t.Fatal(want, output.String())
		}
	}
	output.Reset()
	if err := writePlateau(&output, report, false); err != nil || !json.Valid(output.Bytes()) ||
		!bytes.Contains(output.Bytes(), []byte(`"net_pct":"-1/3"`)) {
		t.Fatal(err, output.String())
	}
}
