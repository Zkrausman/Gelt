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

func TestCombinedOverlayCLI(t *testing.T) {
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
	args := []string{"-op", overlayOp, "-crisis-etf-tape", root, "-etf-tape", macro, "-coinbase-crypto-tape", cb, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[:8], append(slices.Clone(args), "-weight", "0.3"), append(slices.Clone(args[:8]), "-etf-tape", ap), append([]string{"--op"}, args[1:]...), append(slices.Clone(args[:9]), cb)} {
		if !overlayRequested(bad) || combinedOverlay(bad) != 2 {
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
	for _, s := range funds {
		payload := map[string]any{"symbol": s, "venue": "alpaca-etf", "bars": bars}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		pins[s] = fmt.Sprintf("%x", sha256.Sum256(raw))
		writeFixture(t, root+"/"+pins[s]+".json", payload)
	}
	header := map[string]any{"schema": "gelt.crisis-etf-synthetic.v1", "holdout_materialized": false, "end": 1757548800,
		"end_exclusive_utc": "2025-09-11T00:00:00Z", "sessions": e.Sessions, "symbols": funds, "trainval": pins}
	writeFixture(t, root+"/manifest.json", header)
	var r barbell500.OverlayReport
	out := runManifest(t, 0, args...)
	if json.Unmarshal(out, &r) != nil || r.Schema != "gelt.batch38.combined-overlay.v1" || !r.Synthetic || r.Holdout ||
		!r.Locked || r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" || len(r.Tapes) != 4 || r.Width != 5 || len(r.Rules) != 5 || len(r.Rows) != 45 {
		t.Fatal("invalid overlay receipt")
	}
	for i, row := range r.Rows {
		if row.ID != r.Rules[i%5].ID || row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/15] || row.Stress != int64(i/5%3+1) ||
			i >= 15 && row.Bars != 921 || len(row.Exact) != 5 || len(row.Delta) != 6 || row.Metrics["idle_pct"] == nil {
			t.Fatal(i, row)
		}
		if i%5 == 0 && row.Delta["net_pct"].String() != "0.000000000000" {
			t.Fatal(row)
		}
		if i%5 == 3 && (row.Sides[2] != 2 || row.Sides[3] != 2) {
			t.Fatal("missing defensive trades", row)
		}
	}
	header["holdout_materialized"] = true
	writeFixture(t, root+"/manifest.json", header)
	runManifest(t, 2, args...)
	header["holdout_materialized"] = false
	writeFixture(t, root+"/manifest.json", header)
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
}
