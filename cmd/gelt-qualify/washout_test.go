//go:build legacy_batches

package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestWashoutCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-test00")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ep, cp, ap := dir+"/macro.json", dir+"/coinbase.json", dir+"/alpaca.json"
	args := []string{"-crypto-washout-screen", "-etf-tape", ep, "-coinbase-crypto-tape", cp, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[:5], append(args, "-tune", "9"), append(args, "-etf-tape", ep), append(slices.Clone(args[:6]), cp), append(slices.Clone(args[:6]), dir+"/../alpaca.json")} {
		runManifest(t, 2, bad...)
	}
	e, c := manifestFixture(false), manifestFixture(true)
	writeFixture(t, ep, e)
	c.Bars["BTC/USD"][100][1] = "91"
	writeFixture(t, cp, c)
	c.Bars["BTC/USD"][102][0] = "50"
	writeFixture(t, ap, c)
	var r barbell500.WashoutReport
	raw := runManifest(t, 0, args...)
	if json.Unmarshal(raw, &r) != nil || !r.Synthetic || !r.Tier3Locked || r.Route != barbell500.Route || r.Status != "NOT_QUALIFIED" || r.BatchWidth != 4 || len(r.Dispositions) != 4 || len(r.Comparisons) != 6 || len(r.Tapes) != 3 {
		t.Fatal("invalid report")
	}
	for i, row := range r.Comparisons {
		if row.Venue != []string{"coinbase", "alpaca"}[i/3] || row.Stress != int64(i%3+1) || len(row.Candidates) != 4 || len(row.Lead.Returns) != 921 {
			t.Fatal(i)
		}
		for _, id := range []string{"btc_3", "btc_5", "eth_3", "eth_5"} {
			v := row.Candidates[id]
			if r.Dispositions[id] != "rejected" || v.Full.Days != 921 || len(v.Returns) != 921 || v.Underwater.Days == 0 {
				t.Fatal(i, id)
			}
			if id == "btc_3" && (v.Sides != 2 || v.Trips != i/3) {
				t.Fatal("venue mismatch", i, v.Sides, v.Trips)
			}
		}
	}
	c.Source = "alpaca"
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	e.Source = "macro"
	writeFixture(t, ep, e)
	runManifest(t, 2, args...)
	e.Source = "synthetic"
	writeFixture(t, ep, e)
	c.Source = "synthetic"
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	c.Sessions = c.Sessions[:len(c.Sessions)-1]
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
}
