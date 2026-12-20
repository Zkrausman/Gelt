package rules

import (
	"math"
	"time"
)

type Feature struct {
	Name     string `json:"name"`
	Lookback int    `json:"lookback_bars"`
}

func (f Feature) valid() bool {
	return f.Name == "close_return" && f.Lookback >= 1 && f.Lookback <= 8760
}

// Bar is a finalized synthetic BTC/USD hourly bar, timestamped at its end.
type Bar struct {
	End, KnownAt time.Time
	Close        float64
}

// AsOf consumes exactly the trailing window through the last completed UTC
// hour. Missing, late or out-of-order samples make the feature unavailable.
func (f Feature) AsOf(window []Bar, decision time.Time) (float64, bool) {
	if !f.valid() || decision.IsZero() || len(window) != f.Lookback+1 {
		return 0, false
	}
	end := decision.UTC().Truncate(time.Hour)
	for i, b := range window {
		if !b.End.Equal(end.Add(time.Duration(i-f.Lookback)*time.Hour)) || b.KnownAt.IsZero() || b.KnownAt.Before(b.End) || b.KnownAt.After(decision) || !(b.Close > 0) || math.IsInf(b.Close, 0) {
			return 0, false
		}
	}
	v := window[f.Lookback].Close/window[0].Close - 1
	if math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}
