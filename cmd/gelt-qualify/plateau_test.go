package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func TestPlateauCLI(t *testing.T) {
	dir := t.TempDir()
	ep, cp, ap := filepath.Join(dir, "etf"), filepath.Join(dir, "cb"), filepath.Join(dir, "ap")
	e, c := manifestFixture(false), manifestFixture(true)
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	c.Bars["BTC/USD"][57][0] = "40"
	writeFixture(t, ap, c)
	args := []string{"-plateau-120d", "-etf-tape", ep, "-coinbase-crypto-tape", cp, "-alpaca-crypto-tape", ap}
	runManifest(t, 2, args[:5]...)
	runManifest(t, 2, append(args, "-out", ep)...)
	runManifest(t, 2, append(args, "-etf-tape", ep)...)
	var report barbell500.PlateauReport
	raw := runManifest(t, 0, args...)
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if !report.Synthetic || report.Split != "trainval" || !report.EnforceBreaker || report.Status != "NOT_QUALIFIED" ||
		!report.Tier3Locked || report.Route != barbell500.Route || report.Tapes["coinbase"] == report.Tapes["alpaca"] ||
		len(report.Grid) != 27 || report.Neighbors != 26 || report.Passed != 0 || !report.Rate.IsZero() {
		t.Fatal("incomplete or misleading grid")
	}
	seen := map[[3]int]bool{}
	for _, row := range report.Grid {
		key := [3]int{row.Lookback, row.Cadence, row.Window}
		if seen[key] || len(row.Venues) != 2 || row.Passed || row.PassedAllTiers {
			t.Fatal("invalid grid point", key)
		}
		seen[key] = true
		for _, venue := range []string{"coinbase", "alpaca"} {
			for i, tier := range row.Venues[venue] {
				if tier.Stress != int64(i+1) || tier.Halted != (venue == "alpaca") || len(tier.Years) != 3 ||
					tier.Net != tier.Final.Quo(money.Int(500)).Sub(money.Int(1)) {
					t.Fatalf("wrong tier for %v %s: %+v", key, venue, tier)
				}
			}
		}
	}
	for _, l := range []int{90, 120, 150} {
		for _, d := range []int{3, 5, 10} {
			for _, w := range []int{15, 20, 30} {
				if !seen[[3]int{l, d, w}] {
					t.Fatal("missing point", l, d, w)
				}
			}
		}
	}
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	e.Source = "macro"
	writeFixture(t, ep, e)
	runManifest(t, 2, args...)
}

func TestSignedCLI(t *testing.T) {
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	writeFixture(t, ep, manifestFixture(false))
	writeFixture(t, cp, manifestFixture(true))
	for _, id := range []string{"barbell500-120d-signedvar-invvol", "barbell500-lowvol-signedvar-invvol"} {
		raw := runManifest(t, 0, "-barbell-manifest", filepath.Join("testdata/manifests", id+".json"), "-etf-tape", ep, "-crypto-tape", cp)
		var report barbell500.ManifestReport
		if err := json.Unmarshal(raw, &report); err != nil || report.Candidate != id || !report.Gates.Passed ||
			report.Qualification != "NOT_QUALIFIED" || !report.Tier3Locked || report.Route != barbell500.Route {
			t.Fatalf("%s: %v", id, err)
		}
		checkManifestYears(t, report)
		for _, r := range report.Runs {
			if r.Sides[1] != 2 {
				t.Fatal("flat BTC variance admitted second breakout")
			}
		}
	}
}
