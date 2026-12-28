package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func TestPlateauCLI(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	dir := t.TempDir()
	ep, cp := filepath.Join(dir, "etf"), filepath.Join(dir, "crypto")
	writeFixture(t, ep, manifestFixture(false))
	writeFixture(t, cp, manifestFixture(true))
	for _, id := range []string{"barbell500-120d-signedvar-invvol", "barbell500-lowvol-signedvar-invvol",
		"barbell500-120d-signedvar-volcap-invvol", "barbell500-lowvol-signedvar-volcap-invvol"} {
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

func TestSignedPlateauCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ep, cp, ap := filepath.Join(dir, "etf"), filepath.Join(dir, "cb"), filepath.Join(dir, "ap")
	e, c := manifestFixture(false), manifestFixture(true)
	// Gap at the second ETF open. Both breakers trip together and the
	// frozen account must still carry a full three-year attribution.
	e.Bars["GLD"][slices.Index(e.Sessions, int64(1678147200))][0] = "50"
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	c.Bars["BTC/USD"][57][0] = "40"
	writeFixture(t, ap, c)
	args := []string{"-plateau-signedvar", "-etf-tape", ep, "-coinbase-crypto-tape", cp, "-alpaca-crypto-tape", ap}
	runManifest(t, 2, args[:5]...)
	runManifest(t, 2, append(args, "-out", ep)...)
	runManifest(t, 2, append(args, "-etf-tape", ep)...)
	var r barbell500.SignedPlateauReport
	if err := json.Unmarshal(runManifest(t, 0, args...), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Synthetic || r.Split != "trainval" || !r.EnforceBreaker || r.Status != "NOT_QUALIFIED" ||
		!r.Tier3Locked || r.Route != barbell500.Route || r.Tapes["coinbase"] == r.Tapes["alpaca"] ||
		r.Center.SignedWindow != 28 || r.Center.Lookback != 120 || r.Center.Window != 20 || r.Center.Cadence != 5 ||
		len(r.Grid) != 27 || r.Neighbors != 26 || r.Passed != 0 || !r.Rate.IsZero() || !r.RateAllTiers.IsZero() {
		t.Fatal("incorrect signed grid identity or rates")
	}
	seen := map[[3]int]bool{}
	for _, p := range r.Grid {
		k := [3]int{p.SignedWindow, p.Lookback, p.Window}
		if seen[k] || p.Cadence != 5 || !slices.Contains([]int{21, 28, 35}, k[0]) || !slices.Contains([]int{90, 120, 150}, k[1]) ||
			!slices.Contains([]int{15, 20, 30}, k[2]) || p.Passed || p.PassedAllTiers || len(p.Venues) != 2 {
			t.Fatal("bad tuple", k)
		}
		seen[k] = true
		for _, v := range []string{"coinbase", "alpaca"} {
			if len(r.Partial2023[v]) != 3 {
				t.Fatal("missing controls", v)
			}
			for i, x := range p.Venues[v] {
				if x.Stress != int64(i+1) || !x.Halted || x.Trips != 1 || len(x.Hard) != 1 || len(x.Peak) != 1 ||
					len(x.Years) != 3 || x.Years[0].Trips != 1 || x.Years[2].Closing != x.Final ||
					x.Net != x.Final.Quo(money.Int(500)).Sub(money.Int(1)) {
					t.Fatal("breaker or accounting", k, v, i)
				}
			}
		}
	}
	c.Source = "alpaca"
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	c.Source = "synthetic"
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	e.Source = "macro"
	writeFixture(t, ep, e)
	runManifest(t, 2, args...)
}

func TestConjunctionPlateauCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ep, cp, ap := filepath.Join(dir, "etf"), filepath.Join(dir, "cb"), filepath.Join(dir, "ap")
	e, c := manifestFixture(false), manifestFixture(true)
	// A single positive BTC return at close 30 is no longer visible to
	// the 21-day gate on day 56. The longer gates exit at distinct opens.
	for i := 30; i < len(c.Sessions); i++ {
		c.Bars["BTC/USD"][i] = []string{"101", "101"}
	}
	eth := c.Bars["ETH/USD"]
	eth[55][1], eth[59][0], eth[66][0] = "105", "110", "112"
	// All paths hit both limits on the same ETF gap after the crypto
	// trades. Subsequent year slices must carry the frozen equity.
	for i, ts := range e.Sessions {
		e.Bars["GLD"][i] = []string{"100", "100"}
		if ts >= c.Sessions[70] {
			e.Bars["GLD"][i][1] = "110"
		}
		if ts >= c.Sessions[82] {
			e.Bars["GLD"][i][0] = "20"
		}
	}
	writeFixture(t, ep, e)
	writeFixture(t, cp, c)
	eth[55][1] = "140" // Only this venue's breakout violates VolCap.
	writeFixture(t, ap, c)
	args := []string{"-plateau-conjunction", "-etf-tape", ep, "-coinbase-crypto-tape", cp, "-alpaca-crypto-tape", ap}
	for _, bad := range [][]string{args[:5], append(args, "-out", ep), append(args, "-etf-tape", ep),
		append(args, "-plateau-signedvar"), append(args, "-signed-window", "28")} {
		runManifest(t, 2, bad...)
	}
	var r barbell500.ConjunctionPlateauReport
	if err := json.Unmarshal(runManifest(t, 0, args...), &r); err != nil {
		t.Fatal(err)
	}
	const id = "barbell500-120d-signedvar-volcap-invvol"
	if r.Candidate != id || !r.Synthetic || r.Split != "trainval" || !r.EnforceBreaker || r.Status != "NOT_QUALIFIED" ||
		!r.Tier3Locked || r.Route != barbell500.Route || r.Tapes["coinbase"] == r.Tapes["alpaca"] ||
		r.Center.SignedWindow != 28 || r.Center.Lookback != 120 || r.Center.Cadence != 5 || r.Center.Window != 20 ||
		len(r.Grid) != 27 || r.Neighbors != 26 || r.Passed != 0 || !r.Rate.IsZero() || !r.RateAllTiers.IsZero() {
		t.Fatal("unexpected conjunction identity or population")
	}
	seen := map[[3]int]bool{}
	var worst money.Decimal
	exits := map[int]money.Decimal{}
	for _, p := range r.Grid {
		key := [3]int{p.SignedWindow, p.Lookback, p.Window}
		if seen[key] || p.Cadence != 5 || !slices.Contains([]int{21, 28, 35}, key[0]) ||
			!slices.Contains([]int{90, 120, 150}, key[1]) || !slices.Contains([]int{15, 20, 30}, key[2]) ||
			p.Passed || p.PassedAllTiers || len(p.Venues) != 2 {
			t.Fatal("invalid grid point", key)
		}
		seen[key] = true
		for venue, path := range map[string]string{"coinbase": cp, "alpaca": ap} {
			tiers := p.Venues[venue]
			sides := 0
			if venue == "coinbase" && key[0] != 21 {
				sides = 2
			}
			for i, tier := range tiers {
				if tier.Stress != int64(i+1) || tier.Sides[1] != sides || !tier.Halted || tier.Trips != 1 ||
					len(tier.Hard) != 1 || len(tier.Peak) != 1 || len(tier.Years) != 3 || tier.Years[0].Trips != 1 ||
					tier.Net != tier.Final.Quo(money.Int(500)).Sub(money.Int(1)) {
					t.Fatal("incorrect gate, accounting or breaker", key, venue, i, tier)
				}
				for y, year := range tier.Years {
					if year.Year != 2023+y || year.Stress != tier.Stress || year.Closing != tier.Final ||
						y > 0 && (year.Opening != tier.Final || !year.Net.IsZero() || year.Trips != 0) {
						t.Fatal("incorrect annual attribution", key, venue, i, year)
					}
				}
				if tier.MaxDD.Cmp(worst) > 0 {
					worst = tier.MaxDD
				}
			}
			if key[1] == 120 && key[2] == 20 && venue == "coinbase" {
				exits[key[0]] = tiers[1].Net
			}
			if key == [3]int{28, 120, 20} {
				var want barbell500.ManifestReport
				raw := runManifest(t, 1, "-barbell-manifest", filepath.Join("testdata/manifests", id+".json"),
					"-etf-tape", ep, "-crypto-tape", path)
				if err := json.Unmarshal(raw, &want); err != nil {
					t.Fatal(err)
				}
				checkManifestYears(t, want)
				for i, tier := range tiers {
					if !reflect.DeepEqual(tier.Run, want.Runs[i]) || !slices.Equal(tier.Years, want.Years[i*3:i*3+3]) {
						t.Fatal("center differs from registered manifest", venue, i)
					}
				}
			}
		}
	}
	if worst != r.WorstDD || exits[28].Cmp(exits[35]) >= 0 {
		t.Fatal("incorrect worst drawdown or gate expiry")
	}
	c.Source = "alpaca"
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	c.Source = "synthetic"
	c.Sessions[len(c.Sessions)-1] = 1757548800
	writeFixture(t, ap, c)
	runManifest(t, 2, args...)
	e.Source = "macro"
	writeFixture(t, ep, e)
	runManifest(t, 2, args...)
}
