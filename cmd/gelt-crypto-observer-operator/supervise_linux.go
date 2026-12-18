package main

import (
	"context"
	"time"
)

const (
	poll         = 250 * time.Millisecond
	refresh      = 4 * time.Second
	launchMargin = 24 * time.Second
	drainLimit   = 30 * time.Second
)

// Only the foreground operator can access this closed set of operations.
// The UI has file intents, never a manager handle or a subprocess endpoint.
type manager interface {
	healthy() bool
	report(snapshot) error
	show(context.Context) (units, error)
	inspect(context.Context, string) (inspection, error)
	launch(context.Context) error
	veto(context.Context, bool) error
	force(context.Context) error
	empty() bool
	journal(context.Context, string, int64) bool
}

type supervisor struct {
	*custody
	machine         manager
	now             func() time.Time
	pause           func(context.Context, time.Duration)
	began, previous time.Time
	first, until    time.Time
	claimed         intent
	prior           inspection
	last            units
	owned           bool
}

func (s *supervisor) withinClock() bool {
	t := s.now()
	delta := t.Sub(s.began) - time.Duration(t.UnixNano()-s.began.UnixNano())
	ok := !t.Before(s.previous) && t.UnixNano() >= s.previous.UnixNano() &&
		delta.Abs() <= time.Second && t.Sub(s.previous) < 12*time.Second
	s.previous = t
	return ok
}

func (s *supervisor) intact() bool {
	return s.withinClock() && s.machine.healthy()
}

func (s *supervisor) publish(state string, data *projection, p *proof) error {
	snap := snapshot{Authority: authority, Revision: revision, window: s.m.window, Source: "paper",
		AsOf: s.now().UnixMilli(), State: state, Gates: s.m.Gates, Evidence: data, Stop: p}
	if data != nil {
		snap.Budget = &budget{LocalAsOf: s.m.Checked, Month: time.UnixMilli(s.m.From).UTC().Format("2006-01"), Local: s.m.Local, Run: usage{}}
	}
	if state == "unknown" {
		snap.Gates = gates{}
	}
	return s.machine.report(snap)
}

// Keep the original ledger, permit and every previously published row.
// A skipped slot is visible as a gap and never synthesized.
func (s *supervisor) accept(v inspection, state string) bool {
	p := v.Data
	old := s.prior
	if v.Approval != s.m.Approval || v.State != state || v.File == "" || !validSHA(v.Permit) ||
		v.At < s.m.From || v.At > s.now().UnixMilli() || p.Slots == nil || p.Count != len(p.Slots) || p.Count > 288 ||
		(state == prepared && p.Count != 0) || len(v.Trail) != p.Count {
		return false
	}
	if old.File != "" && (v.File != old.File || v.Permit != old.Permit || v.At < old.At || p.Count < old.Data.Count) {
		return false
	}
	for i, h := range v.Trail {
		if !validSHA(h) || (i < len(old.Trail) && h != old.Trail[i]) {
			return false
		}
	}
	if p.Count == 0 {
		if p.Last != 0 || p.Receipt != nil || p.Hash != nil {
			return false
		}
	} else if p.Hash == nil || p.Receipt == nil || *p.Hash != digest([]byte(*p.Receipt)) ||
		*p.Hash != v.Trail[p.Count-1] || p.Last != p.Slots[p.Count-1] {
		return false
	}
	s.prior = v
	return true
}

func (s *supervisor) noVeto() bool {
	stop, err := s.intent("stop.request")
	marked, e := s.marker()
	return err == nil && stop == nil && e == nil && !marked
}

func (s *supervisor) open() bool {
	t := s.now()
	return t.UnixMilli() >= s.m.Checked && t.Before(s.first.Add(-launchMargin))
}

func (s *supervisor) verifyReady(ctx context.Context) bool {
	if !s.intact() || !s.open() || !s.noVeto() {
		return false
	}
	v, err := s.machine.show(ctx)
	if err != nil || !v.idle() || !s.machine.empty() {
		return false
	}
	data, err := s.machine.inspect(ctx, prepared)
	if err != nil || !s.accept(data, prepared) {
		return false
	}
	again, err := s.machine.show(ctx)
	return err == nil && again.idle() && s.machine.empty() && s.intact() && s.open() && s.noVeto()
}

func (s *supervisor) validClaim() bool {
	now := s.now().UnixMilli()
	i, err := s.start()
	return err == nil && i != nil && *i == s.claimed && i.Issued <= now && now-i.Issued <= 5000 &&
		s.noVeto() && s.open()
}

