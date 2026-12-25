//go:build legacy_parked

package offlinefixture_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"gelt/pkg/strategies/offlinefixture"
)

func spotReason(t *testing.T, asset string, asOf time.Time, maxAge time.Duration, bars []offlinefixture.SpotBar) string {
	t.Helper()
	got := offlinefixture.CheckSpotBars(asset, asOf, maxAge, bars)
	wantAsset := asset
	if asset != "BTC" && asset != "ETH" {
		wantAsset = ""
	}
	if got.Asset != wantAsset || got.Rights != "unknown" || got.AsOfUTC != asOf.UTC() {
		t.Fatalf("unexpected evidence: %+v", got)
	}
	if got.Reason != "usable" && (got.Source != "" || !got.LastEndUTC.IsZero() || !got.LastAvailableUTC.IsZero()) {
		t.Fatalf("rejected window supplied final row evidence: %+v", got)
	}
	return got.Reason
}

func syntheticBars(asset string) (time.Time, []offlinefixture.SpotBar) {
	closeTime := time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC)
	return closeTime.Add(time.Second), syntheticBarsEndingAt(asset, closeTime)
}

func syntheticBarsEndingAt(asset string, closeTime time.Time) []offlinefixture.SpotBar {
	const interval = 5 * time.Minute
	bars := make([]offlinefixture.SpotBar, 3)
	for i := range bars {
		end := closeTime.Add(time.Duration(i-2) * interval)
		bars[i] = offlinefixture.SpotBar{
			Asset: asset, Source: offlinefixture.SyntheticSpotSource,
			Timestamp: end.Add(-interval), Open: 10, High: 12, Low: 9, Close: 11, Volume: 3,
			End: end, AvailableAt: end.Add(time.Second),
		}
	}
	return bars
}

func TestSyntheticSpotBars(t *testing.T) {
	for _, asset := range []string{"BTC", "ETH"} {
		t.Run(asset, func(t *testing.T) {
			asOf, bars := syntheticBars(asset)
			bars[0].Timestamp = bars[0].Timestamp.In(time.FixedZone("fixture", 2*3600))
			bars[1].Volume = 0
			last := &bars[2]
			check := func(at time.Time, want string) {
				t.Helper()
				if got := spotReason(t, asset, at, time.Second, bars); got != want {
					t.Fatalf("as-of %s: got %s, want %s", at, got, want)
				}
			}
			check(asOf, "usable")
			t.Logf("synthetic %s usable end=%s as_of=%s", asset, last.End, asOf)
			check(asOf.Add(time.Nanosecond), "stale_bar")
			check(asOf.Add(-time.Nanosecond), "future_availability")
			last.AvailableAt = last.End
			check(last.End, "usable")
			check(last.End.Add(-time.Nanosecond), "incomplete_bar")
		})
	}
}

func TestSyntheticSpotAcrossEquityClose(t *testing.T) {
	// Fictional equity session boundary. Crypto intervals continue through it.
	equityClose := time.Date(2026, 8, 20, 19, 0, 0, 0, time.UTC)
	before := equityClose.Add(-5*time.Minute + time.Second)
	lastEnd := equityClose.Add(5 * time.Minute)
	after := lastEnd.Add(time.Second)

	for _, tc := range []struct{ fresh, lagging string }{{"BTC", "ETH"}, {"ETH", "BTC"}} {
		t.Run(tc.lagging+"_lags", func(t *testing.T) {
			fresh := syntheticBarsEndingAt(tc.fresh, lastEnd)
			lagging := syntheticBarsEndingAt(tc.lagging, lastEnd)
			check := func(asset string, at time.Time, age time.Duration, bars []offlinefixture.SpotBar, want string) {
				t.Helper()
				if got := spotReason(t, asset, at, age, bars); got != want {
					t.Errorf("%s at %s with max age %s: got %s, want %s", asset, at, age, got, want)
				}
			}
			check(tc.fresh, before, time.Second, fresh[:1], "usable")
			check(tc.lagging, before, time.Second, lagging[:1], "usable")

			// Withhold only the lagging asset's first post-close interval.
			check(tc.fresh, after, time.Second, fresh, "usable")
			check(tc.lagging, after, time.Second, lagging[:2], "stale_bar")
			check(tc.lagging, after, time.Hour, lagging[:2], "gap")
			check(tc.fresh, after, time.Hour, fresh, "usable")
			check(tc.lagging, after, time.Second, lagging, "usable")
		})
	}
}

func TestSyntheticSpotBarRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*offlinefixture.SpotBar)
		want string
	}{
		{"missing asset", func(b *offlinefixture.SpotBar) { b.Asset = "" }, "unknown_asset"},
		{"mixed assets", func(b *offlinefixture.SpotBar) { b.Asset = "ETH" }, "asset_mismatch"},
		{"missing source", func(b *offlinefixture.SpotBar) { b.Source = "" }, "unknown_source"},
		{"other source", func(b *offlinefixture.SpotBar) { b.Source = "other" }, "unknown_source"},
		{"no start", func(b *offlinefixture.SpotBar) { b.Timestamp = time.Time{} }, "unknown_interval"},
		{"no end", func(b *offlinefixture.SpotBar) { b.End = time.Time{} }, "unknown_interval"},
		{"wrong duration", func(b *offlinefixture.SpotBar) { b.End = b.End.Add(time.Nanosecond) }, "invalid_interval"},
		{"unaligned", func(b *offlinefixture.SpotBar) {
			b.Timestamp = b.Timestamp.Add(time.Nanosecond)
			b.End = b.End.Add(time.Nanosecond)
		}, "invalid_interval"},
		{"future", func(b *offlinefixture.SpotBar) {
			b.Timestamp = b.Timestamp.Add(time.Hour)
			b.End = b.End.Add(time.Hour)
			b.AvailableAt = b.End
		}, "future_bar"},
		{"unknown release", func(b *offlinefixture.SpotBar) { b.AvailableAt = time.Time{} }, "unknown_availability"},
		{"early release", func(b *offlinefixture.SpotBar) { b.AvailableAt = b.End.Add(-time.Nanosecond) }, "premature_availability"},
		{"late release", func(b *offlinefixture.SpotBar) { b.AvailableAt = b.End.Add(time.Hour) }, "future_availability"},
		{"zero low", func(b *offlinefixture.SpotBar) { b.Low = 0 }, "invalid_bounds"},
		{"inverted", func(b *offlinefixture.SpotBar) { b.High = b.Low - 1 }, "invalid_bounds"},
		{"open below low", func(b *offlinefixture.SpotBar) { b.Open = 8 }, "invalid_bounds"},
		{"open above high", func(b *offlinefixture.SpotBar) { b.Open = 13 }, "invalid_bounds"},
		{"close below low", func(b *offlinefixture.SpotBar) { b.Close = 8 }, "invalid_bounds"},
		{"close above high", func(b *offlinefixture.SpotBar) { b.Close = 13 }, "invalid_bounds"},
		{"negative volume", func(b *offlinefixture.SpotBar) { b.Volume = -1 }, "invalid_bounds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asOf, bars := syntheticBars("BTC")
			tc.edit(&bars[1])
			if got := spotReason(t, "BTC", asOf, time.Second, bars); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSyntheticSpotWindow(t *testing.T) {
	asOf, b := syntheticBars("ETH")
	for _, tc := range []struct {
		want string
		bars []offlinefixture.SpotBar
	}{
		{"missing_bars", nil},
		{"duplicate_bar", []offlinefixture.SpotBar{b[0], b[0], b[1], b[2]}},
		{"out_of_order", []offlinefixture.SpotBar{b[1], b[0], b[2]}},
		{"gap", []offlinefixture.SpotBar{b[0], b[2]}},
		{"gap", b[:2]},
	} {
		if got := spotReason(t, "ETH", asOf, time.Hour, tc.bars); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
	if got := spotReason(t, "OTHER", asOf, time.Second, b); got != "unknown_asset" {
		t.Errorf("unexpected asset result: %s", got)
	}
	if got := spotReason(t, "ETH", time.Time{}, time.Second, b); got != "unknown_as_of" {
		t.Errorf("missing as-of: %s", got)
	}
	if got := spotReason(t, "ETH", asOf, 0, b); got != "invalid_max_age" {
		t.Errorf("missing age limit: %s", got)
	}
}

func TestSyntheticSpotNonfinite(t *testing.T) {
	asOf, bars := syntheticBars("ETH")
	b := &bars[0]
	for name, field := range map[string]*float64{
		"open": &b.Open, "high": &b.High, "low": &b.Low, "close": &b.Close, "volume": &b.Volume,
	} {
		original := *field
		for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			*field = value
			if got := spotReason(t, "ETH", asOf, time.Second, bars); got != "nonfinite_bar" {
				t.Fatalf("%s=%v: got %s", name, value, got)
			}
		}
		*field = original
	}
}

func TestSyntheticSpotEvidence(t *testing.T) {
	for _, asset := range []string{"BTC", "ETH"} {
		asOf, bars := syntheticBars(asset)
		offset := time.FixedZone("fixture", -4*3600)
		last := &bars[len(bars)-1]
		last.End = last.End.In(offset)
		last.AvailableAt = last.AvailableAt.In(offset)
		original := slices.Clone(bars)
		got := offlinefixture.CheckSpotBars(asset, asOf.In(offset), time.Second, bars)
		want := offlinefixture.SyntheticSpotEvidence{
			Asset: asset, Source: "synthetic_spot", Rights: "unknown", Reason: "usable",
			AsOfUTC: asOf, LastEndUTC: asOf.Add(-time.Second), LastAvailableUTC: asOf,
		}
		if got != want || !slices.Equal(bars, original) {
			t.Fatalf("window changed or evidence mismatch: got %+v, want %+v", got, want)
		}
		last.Source = "other"
		if next := offlinefixture.CheckSpotBars(asset, asOf, time.Second, bars); next.Reason != "unknown_source" || got != want {
			t.Fatalf("unexpected evidence after source change: prior %+v, next %+v", got, next)
		}
	}
}
