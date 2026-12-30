//go:build legacy_batches

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestVolTargetStressCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-test00")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ep, cp, ap := filepath.Join(dir, "macro.json"), filepath.Join(dir, "coinbase.json"), filepath.Join(dir, "alpaca.json")
	e, c := manifestFixture(false), manifestFixture(true)
	i := slices.Index(e.Sessions, int64(1641168000))
	e.Bars["GLD"][i-1][1] = "101"
	e.Bars["GLD"][i+1][0] = "70"
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	c.Bars["BTC/USD"][57][0] = "40"
	writeFixture(t, ap, c)
	args := []string{"-voltarget-stress", "-etf-tape", ep, "-coinbase-crypto-tape", cp, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[:5], append(args, "-etf-tape", ep), append(args, "-target", "0.13")} {
		runManifest(t, 2, bad...)
	}
	var r barbell500.VolTargetReport
	if err := json.Unmarshal(runManifest(t, 0, args...), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Cases) != 5 || !r.Synthetic || !r.EnforceBreaker || r.Split != "trainval" || !r.Tier3Locked ||
		r.Status != "NOT_QUALIFIED" || r.Route != barbell500.Route || len(r.Tapes) != 3 {
		t.Fatal("incomplete or unsafe report")
	}
	for _, row := range r.Cases {
		if row.Passed || row.Bear.Passed || len(row.Venues) != 2 || !row.Venues["coinbase"].Gates.Passed ||
			row.Venues["alpaca"].Gates.Passed || !row.Venues["alpaca"].Tiers[1].Halted || row.Bear.Tiers[1].Sessions != 260 {
			t.Fatal("lost 2022 or venue-specific failure", row.Variant, row.Allocator)
		}
	}
	c.Source = "alpaca"
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	c.Source = "synthetic"
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
}