func (s *supervisor) arm(ctx context.Context) error {
	if !s.intact() || !s.open() || !s.noVeto() {
		return errEvidence
	}
	for _, name := range []string{"start.request", "start.request.pending", "start.request.committed", "start.claimed"} {
		if !missing(s.path(inboxDir + "/" + name)) {
			return errEvidence
		}
	}
	// This durable tombstone precedes any displayed readiness. A process
	// crash, expired opportunity or ambiguous start permanently consumes it.
	if !missing(s.path(outputDir+"/snapshot.json")) || !missing(s.path(outputDir+"/start.claimed")) ||
		s.put("armed", s.m.window, false) != nil {
		return errEvidence
	}
	s.owned = true
	var next time.Time
	for ctx.Err() == nil && s.open() {
		if !s.noVeto() {
			return errEvidence
		}
		if !s.now().Before(next) {
			if !s.verifyReady(ctx) || s.publish(prepared, &s.prior.Data, nil) != nil {
				return errEvidence
			}
			next = s.now().Add(refresh)
		}
		i, err := s.start()
		if err != nil {
			return errEvidence
		}
		if i != nil {
			s.claimed = *i
			if !s.validClaim() || !s.verifyReady(ctx) || !s.validClaim() || s.claim(*i) != nil ||
				!s.intact() || !s.validClaim() || ctx.Err() != nil {
				return errEvidence
			}
			return nil
		}
		s.pause(ctx, poll)
	}
	return errEvidence
}

func (s *supervisor) confirm(ctx context.Context) error {
	// Start is asynchronous so a pending watch cannot block the veto poll.
	limit := s.now().Add(21 * time.Second)
	for ctx.Err() == nil && s.now().Before(limit) && s.now().Before(s.first) {
		if !s.noVeto() || !s.intact() {
			return errEvidence
		}
		v, err := s.machine.show(ctx)
		if err != nil || v.watch["ActiveState"] == "failed" || v.timer["ActiveState"] == "failed" {
			return errEvidence
		}
		if v.ready(s.first) {
			s.last = v
			return nil
		}
		s.pause(ctx, poll)
	}
	return errEvidence
}

func (s *supervisor) observe(ctx context.Context) error {
	if !s.intact() {
		return errEvidence
	}
	v, err := s.machine.show(ctx)
	if err != nil || !v.live() || !v.same(s.last) {
		return errEvidence
	}
	s.last = v
	// Never manufacture a new as-of time while a read is in progress.
	if !v.job.idle() {
		return nil
	}
	// Avoid racing the timer into the account-pending part of a new read.
	// Leave the prior snapshot at its original age until the service is idle.
	next := s.first
	if now := s.now(); !now.Before(next) {
		next = next.Add((now.Sub(next)/(5*time.Minute) + 1) * 5 * time.Minute)
	}
	if next.Sub(s.now()) < 3*time.Second {
		return nil
	}
	data, err := s.machine.inspect(ctx, active)
	if err != nil {
		return errEvidence
	}
	after, err := s.machine.show(ctx)
	if err != nil || !after.live() || !after.same(v) {
		return errEvidence
	}
	s.last = after
	if !after.job.idle() || after.job["ExecMainStartTimestampMonotonic"] != v.job["ExecMainStartTimestampMonotonic"] {
		return nil
	}
	if !s.accept(data, active) || !s.intact() || !s.noVeto() || !s.now().Before(s.until) {
		return errEvidence
	}
	return s.publish(active, &data.Data, nil)
}

