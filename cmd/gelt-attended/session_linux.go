// Command gelt-attended runs one foreground, market-data-only session.
// It has no paper account, execution, model, manager or configuration API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"gelt/pkg/broker"
	"golang.org/x/sys/unix"
)

const (
	day       = 24 * time.Hour
	period    = 5 * time.Minute
	lag       = 30 * time.Second
	ageLimit  = 120 * time.Second
	readLimit = 25 * time.Second
)

var errClosed = errors.New("session closed")

type instant struct {
	wall time.Time
	boot time.Duration
}

func clock() instant {
	var t unix.Timespec
	if unix.ClockGettime(unix.CLOCK_BOOTTIME, &t) != nil {
		return instant{}
	}
	return instant{time.Now().UTC(), time.Duration(t.Nano())}
}

type price struct {
	Close    string
	Received time.Time
}
type pair struct {
	Slot     time.Time
	BTC, ETH price
}
type sampleGap struct {
	Slot         time.Time
	Pair, Reason string
}
type view struct {
	Gaps, GapStreak                int
	LastGap                        *sampleGap
	State                          string
	Now, Start, End, Next, Checked time.Time
	Samples, GETs                  int
	Latest                         *pair
	Busy                           bool
}
type reader func(context.Context, broker.CryptoShadowGuard, string) (broker.CryptoWindow, error)

func publicBars(ctx context.Context, g broker.CryptoShadowGuard, symbol string) (broker.CryptoWindow, error) {
	return g.ReadCryptoBars(ctx, symbol, 1)
}

type session struct {
	daily           *dailyRun
	mu              sync.Mutex
	workers         sync.WaitGroup
	logger          *slog.Logger
	now             func() instant
	read            reader
	claim           func() error
	cancel          context.CancelFunc
	begin, previous instant
	heartbeat       time.Duration
	stopReason      string
	v               view
}

func (s *session) haltLocked(reason string) {
	if s.v.State != "ready" && s.v.State != "running" && s.v.State != "claiming" {
		return
	}
	s.v.Next = time.Time{}
	if s.cancel != nil {
		s.cancel()
	}
	if s.v.Busy {
		s.stopReason = reason
		s.v.State = "stopping"
	} else {
		s.v.State = reason
	}
}
func (s *session) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.haltLocked("stopped")
}
func (s *session) updateLocked() instant {
	t := s.now()
	if s.daily != nil && s.daily.ctx.Err() != nil {
		s.haltLocked("stopped")
	}
	s.v.Now = t.wall
	if t.wall.IsZero() || t.boot <= 0 {
		s.haltLocked("clock fault")
		return t
	}
	if s.v.State != "running" {
		return t
	}
	elapsed := t.boot - s.begin.boot
	if t.wall.Before(s.previous.wall) || t.boot < s.previous.boot || (t.wall.Sub(s.begin.wall)-elapsed).Abs() > time.Second {
		s.haltLocked("clock fault")
	} else if t.boot-s.heartbeat > 10*time.Second {
		s.haltLocked("supervision lost")
	} else if !t.wall.Before(s.v.End) || elapsed >= day {
		if s.v.Busy {
			s.haltLocked("unfinished read at expiry")
		} else {
			s.haltLocked("expired")
		}
	}
	s.previous = t
	return t
}
func (s *session) status() view {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updateLocked()
	return s.v
}

// The private single-use directory is durable before acceptance. Stop may
// veto while the directory is syncing. No network before acceptance.
func (s *session) start(issued instant) bool {
	s.mu.Lock()
	if s.v.State != "ready" {
		s.mu.Unlock()
		return false
	}
	s.v.State = "claiming"
	s.mu.Unlock()
	err := s.claim()
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.updateLocked()
	if err != nil || s.v.State != "claiming" || issued.wall.IsZero() || issued.boot <= 0 || t.wall.Before(issued.wall) || t.boot < issued.boot ||
		t.wall.Sub(issued.wall) >= 5*time.Second || t.boot-issued.boot >= 5*time.Second {
		s.haltLocked("start refused")
		return false
	}
	s.begin, s.previous, s.heartbeat = t, t, t.boot
	slot := t.wall.Truncate(period)
	next := slot.Add(lag)
	if t.wall.Sub(slot) > 90*time.Second {
		next = next.Add(period)
	}
	s.v = view{State: "running", Now: t.wall, Start: t.wall, End: t.wall.Add(day), Next: next}
	return true
}
func (s *session) allowedLocked(t instant, slot time.Time) bool {
	return s.v.State == "running" && t.wall.Before(s.v.End) && t.boot-s.begin.boot < day &&
		!t.wall.Before(slot.Add(lag)) && t.wall.Sub(slot) <= ageLimit
}

// Publish a new snapshot without modifying the last complete pair or its time.
func (s *session) gapLocked(slot time.Time, symbol, reason string) view {
	s.v.Gaps++
	s.v.GapStreak++
	s.v.LastGap = &sampleGap{Slot: slot, Pair: symbol, Reason: reason}
	return s.v
}
func (s *session) logGap(v view) {
	if s.logger != nil {
		g := v.LastGap
		s.logger.Warn("sample gap", "slot", g.Slot, "pair", g.Pair, "reason", g.Reason, "gaps", v.Gaps, "streak", v.GapStreak)
	}
}

