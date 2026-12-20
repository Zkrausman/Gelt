//go:build gelt_btc_paper

package main

import (
	"bytes"
	"encoding/json"
	"time"

	"gelt/internal/brk150"
)

// Internal only. No CLI path constructs a successor store or imports
// observations. Inputs must come from a qualified BTC daily collector.
type breakoutGate struct {
	zero                   *terminalZero
	prior                  store
	priorPin, priorRelease string
	seedEnd, signalEnd     time.Time
	seedAt, knownAt        instant
	priorCloses            []string
	close                  string
}

// Serialize the final local grant with contradictory observations. The
// predecessor lock is always outermost and never held during transport.
func (g breakoutGate) predecessor(next plan, grant func() error) error {
	if g.prior.dir == nil {
		return errHold
	}
	return g.prior.locked(func() error {
		old, err := g.prior.load(g.priorPin, g.priorRelease)
		if err != nil || old.Account != next.Account || !bytes.Equal(g.prior.read("stop"), []byte("stop")) || !g.prior.absent("conflict") {
			return errHold
		}
		if g.zero != nil {
			if !g.zero.matches(g.prior, old, next) {
				return errHold
			}
		} else if !g.prior.absent("intent") || !g.prior.absent("broker") || !g.prior.absent("observation-0000") {
			return errHold
		}
		if grant != nil {
			return grant()
		}
		return nil
	})
}

// Restrict a copy so the actual runner checks the same deadline at
// preflight, intent commit and the final Stop-serialized transport grant.
// The private session accepts an injected offline transport only.
func (r runner) forBreakout(m plan, g breakoutGate) (runner, error) {
	decision := brk150.Decision(brk150.Maximum(g.priorCloses), g.close)
	if !m.valid() || m.Release != r.release || r.now == nil || r.state.dir == nil || r.state.dir == g.prior.dir ||
		(decision != "CASH" && decision != "LONG") {
		return runner{}, errHold
	}
	r.now = g.signalClock(m.Start, m.End, r.now)
	if r.now == nil {
		return runner{}, errHold
	}
	// Burn the signal before handing off. Death between this commit and
	// intent creation loses the opportunity. A revision cannot re-arm it.
	body, err := json.Marshal(struct {
		Approval, Predecessor string
		SeedEnd, SignalEnd    time.Time
		SeedAt, KnownAt       instant
		Prior                 []string
		Close                 string
	}{m.approval(), g.priorPin, g.seedEnd, g.signalEnd, g.seedAt, g.knownAt, g.priorCloses, g.close})
	if err != nil || r.state.locked(func() error {
		if !r.state.absent("stop") || !r.state.absent("intent") || !bytes.Equal(r.state.read("plan"), m.bytes()) ||
			string(r.state.read("rollback")) != m.approval() {
			return errHold
		}
		// Expiry can occur while waiting for the writer lock. Latch it
		// before a later invocation could supply a younger clock.
		if m.remaining(r.now()) <= 0 {
			_ = r.state.once("stop", []byte("stop"))
			return errHold
		}
		return r.state.once("breakout", []byte(digest(body)))
	}) != nil || decision != "LONG" || g.predecessor(m, nil) != nil || m.remaining(r.now()) <= 0 {
		return runner{}, errHold
	}
	return r, nil
}

func (g breakoutGate) signalClock(start instant, expiry time.Time, now func() instant) func() instant {
	end := start.UTC.Truncate(24 * time.Hour).Add(24 * time.Hour)
	deadline := end.Add(120 * time.Second)
	if !g.signalEnd.Equal(end) || !g.seedEnd.Equal(end.Add(-24*time.Hour)) ||
		remainingWindow(start, expiry, g.seedAt) <= 0 || !g.seedAt.UTC.Before(end) ||
		remainingWindow(start, expiry, g.knownAt) <= 0 || g.knownAt.UTC.Before(end.Add(30*time.Second)) || !g.knownAt.UTC.Before(deadline) ||
		g.knownAt.Boot < g.seedAt.Boot {
		return nil
	}
	return func() instant {
		at := now()
		if at.UTC.Before(g.knownAt.UTC) || at.Boot < g.knownAt.Boot || !at.UTC.Before(deadline) || time.Duration(at.Boot-g.knownAt.Boot) >= deadline.Sub(g.knownAt.UTC) {
			return instant{}
		}
		return at
	}
}
