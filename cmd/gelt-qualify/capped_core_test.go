//go:build legacy_batches

package main

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestCappedCoreCLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-test00")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ep, cp, ap := dir+"/macro.json", dir+"/coinbase.json", dir+"/alpaca.json"
	args := []string{"-capped-core-ablation", "-etf-tape", ep, "-coinbase-crypto-tape", cp, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[:5], append(args, "-etf-tape", ep), append(args, "-tune", "1"), append(slices.Clone(args[:6]), cp)} {
		runManifest(t, 2, bad...)
	}
	e, c := manifestFixture(false), manifestFixture(true)
	i := slices.Index(e.Sessions, int64(1641168000))
	e.Bars["QQQ"][i-1][1] = "101"
	e.Bars["QQQ"][i+1][0] = "70"
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	c.Bars["BTC/USD"][57][0] = "40"
	writeFixture(t, ap, c)
	var r barbell500.CoreAblation
	if err := json.Unmarshal(runManifest(t, 0, args...), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Synthetic || r.Status != "NOT_QUALIFIED" || !r.Tier3Locked || r.Route != barbell500.Route || r.Split != "trainval" || !r.EnforceBreaker || len(r.Tapes) != 3 || len(r.Factors) != 4 || len(r.Grid) != 27 || len(r.Blends) != 2 {
		t.Fatal("unsafe or incomplete")
	}
	f := r.Factors
	if f[0].Bear.Passed || !f[1].Bear.Passed || !reflect.DeepEqual(f[0].Bear, f[2].Bear) || !reflect.DeepEqual(f[1].Bear, f[3].Bear) || !reflect.DeepEqual(f[3].Venues, r.Grid[13].Venues) {
		t.Fatal("factor or center mismatch")
	}
	for i, row := range r.Grid {
		if row.LowVol != 90+i/9*30 || row.SMA != 150+i/3%3*50 || row.Signed != 21+i%3*7 || row.Bear.Tiers[1].Sessions != 260 || !row.Venues["coinbase"].Gates.Passed || !row.Venues["alpaca"].Tiers[1].Halted || row.Passed {
			t.Fatal("wrong axis, venue or gate", i)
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
