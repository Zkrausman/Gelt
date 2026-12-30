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

func TestBatch48CLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{batch48Flag, "-etf-tape", "", "-coinbase-crypto-tape", "", "-alpaca-crypto-tape", ""}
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
	if _, err := barbell500.RankBufferScreen(args[2], args[4], args[6]); !errors.Is(err, barbell500.ErrRankParity) {
		t.Fatal("expected control parity refusal", err)
	}
	runManifest(t, 2, args...)
	runManifest(t, 2, append(slices.Clone(args), "-markdown")...)
	for _, bad := range [][]string{
		args[:5], {"--batch48-rank-buffer=true"}, {"bad", batch48Flag, "bad", "bad"},
		append(slices.Clone(args), "-top", "4"),
		append(slices.Clone(args[:5]), "-etf-tape", args[6]),
		append(slices.Clone(args[:6]), args[4]),
	} {
		if !batch48Requested(bad) || batch48(bad) != 2 {
			t.Fatal("malformed invocation", bad)
		}
	}
	for _, i := range []int{2, 4, 6} {
		tape := weeklyFixture(i != 2)
		for _, ts := range []int64{1757548800, 1757635200} {
			tape.Sessions[len(tape.Sessions)-1] = ts
			writeFixture(t, args[i], tape)
			if _, err := barbell500.RankBufferScreen(args[2], args[4], args[6]); err == nil || errors.Is(err, barbell500.ErrRankParity) {
				t.Fatal("bad prefix reached replay", i, err)
			}
			runManifest(t, 2, args...)
		}
		writeFixture(t, args[i], weeklyFixture(i != 2))
	}
}

func TestBatch48Rendering(t *testing.T) {
	t.Parallel()
	var report barbell500.RankBufferReport
	err := json.Unmarshal([]byte(`{"synthetic":true,"rules":["control_capped_core","hold_top2"],
 "rows":[{"id":"hold_top2","metrics":{"net_pct":"1/3","max_dd_pct":"0","etf_fees_usd":"0","total_fees_usd":"1/9"},
 "delta_vs_control":{"net_pct":"-1/7","max_dd_pct":"0","etf_fees_usd":"0"}}]}`), &report)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := writeBatch48(&output, report, true); err != nil ||
		!bytes.Contains(output.Bytes(), []byte("hold_top2 | 0.333333 | -0.142857 | 0.000000 | 0.000000 | —")) ||
		!bytes.Contains(output.Bytes(), []byte("Synthetic fixtures only")) {
		t.Fatal(err, output.String())
	}
	output.Reset()
	if err := writeBatch48(&output, report, false); err != nil || !json.Valid(output.Bytes()) ||
		!bytes.Contains(output.Bytes(), []byte(`"net_pct":"1/3"`)) {
		t.Fatal(err, output.String())
	}
}
