//go:build legacy_batches

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"

	"gelt/internal/barbell500"
)

func vetoCrisisFixture(t *testing.T) ([]string, func(int64)) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root := dir + "/crisis"
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{vetoCrisisFlag, "-crisis-etf-tape", root, "-etf-tape", dir + "/macro.json",
		"-coinbase-crypto-tape", dir + "/coinbase.json", "-alpaca-crypto-tape", dir + "/alpaca.json"}
	e, c := manifestFixture(false), manifestFixture(true)
	// One eligible equity winner with SPY exactly at its mean.
	e.Bars["QQQ"][300][1] = "110"
	writeFixture(t, args[4], e)
	writeFixture(t, args[6], c)
	writeFixture(t, args[8], c)
	funds := []string{"GLD", "SHY", "IEF", "UUP"}
	pins := map[string]string{}
	header := map[string]any{"schema": "gelt.crisis-etf-synthetic.v1", "holdout_materialized": false,
		"end": 1757548800, "end_exclusive_utc": "2025-09-11T00:00:00Z", "sessions": e.Sessions, "symbols": funds, "trainval": pins}
	put := func(name string, last int64) {
		t.Helper()
		var bars []map[string]any
		for i, ts := range e.Sessions {
			if i == len(e.Sessions)-1 {
				ts = last
			}
			close := "100"
			if name == "UUP" && i == 300 {
				close = "105"
			}
			bars = append(bars, map[string]any{"ts": ts, "o": "100", "h": "105", "l": "100", "c": close, "v": "1"})
		}
		payload := map[string]any{"symbol": name, "venue": "alpaca-etf", "bars": bars}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		pins[name] = fmt.Sprintf("%x", sha256.Sum256(raw))
		writeFixture(t, root+"/"+pins[name]+".json", payload)
		writeFixture(t, root+"/manifest.json", header)
	}
	for _, name := range funds {
		put(name, e.Sessions[len(e.Sessions)-1])
	}
	return args, func(ts int64) { put("UUP", ts) }
}

func TestVetoCrisisCLI(t *testing.T) {
	args, _ := vetoCrisisFixture(t)
	raw := runManifest(t, 0, args...)
	var r barbell500.VetoCrisisReport
	if json.Unmarshal(raw, &r) != nil || r.Schema != "gelt.batch43.veto-crisis-overlay.v1" || !r.Synthetic || !r.Locked ||
		r.Holdout || !r.EnforceBreaker || r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Width != 4 || len(r.Rows) != 36 || len(r.Tapes) != 4 || r.CumulativeDSR != nil || r.Allocator != "fixed_25bp" {
		t.Fatal("invalid receipt")
	}
	ids := []string{"control_cash_0pct", "veto_gld_only", "veto_uup_only", "veto_gld_uup_mom60"}
	for i, row := range r.Rows {
		if row.ID != ids[i%4] || row.Stress != int64(i/4%3+1) || row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] ||
			row.Trips != 0 || len(row.Metrics) != 11 || len(row.Exact) != len(row.Metrics) {
			t.Fatal("row identity", i, row)
		}
		if i < 12 && (row.Vetoes != 1 || row.Gold != []int{0, 1, 0, 0}[i%4] || row.Dollar != []int{0, 0, 1, 1}[i%4] || row.Sides[1] != 0) {
			t.Fatal("parking outside equity veto", i, row)
		}
		if i >= 12 && (row.Bars != 921 || row.Vetoes != 0 || row.Last != "2025-09-10" || row.Metrics["delta_net_pp"].String() != "0.000000000000") {
			t.Fatal("no winner must stay cash", i, row)
		}
		for key, w := range row.Metrics {
			pair := row.Exact[key]
			q, ok := new(big.Rat).SetString(pair[0] + "/" + pair[1])
			if !ok || q.FloatString(12) != w.String() {
				t.Fatal("lossy metric", i, key)
			}
		}
	}
	if !bytes.Equal(raw, runManifest(t, 0, args...)) {
		t.Fatal("non-deterministic JSON")
	}
	md := string(runManifest(t, 0, append(slices.Clone(args), "-markdown")...))
	if !strings.Contains(md, "Synthetic fixtures only") || !strings.Contains(md, "NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true") ||
		strings.Count(md, ids[3]) != 9 || strings.Contains(md, "/tmp/") {
		t.Fatal("invalid markdown")
	}
}

func TestVetoCrisisRefusals(t *testing.T) {
	args, replaceUUP := vetoCrisisFixture(t)
	for _, bad := range [][]string{args[:7], append(slices.Clone(args), "-tune", "1"),
		append(slices.Clone(args[:7]), "-etf-tape", args[4]), {"x", vetoCrisisFlag + "=1", "y", "z"},
		append([]string{"-" + vetoCrisisFlag}, args[1:]...)} {
		if !vetoCrisisRequested(bad) || vetoCrisisScreen(bad) != 2 {
			t.Fatal("accepted invalid flags")
		}
	}
	for _, i := range []int{2, 4, 6, 8} {
		bad := slices.Clone(args)
		bad[i] = "/tmp/SEALED-HOLDOUT-synthetic/alias"
		runManifest(t, 2, bad...)
	}
	for _, i := range []int{4, 6, 8} {
		tape := manifestFixture(i != 4)
		tape.Sessions[len(tape.Sessions)-1] = 1757548800
		writeFixture(t, args[i], tape)
		runManifest(t, 2, args...)
		writeFixture(t, args[i], manifestFixture(i != 4))
	}
	for _, ts := range []int64{1757548800, 1757635200} {
		replaceUUP(ts)
		runManifest(t, 2, args...)
	}
}
