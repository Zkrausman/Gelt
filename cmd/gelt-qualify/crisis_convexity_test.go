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

func TestCrisisCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root := dir + "/crisis"
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	macro, cb, ap := dir+"/macro.json", dir+"/coinbase.json", dir+"/alpaca.json"
	args := []string{crisisFlag, "-crisis-etf-tape", root, "-etf-tape", macro, "-coinbase-crypto-tape", cb, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[1:], args[:7], append(args, "-tune", "1"), append(slices.Clone(args[:7]), "-etf-tape", macro),
		append(slices.Clone(args[:8]), cb), append([]string{crisisFlag, "-crisis-etf-tape", dir + "/./crisis"}, args[3:]...)} {
		if !crisisRequested(bad) || crisisScreen(bad) != 2 {
			t.Fatal(bad)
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
		payload := map[string]any{"symbol": s, "bars": bars, "venue": "alpaca-etf"}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		pins[s] = fmt.Sprintf("%x", sha256.Sum256(raw))
		writeFixture(t, root+"/"+pins[s]+".json", payload)
	}
	m := map[string]any{"schema": "gelt.crisis-etf-synthetic.v1", "holdout_materialized": false, "end": 1757548800, "end_exclusive_utc": "2025-09-11T00:00:00Z",
		"sessions": e.Sessions, "symbols": funds, "trainval": pins}
	writeFixture(t, root+"/manifest.json", m)
	var report barbell500.CrisisReport
	out := runManifest(t, 0, args...)
	if json.Unmarshal(out, &report) != nil || report.Schema != "gelt.batch37.crisis-convexity.v1" || report.BatchWidth != 6 ||
		!report.Synthetic || report.HoldoutMaterialized || report.Status != "NOT_QUALIFIED" || !report.Tier3Locked || report.Route != barbell500.Route ||
		report.CumulativeDSR != nil || report.CumulativeTrials != nil || len(report.Windows) != 4 || len(report.Tapes) != 4 || len(report.Dispositions) != 6 {
		t.Fatal("invalid receipt")
	}
	for i, w := range report.Windows {
		if w.Stress != int64(i/2+1) || len(w.Leads) != i%2+1 || len(w.Candidates) != 6 || i%2 == 1 && w.Observations != 921 {
			t.Fatal(i, w.Name)
		}
		for key, result := range w.Candidates {
			if report.Dispositions[key] != "rejected" || result.Net.Sign() >= 0 || result.Sides != 2*len(result.Funds) ||
				result.Fees.Sign() <= 0 || result.Trips != 0 || len(result.Comparisons) != len(w.Leads) || result.DSR == nil {
				t.Fatal(i, key, result)
			}
		}
	}
	for _, v := range []any{true, nil} {
		m["holdout_materialized"] = v
		writeFixture(t, root+"/manifest.json", m)
		runManifest(t, 2, args...)
	}
	m["holdout_materialized"] = false
	e.Sessions[len(e.Sessions)-1] = 1757548800
	writeFixture(t, root+"/manifest.json", m)
	runManifest(t, 2, args...)
	e.Sessions[len(e.Sessions)-1] = 1757462400
	writeFixture(t, root+"/manifest.json", m)
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	c.Sessions[len(c.Sessions)-1] = 1757462400
	writeFixture(t, ap, c)
	writeFixture(t, root+"/"+pins["GLD"]+".json", map[string]any{})
	runManifest(t, 2, args...)
}
