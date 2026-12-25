//go:build legacy_parked

// Package offlinefixture checks constructed inputs only. It never evaluates
// a strategy or requests data.
package offlinefixture

import (
	"math"
	"time"
)

const (
	interval = 5 * time.Minute
	// SyntheticSpotSource is the only accepted source label. It proves no data rights.
	SyntheticSpotSource = "synthetic_spot"
)

// SpotBar is a constructed five-minute interval [Timestamp, End).
// AvailableAt is when its completed values first became knowable.
type SpotBar struct {
	Asset, Source                  string
	Timestamp, End, AvailableAt    time.Time
	Open, High, Low, Close, Volume float64
}

// SyntheticSpotEvidence describes only the supplied window. Rights are
// always unknown. Only a usable fixture carries a source and final row times.
// LastAvailableUTC refers to that row, not the entire history.
type SyntheticSpotEvidence struct {
	Asset, Source, Rights, Reason         string
	AsOfUTC, LastEndUTC, LastAvailableUTC time.Time
}

// CheckSpotBars checks one BTC or ETH window in input order. Callers must
// keep the slice stable during the call. No rows are modified or retained.
// Freshness uses the final close, never its release time. "usable" applies
// only to this synthetic check and grants no real observation eligibility.
func CheckSpotBars(asset string, asOf time.Time, maxAge time.Duration, bars []SpotBar) SyntheticSpotEvidence {
	out := SyntheticSpotEvidence{AsOfUTC: asOf.UTC(), Rights: "unknown"}
	if asset != "BTC" && asset != "ETH" {
		out.Reason = "unknown_asset"
		return out
	}
	out.Asset = asset
	out.Reason = windowReason(asset, out.AsOfUTC, maxAge, bars)
	if out.Reason == "usable" {
		last := bars[len(bars)-1]
		out.Source = last.Source
		out.LastEndUTC = last.End.UTC()
		out.LastAvailableUTC = last.AvailableAt.UTC()
	}
	return out
}

func windowReason(asset string, asOf time.Time, maxAge time.Duration, bars []SpotBar) string {
	switch {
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
		case b.Source != SyntheticSpotSource:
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