// Called by the foreground scheduler. Never run two pairs concurrently.
func (s *session) poll() {
	s.mu.Lock()

	t := s.updateLocked()
	s.heartbeat = t.boot
	if s.v.State != "running" || s.v.Busy || s.v.Next.IsZero() || t.wall.Before(s.v.Next) {
		s.mu.Unlock()
		return
	}
	slot := s.v.Next.Add(-lag)
	if !s.allowedLocked(t, slot) {
		s.v.Next = s.v.Next.Add(period)
		v := s.gapLocked(slot, "both", "missed slot")
		s.workers.Go(func() { s.logGap(v) })
		s.mu.Unlock()
		return
	}
	// Keep the last read deadline strictly inside both lifetime clocks.
	if s.v.End.Sub(t.wall) <= lag || day-(t.boot-s.begin.boot) <= lag {
		s.v.Next = time.Time{}
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), readLimit)
	s.cancel = cancel
	s.v.Busy = true
	s.v.Next = s.v.Next.Add(period)
	if !s.v.Next.Before(s.v.End.Add(-lag)) {
		s.v.Next = time.Time{}
	}
	// Register under the Stop lock. Busy tracks market reads only, while
	// shutdown also waits for the worker's terminal log write.
	s.workers.Go(func() { s.collect(ctx, cancel, slot, t) })
	s.mu.Unlock()
}
func (s *session) collect(ctx context.Context, cancel context.CancelFunc, slot time.Time, started instant) {
	defer cancel()
	p := pair{Slot: slot}
	previous := started.wall
	// A transient clock fault during a receipt must survive a reader error.
	// Only poll refreshes the supervision heartbeat.
	checkedNow := func() instant {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.updateLocked()
	}
	timedOut := func(t instant) bool {
		return ctx.Err() != nil || t.wall.Sub(started.wall) >= readLimit || t.boot-started.boot >= readLimit
	}
	read := func(symbol string, out *price) string {
		sent := false
		gate := func() error {
			s.mu.Lock()
			defer s.mu.Unlock()
			t := s.updateLocked()
			if sent || !s.allowedLocked(t, slot) || timedOut(t) {
				return errClosed
			}
			sent = true
			s.v.GETs++
			return nil
		}
		guard := broker.CryptoShadowGuard{Now: func() time.Time { return checkedNow().wall }, Check: gate}
		w, err := s.read(ctx, guard, symbol)
		now := checkedNow()
		switch {
		case timedOut(now) || errors.Is(err, context.DeadlineExceeded):
			return "timeout"
		case now.wall.Sub(slot) > ageLimit:
			return "late"
		case err != nil || !sent:
			return "unavailable"
		case len(w.Bars) == 0:
			return "missing"
		case len(w.Bars) != 1 || len(w.Receipts) != 1 || w.Pair != symbol || !w.ValidTiming() ||
			w.Started.Before(previous) || w.Started.Before(slot.Add(lag)) || w.AsOf.After(now.wall):
			return "invalid"
		}
		bar := w.Bars[0]
		if bar.Page != 1 || !bar.ValidOHLCV() || bar.Start.After(slot.Add(-period)) {
			return "invalid"
		}
		if bar.Start.Before(slot.Add(-period)) {
			return "stale"
		}
		previous = w.AsOf
		*out = price{w.Bars[0].Close.String(), w.Receipts[0]}
		return ""
	}
	symbol := "BTC/USD"
	reason := read(symbol, &p.BTC)
	if reason == "" {
		symbol = "ETH/USD"
		reason = read(symbol, &p.ETH)
	}
	var evidence *dailyEvidence
	if reason == "" && s.daily != nil {
		guard := broker.CryptoShadowGuard{Now: func() time.Time { return checkedNow().wall }, Check: func() error {
			s.mu.Lock()
			defer s.mu.Unlock()
			now := s.updateLocked()
			if !s.allowedLocked(now, slot) || timedOut(now) || !now.wall.Before(slot.Add(ageLimit)) {
				return errClosed
			}
			s.v.GETs++
			return nil
		}}
		evidence, reason = s.daily.collect(ctx, guard, slot, previous)
		if reason != "" {
			symbol = "BTC/USD"
		}
	}
	s.mu.Lock()
	t := s.updateLocked()
	s.v.Busy = false
	s.cancel = nil
	if s.v.State == "stopping" {
		s.v.State = s.stopReason
		s.mu.Unlock()
		return
	}
	if reason == "" {
		switch {
		case timedOut(t):
			reason = "timeout"
		case !s.allowedLocked(t, slot):
			reason = "late"
		case t.wall.Before(previous) || (s.v.Latest != nil && !slot.After(s.v.Latest.Slot)):
			reason = "invalid"
		}
	}
	if reason == "" && evidence != nil {
		if !s.daily.accept(evidence, slot, t.wall) {
			reason = "daily cutoff"
			symbol = "BTC/USD"
		}
	}
	if reason != "" {
		v := s.gapLocked(slot, symbol, reason)
		s.mu.Unlock()
		s.logGap(v)
		return
	}
	s.v.GapStreak = 0
	s.v.Latest = &p
	s.v.Samples++
	s.v.Checked = t.wall
	v := s.v
	s.mu.Unlock()
	if s.logger != nil {
		if evidence != nil {
			s.logger.Info("BRK150", "evidence", evidence, "orders_enabled", false, "model_enabled", false, "eth_observation_only", true)
		}
		s.logger.Info("pair accepted", "slot", slot, "btc_received", p.BTC.Received, "eth_received", p.ETH.Received, "pairs", v.Samples, "get_admissions", v.GETs)
	}
}
