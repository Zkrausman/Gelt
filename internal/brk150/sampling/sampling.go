// Package sampling shares the attended observer's UTC schedule and acceptance checks.
package sampling

import (
	"context"
	"errors"
	"time"

	"gelt/internal/market"
)

const (
	period   = 5 * time.Minute
	lag      = 30 * time.Second
	ageLimit = 120 * time.Second
)

func First(now time.Time) time.Time {
	slot := now.Truncate(period)
	next := slot.Add(lag)
	if now.Sub(slot) > 90*time.Second {
		next = next.Add(period)
	}
	return next
}
func Due(now, next time.Time, busy bool) bool { return !busy && !next.IsZero() && !now.Before(next) }
func Validate(w market.CryptoWindow, err error, sent, timeout bool, now, previous, slot time.Time, symbol string) string {
	switch {
	case timeout || errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case now.Sub(slot) > ageLimit:
		return "late"
	case err != nil || !sent:
		return "unavailable"
	case len(w.Bars) == 0:
		return "missing"
	case len(w.Bars) != 1 || len(w.Receipts) != 1 || w.Pair != symbol || !w.ValidTiming() ||
		w.Started.Before(previous) || w.Started.Before(slot.Add(lag)) || w.AsOf.After(now):
		return "invalid"
	}
	bar := w.Bars[0]
	if bar.Page != 1 || !bar.ValidOHLCV() || bar.Start.After(slot.Add(-period)) {
		return "invalid"
	}
	if bar.Start.Before(slot.Add(-period)) {
		return "stale"
	}
	return ""
}
