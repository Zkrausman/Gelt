package sampling_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gelt/internal/brk150/sampling"
	"gelt/pkg/broker"
)

func TestFirstAndDue(t *testing.T) {
	slot := time.Date(2025, 1, 31, 23, 55, 0, 0, time.UTC)
	next := slot.Add(30 * time.Second)
	for _, tc := range []struct {
		offset time.Duration
		want   time.Time
	}{
		{0, next},
		{30 * time.Second, next},
		{90 * time.Second, next},
		{90*time.Second + time.Nanosecond, next.Add(5 * time.Minute)},
		{5*time.Minute - time.Nanosecond, next.Add(5 * time.Minute)},
		{5 * time.Minute, next.Add(5 * time.Minute)},
	} {
		now := slot.Add(tc.offset)
		if got := sampling.First(now); got != tc.want {
			t.Errorf("First(%v) = %v, want %v", now, got, tc.want)
		}
	}
	if sampling.Due(next.Add(-time.Nanosecond), next, false) || !sampling.Due(next, next, false) ||
		!sampling.Due(next.Add(time.Minute), next, false) || sampling.Due(next, next, true) || sampling.Due(next, time.Time{}, false) {
		t.Fatal("only an idle, scheduled slot at or after its due time may run")
	}
}

type sample struct {
	window        broker.CryptoWindow
	now, previous time.Time
	err           error
	sent, timeout bool
}

func TestValidateWindow(t *testing.T) {
	slot := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	start := slot.Add(30 * time.Second)
	end := start.Add(20 * time.Second)
	const pair = "BTC/USD"
	for _, tc := range []struct {
		name, want string
		change     func(*sample)
	}{
		{"aligned", "", nil},
		{"previous gap", "", func(s *sample) { s.previous = slot.Add(-15 * time.Minute) }},
		{"age limit", "", func(s *sample) { s.now = slot.Add(120 * time.Second) }},
		{"past limit", "late", func(s *sample) { s.now = slot.Add(120*time.Second + time.Nanosecond) }},
		{"late before unavailable", "late", func(s *sample) { s.now = slot.Add(3 * time.Minute); s.sent = false }},
		{"timeout before late", "timeout", func(s *sample) { s.now = slot.Add(3 * time.Minute); s.timeout = true }},
		{"wrapped deadline", "timeout", func(s *sample) { s.err = fmt.Errorf("sample: %w", context.DeadlineExceeded) }},
		{"read error", "unavailable", func(s *sample) { s.err = errors.New("offline") }},
		{"unsent", "unavailable", func(s *sample) { s.sent = false }},
		{"no bars", "missing", func(s *sample) { s.window.Bars = nil }},
		{"duplicate bar", "invalid", func(s *sample) { s.window.Bars = append(s.window.Bars, s.window.Bars[0]) }},
		{"no receipt", "invalid", func(s *sample) { s.window.Receipts = nil }},
		{"duplicate receipt", "invalid", func(s *sample) { s.window.Receipts = []time.Time{end, end} }},
		{"wrong pair", "invalid", func(s *sample) { s.window.Pair = "ETH/USD" }},
		{"before previous", "invalid", func(s *sample) { s.previous = start.Add(time.Nanosecond) }},
		{"before lag", "invalid", func(s *sample) {
			s.previous = slot
			s.window.Started = start.Add(-time.Nanosecond)
			s.window.AsOf = start
			s.window.Receipts[0] = start
		}},
		{"future observation", "invalid", func(s *sample) { s.now = end.Add(-time.Nanosecond) }},
		{"read too long", "invalid", func(s *sample) { s.now = end.Add(time.Nanosecond); s.window.AsOf = s.now }},
		{"receipt before start", "invalid", func(s *sample) { s.window.Receipts[0] = slot }},
		{"wrong page", "invalid", func(s *sample) { s.window.Bars[0].Page = 2 }},
		{"outside high", "invalid", func(s *sample) { s.window.Bars[0].Close = "103" }},
		{"gap", "stale", func(s *sample) { s.window.Bars[0].Start = slot.Add(-10 * time.Minute) }},
		{"early bar", "stale", func(s *sample) { s.window.Bars[0].Start = slot.Add(-5*time.Minute - time.Nanosecond) }},
		{"late bar", "invalid", func(s *sample) { s.window.Bars[0].Start = slot.Add(-5*time.Minute + time.Nanosecond) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sample{now: end, previous: start, sent: true, window: broker.CryptoWindow{
				Pair: pair, MarketRead: broker.MarketRead{Started: start, Receipts: []time.Time{end}, AsOf: end},
				Bars: []broker.CryptoBar{{Start: slot.Add(-5 * time.Minute), Page: 1, Open: "100", High: "102", Low: "99", Close: "101", Volume: "0"}},
			}}
			if tc.change != nil {
				tc.change(&s)
			}
			for range 2 {
				if got := sampling.Validate(s.window, s.err, s.sent, s.timeout, s.now, s.previous, slot, pair); got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
			}
		})
	}
}
