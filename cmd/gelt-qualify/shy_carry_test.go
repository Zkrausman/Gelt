//go:build legacy_batches

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestShyCarryCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root := dir + "/crisis"
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	macro, cb, ap := dir+"/macro.json", dir+"/coinbase.json", dir+"/alpaca.json"
	args := []string{shyFlag, "-crisis-etf-tape", root, "-etf-tape", macro, "-coinbase-crypto-tape", cb, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[:7], append(slices.Clone(args), "-confirm", "2"), append(slices.Clone(args[:7]), "-etf-tape", ap),
		append([]string{"-" + shyFlag}, args[1:]...), {"a", "b", shyFlag + "=1", "c"}, append(slices.Clone(args[:8]), cb)} {
		if !shyRequested(bad) || shyCarryScreen(bad) != 2 {
			t.Fatal("accepted", bad)
		}
	}
	e, c := manifestFixture(false), manifestFixture(true)
	writeFixture(t, macro, e)
	writeFixture(t, cb, c)
	writeFixture(t, ap, c)
	funds := []string{"GLD", "SHY", "IEF", "UUP"}
	pins := map[string]string{}
	var bars []map[string]any
	for _, ts := range e.Sessions {
		bars = append(bars, map[string]any{"ts": ts, "o": "100", "h": "100", "l": "100", "c": "100", "v": "1"})
	}
	header := map[string]any{"schema": "gelt.crisis-etf-synthetic.v1", "holdout_materialized": false, "end": 1757548800,
		"end_exclusive_utc": "2025-09-11T00:00:00Z", "sessions": e.Sessions, "symbols": funds, "trainval": pins}
	put := func(s string) {
		t.Helper()
		payload := map[string]any{"symbol": s, "venue": "alpaca-etf", "bars": bars}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		pins[s] = fmt.Sprintf("%x", sha256.Sum256(raw))
		writeFixture(t, root+"/"+pins[s]+".json", payload)
		writeFixture(t, root+"/manifest.json", header)
	}
	for _, s := range funds {
		put(s)
	}
	var r barbell500.ShyCarryReport
	if json.Unmarshal(runManifest(t, 0, args...), &r) != nil || r.Schema != "gelt.batch40.shy-carry.v1" || !r.Synthetic || r.Holdout ||
		!r.Locked || r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" || len(r.Tapes) != 4 || r.Width != 4 || len(r.Rows) != 36 {
		t.Fatal("invalid receipt")
	}
	ids := []string{"idle_cash_0pct", "shy_on_veto_immediate", "shy_on_veto_confirm_3d", "shy_on_veto_confirm_5d"}
	for i, row := range r.Rows {
		if row.ID != ids[i%4] || row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] || row.Stress != int64(i/4%3+1) ||
			i >= 12 && row.Bars != 921 || len(row.Exact) != 6 || len(row.Delta) != 7 || row.Metrics["idle_pct"] == nil || row.Trips != 0 {
			t.Fatal(i, row)
		}
		if i%4 == 0 {
			if row.NetDelta != "0" || row.RoundTrips != 0 || row.Metrics["shy_fees_usd"].String() != "0.000000000000" {
				t.Fatal("baseline", row)
			}
		} else if row.RoundTrips == 0 || row.Metrics["shy_fees_usd"].String() == "0.000000000000" {
			t.Fatal("missing fees", row)
		}
	}
	for _, path := range []string{macro, cb, ap} {
		tape := manifestFixture(path != macro)
		last := len(tape.Sessions) - 1
		tape.Sessions[last] = 1757548800
		writeFixture(t, path, tape)
		runManifest(t, 2, args...)
		writeFixture(t, path, manifestFixture(path != macro))
	}
	for _, ts := range []int64{1757548800, 1757635200} {
		bars[len(bars)-1]["ts"] = ts
		put("SHY") // matching content pin must not override the cutoff
		runManifest(t, 2, args...)
	}
}
