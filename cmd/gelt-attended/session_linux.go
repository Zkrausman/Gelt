// Command gelt-attended runs one foreground, market-data-only session.
// It has no paper account, execution, model, manager or configuration API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"gelt/internal/brk150/sampling"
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
	next := sampling.First(t.wall)
	s.v = view{State: "running", Now: t.wall, Start: t.wall, End: t.wall.Add(day), Next: next}
	return true
}
func (s *session) allowedLocked(t instant, slot time.Time) bool {
	return s.v.State == "running" && t.wall.Before(s.v.End) && t.boot-s.begin.boot < day &&
		!t.wall.Before(slot.Add(lag)) && (t.wall.Sub(slot) < ageLimit || (s.daily == nil && t.wall.Sub(slot) == ageLimit))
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
	if s.v.State != "running" || !sampling.Due(t.wall, s.v.Next, s.v.Busy) {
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
	parent, limit := context.Background(), readLimit
	if s.daily != nil {
		parent = s.daily.ctx
		limit = min(slot.Add(ageLimit).Sub(t.wall), s.v.End.Sub(t.wall), day-(t.boot-s.begin.boot))
	}
	ctx, cancel := context.WithTimeout(parent, limit)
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
		return ctx.Err() != nil || (s.daily == nil && (t.wall.Sub(started.wall) >= readLimit || t.boot-started.boot >= readLimit))
	}
	if s.daily != nil {
		var lanes sync.WaitGroup
		// Each lane publishes independently. Keep Stop and the scheduler
		// attached to the slot until both workers have drained.
		defer func() {
			lanes.Wait()
			s.mu.Lock()
			s.finishLocked()
			s.mu.Unlock()
		}()
		lanes.Go(func() { s.collectDaily(ctx, slot, started.wall, checkedNow) })
	}
	read := func(symbol string, out *price) string {
		sent := false
		gate := func() error {
			s.mu.Lock()
			defer s.mu.Unlock()
			t := s.updateLocked()
			if (sent && s.daily == nil) || !s.allowedLocked(t, slot) || timedOut(t) {
				return errClosed
			}
			sent = true
			s.v.GETs++
			return nil
		}
		guard := broker.CryptoShadowGuard{Now: func() time.Time { return checkedNow().wall }, Check: gate}
		var w broker.CryptoWindow
		var err error
		if s.daily == nil {
			w, err = s.read(ctx, guard, symbol)
		} else {
			w, err = observe(ctx, s.logger, symbol+" 5Min", false, guard, func(c context.Context, g broker.CryptoShadowGuard) (broker.CryptoWindow, error) {
				return s.read(c, g, symbol)
			})
		}
		now := checkedNow()
		if reason := sampling.Validate(w, err, sent, timedOut(now), now.wall, previous, slot, symbol); reason != "" {
			return reason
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
	s.mu.Lock()
	t := s.updateLocked()
	if s.daily == nil {
		s.finishLocked()
	}
	if s.v.State != "running" {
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
		s.logger.Info("pair accepted", "slot", slot, "btc_received", p.BTC.Received, "eth_received", p.ETH.Received, "pairs", v.Samples, "get_admissions", v.GETs)
	}
}

func (s *session) finishLocked() {
	s.v.Busy = false
	s.cancel = nil
	if s.v.State == "stopping" {
		s.v.State = s.stopReason
	}
}
