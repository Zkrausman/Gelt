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
type view struct {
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
	mu              sync.Mutex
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

// Called by the foreground scheduler. Never run two pairs concurrently.
func (s *session) poll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.updateLocked()
	s.heartbeat = t.boot
	if s.v.State != "running" || s.v.Busy || s.v.Next.IsZero() || t.wall.Before(s.v.Next) {
		return
	}
	slot := s.v.Next.Add(-lag)
	if !s.allowedLocked(t, slot) {
		s.haltLocked("missed slot")
		return
	}
	// Keep the last read deadline strictly inside both lifetime clocks.
	if s.v.End.Sub(t.wall) <= lag || day-(t.boot-s.begin.boot) <= lag {
		s.v.Next = time.Time{}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), readLimit)
	s.cancel = cancel
	s.v.Busy = true
	s.v.Next = s.v.Next.Add(period)
	if !s.v.Next.Before(s.v.End.Add(-lag)) {
		s.v.Next = time.Time{}
	}
	go s.collect(ctx, cancel, slot, t.wall)
}
func (s *session) collect(ctx context.Context, cancel context.CancelFunc, slot, started time.Time) {
	defer cancel()
	p := pair{Slot: slot}
	previous := started
	read := func(symbol string, out *price) bool {
		sent := false
		gate := func() error {
			s.mu.Lock()
			defer s.mu.Unlock()
			if sent || !s.allowedLocked(s.updateLocked(), slot) || ctx.Err() != nil {
				return errClosed
			}
			sent = true
			s.v.GETs++
			return nil
		}
		guard := broker.CryptoShadowGuard{Now: func() time.Time { return s.now().wall }, Check: gate}
		w, err := s.read(ctx, guard, symbol)
		if err != nil || !sent || ctx.Err() != nil || len(w.Bars) != 1 || len(w.Receipts) != 1 || w.Started.Before(previous) || w.AsOf.After(s.now().wall) {
			return false
		}
		bar := w.Bars[0]
		if w.Pair != symbol || !w.ValidTiming() || bar.Page != 1 || !bar.ValidOHLCV() ||
			!bar.Start.Add(period).Equal(slot) || w.Started.Before(slot.Add(lag)) || w.AsOf.Sub(slot) > ageLimit {
			return false
		}
		previous = w.AsOf
		*out = price{w.Bars[0].Close.String(), w.Receipts[0]}
		return true
	}
	ok := read("BTC/USD", &p.BTC) && read("ETH/USD", &p.ETH)
	s.mu.Lock()
	t := s.updateLocked()
	s.v.Busy = false
	s.cancel = nil
	if s.v.State == "stopping" {
		s.v.State = s.stopReason
		s.mu.Unlock()
		return
	}
	if !ok || ctx.Err() != nil || !s.allowedLocked(t, slot) || t.wall.Before(previous) || (s.v.Latest != nil && !slot.After(s.v.Latest.Slot)) {
		s.haltLocked("sample failed")
		s.mu.Unlock()
		return
	}
	s.v.Latest = &p
	s.v.Samples++
	s.v.Checked = t.wall
	v := s.v
	s.mu.Unlock()
	if s.logger != nil {
		s.logger.Info("pair accepted", "slot", slot, "btc_received", p.BTC.Received, "eth_received", p.ETH.Received, "pairs", v.Samples, "get_admissions", v.GETs)
	}
}