func (s *supervisor) run(ctx context.Context) error {
	s.began = s.now()
	s.previous = s.began
	s.first = time.UnixMilli(s.m.From).Add(150 * time.Second)
	s.until = time.UnixMilli(s.m.Until)
	if s.arm(ctx) != nil || ctx.Err() != nil || !s.validClaim() {
		return errEvidence
	}
	// After this boundary even a failed manager call can have scheduled work.
	// Never replay. Preserve direct terminal rollback independently of this UI.
	var cause string
	var at time.Time
	var unsafe bool
	if s.machine.launch(ctx) == nil && s.confirm(ctx) == nil {
		var next time.Time
		for {
			now := s.now()
			stop, err := s.intent("stop.request")
			marked, e := s.marker()
			if err != nil || e != nil || !s.withinClock() {
				unsafe = true
				break
			}
			if stop != nil && stop.Issued < s.m.Until {
				if stop.Issued < s.claimed.Issued || stop.Issued > now.UnixMilli() {
					unsafe = true
					break
				}
				cause, at = emergency, time.UnixMilli(stop.Issued)
				break
			}
			if !now.Before(s.until) {
				cause, at = expiry, s.until
				break
			}
			if marked || ctx.Err() != nil {
				break
			}
			if !now.Before(next) {
				if s.observe(ctx) != nil {
					// An ordinary stop or expiry may race the read-only sampling pass.
					// Reclassify once using the original deadline. Never issue a new start.
					stop, err = s.intent("stop.request")
					if err == nil && stop != nil && stop.Issued >= s.claimed.Issued && stop.Issued < s.m.Until && stop.Issued <= s.now().UnixMilli() {
						cause, at = emergency, time.UnixMilli(stop.Issued)
					} else if err == nil && !s.now().Before(s.until) {
						cause, at = expiry, s.until
					} else {
						unsafe = true
					}
					break
				}
				next = s.now().Add(refresh)
			}
			s.pause(ctx, poll)
		}
	}
	if at.IsZero() {
		at = s.now()
	}
	return s.drain(cause, at, unsafe)
}

// Run independently of a canceled foreground context. The fixed cap is
// measured from the original request or expiry, never from a later poll.
func (s *supervisor) drain(reason string, at time.Time, unsafe bool) error {
	remaining := drainLimit - time.Duration(s.now().UnixNano()-at.UnixNano())
	if remaining < 0 {
		remaining = 0
	}
	if remaining > drainLimit {
		remaining = drainLimit
		unsafe = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), remaining)
	defer cancel()
	end := s.now().Add(remaining)
	expired := func() bool {
		return ctx.Err() != nil || !s.now().Before(end) || s.now().UnixNano() >= at.Add(drainLimit).UnixNano()
	}
	forced := false
	escalate := func() {
		if forced {
			return
		}
		forced = true
		// Even if the original proof deadline has elapsed, still issue exactly
		// one safety stop. A late stop can never become a successful receipt.
		forceCtx, finish := context.WithTimeout(context.Background(), 2*time.Second)
		defer finish()
		_ = s.machine.force(forceCtx)
	}
	marked, err := s.marker()
	unsafe = unsafe || err != nil || !s.intact()
	if !marked && reason != expiry {
		if s.machine.veto(ctx, unsafe) != nil {
			escalate()
		}
		if yes, e := s.marker(); e != nil || !yes {
			escalate()
		}
	}
	if unsafe || expired() || s.last.watch == nil {
		escalate()
	}
	if s.publish("draining", nil, nil) != nil {
		escalate()
	}
	for !expired() {
		before, err := s.machine.show(ctx)
		if err != nil {
			escalate()
		} else if before.idle() && s.machine.empty() {
			s.pause(ctx, poll)
			after, e := s.machine.show(ctx)
			if e == nil && after.idle() && s.machine.empty() {
				if forced || reason == "" {
					return errEvidence
				}
				if before.ended(s.last) && after.ended(s.last) && s.complete(ctx, reason, at, expired) == nil {
					return nil
				}
				// A newly lost manager, changed invocation or failed final readback
				// cannot leave the last known good drain as the final authority.
			}
			escalate()
		}
		if end.Sub(s.now()) < 12*time.Second {
			escalate()
		}
		s.pause(ctx, poll)
	}
	escalate()
	return errEvidence
}

func (s *supervisor) complete(ctx context.Context, reason string, at time.Time, expired func() bool) error {
	data, err := s.machine.inspect(ctx, terminal)
	if err != nil || !s.accept(data, terminal) || data.At < at.UnixMilli() ||
		!s.machine.journal(ctx, s.last.watch["InvocationID"], at.UnixMilli()) {
		return errEvidence
	}
	last, err := s.machine.show(ctx)
	marked, e := s.marker()
	if err != nil || e != nil || marked != (reason == emergency) || !last.ended(s.last) || !s.machine.empty() ||
		!s.intact() || expired() {
		return errEvidence
	}
	verified := s.now()
	if verified.UnixNano() < at.UnixNano() || verified.UnixNano()-at.UnixNano() > int64(drainLimit) {
		return errEvidence
	}
	p := proof{reason, verified.UnixMilli(), true, true, true, true, true, true, true, true, true, true}
	return s.publish(terminal, &data.Data, &p)
}
