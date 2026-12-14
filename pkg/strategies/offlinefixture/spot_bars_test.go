// Package offlinefixture checks constructed inputs only. It never evaluates
// a strategy or requests data.
package offlinefixture

import (
	"math"
	"testing"
	"time"

	"gelt/pkg/signals"
)

const (
	interval        = 5 * time.Minute
	syntheticSource = "synthetic_spot"
)

// Timestamp is the inclusive UTC start. End is exclusive. AvailableAt is
// when the completed bar first became knowable in this fictional history.
type spotBar struct {
	signals.Bar
	Asset, Source    string
	End, AvailableAt time.Time
}

// checkSpotBars checks one asset's supplied window in input order. The last
// bar must end at the latest completed UTC boundary. Its age is measured
// from that end, so late availability cannot refresh an old close.
func checkSpotBars(asset string, asOf time.Time, maxAge time.Duration, bars []spotBar) string {
	asOf = asOf.UTC()
	switch {
	case asset != "BTC" && asset != "ETH":
		return "unknown_asset"
	case asOf.IsZero():
		return "unknown_as_of"
	case maxAge <= 0:
		return "invalid_max_age"
	case len(bars) == 0:
		return "missing_bars"
	}

	var previousEnd time.Time
	for i, b := range bars {
		start, end, known := b.Timestamp.UTC(), b.End.UTC(), b.AvailableAt.UTC()
		switch {
		case b.Asset == "":
			return "unknown_asset"
		case b.Asset != asset:
			return "asset_mismatch"
		case b.Source != syntheticSource:
			return "unknown_source"
		case start.IsZero() || end.IsZero():
			return "unknown_interval"
		case !start.Equal(start.Truncate(interval)) || !end.Equal(start.Add(interval)):
			return "invalid_interval"
		case start.After(asOf):
			return "future_bar"
		case end.After(asOf):
			return "incomplete_bar"
		case known.IsZero():
			return "unknown_availability"
		case known.Before(end):
			return "premature_availability"
		case known.After(asOf):
			return "future_availability"
		case i > 0 && start.Equal(previousEnd.Add(-interval)):
			return "duplicate_bar"
		case i > 0 && start.Before(previousEnd):
			return "out_of_order"
		case i > 0 && start.After(previousEnd):
			return "gap"
		}
		for _, value := range []float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return "nonfinite_bar"
			}
		}
		if b.Low <= 0 || b.Open < b.Low || b.Open > b.High ||
			b.Close < b.Low || b.Close > b.High || b.Volume < 0 {
			return "invalid_bounds"
		}
		previousEnd = end
	}
	if previousEnd.Before(asOf.Add(-maxAge)) {
		return "stale_bar"
	}
	if !previousEnd.Equal(asOf.Truncate(interval)) {
		return "gap"
	}
	return "usable"
}

func syntheticBars(asset string) (time.Time, []spotBar) {
	closeTime := time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC)
	bars := make([]spotBar, 3)
	for i := range bars {
		end := closeTime.Add(time.Duration(i-2) * interval)
		bars[i] = spotBar{
			Asset: asset, Source: syntheticSource,
			Bar: signals.Bar{Timestamp: end.Add(-interval), Open: 10, High: 12, Low: 9, Close: 11, Volume: 3},
			End: end, AvailableAt: end.Add(time.Second),
		}
	}
	return closeTime.Add(time.Second), bars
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
				if got := checkSpotBars(asset, at, time.Second, bars); got != want {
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

func TestSyntheticSpotBarRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*spotBar)
		want string
	}{
		{"missing asset", func(b *spotBar) { b.Asset = "" }, "unknown_asset"},
		{"mixed assets", func(b *spotBar) { b.Asset = "ETH" }, "asset_mismatch"},
		{"missing source", func(b *spotBar) { b.Source = "" }, "unknown_source"},
		{"other source", func(b *spotBar) { b.Source = "other" }, "unknown_source"},
		{"no start", func(b *spotBar) { b.Timestamp = time.Time{} }, "unknown_interval"},
		{"no end", func(b *spotBar) { b.End = time.Time{} }, "unknown_interval"},
		{"wrong duration", func(b *spotBar) { b.End = b.End.Add(time.Nanosecond) }, "invalid_interval"},
		{"unaligned", func(b *spotBar) {
			b.Timestamp = b.Timestamp.Add(time.Nanosecond)
			b.End = b.End.Add(time.Nanosecond)
		}, "invalid_interval"},
		{"future", func(b *spotBar) {
			b.Timestamp = b.Timestamp.Add(time.Hour)
			b.End = b.End.Add(time.Hour)
			b.AvailableAt = b.End
		}, "future_bar"},
		{"unknown release", func(b *spotBar) { b.AvailableAt = time.Time{} }, "unknown_availability"},
		{"early release", func(b *spotBar) { b.AvailableAt = b.End.Add(-time.Nanosecond) }, "premature_availability"},
		{"late release", func(b *spotBar) { b.AvailableAt = b.End.Add(time.Hour) }, "future_availability"},
		{"zero low", func(b *spotBar) { b.Low = 0 }, "invalid_bounds"},
		{"inverted", func(b *spotBar) { b.High = b.Low - 1 }, "invalid_bounds"},
		{"open below low", func(b *spotBar) { b.Open = 8 }, "invalid_bounds"},
		{"open above high", func(b *spotBar) { b.Open = 13 }, "invalid_bounds"},
		{"close below low", func(b *spotBar) { b.Close = 8 }, "invalid_bounds"},
		{"close above high", func(b *spotBar) { b.Close = 13 }, "invalid_bounds"},
		{"negative volume", func(b *spotBar) { b.Volume = -1 }, "invalid_bounds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asOf, bars := syntheticBars("BTC")
			tc.edit(&bars[1])
			if got := checkSpotBars("BTC", asOf, time.Second, bars); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSyntheticSpotWindow(t *testing.T) {
	asOf, b := syntheticBars("ETH")
	for _, tc := range []struct {
		want string
		bars []spotBar
	}{
		{"missing_bars", nil},
		{"duplicate_bar", []spotBar{b[0], b[0], b[1], b[2]}},
		{"out_of_order", []spotBar{b[1], b[0], b[2]}},
		{"gap", []spotBar{b[0], b[2]}},
		{"gap", b[:2]},
	} {
		if got := checkSpotBars("ETH", asOf, time.Hour, tc.bars); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
	if got := checkSpotBars("OTHER", asOf, time.Second, b); got != "unknown_asset" {
		t.Errorf("unexpected asset result: %s", got)
	}
	if got := checkSpotBars("ETH", time.Time{}, time.Second, b); got != "unknown_as_of" {
		t.Errorf("missing as-of: %s", got)
	}
	if got := checkSpotBars("ETH", asOf, 0, b); got != "invalid_max_age" {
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
			if got := checkSpotBars("ETH", asOf, time.Second, bars); got != "nonfinite_bar" {
				t.Fatalf("%s=%v: got %s", name, value, got)
			}
		}
		*field = original
	}
}
