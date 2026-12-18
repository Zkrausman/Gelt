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
	trusted() bool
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
	claimed         signedStart
	prior           inspection
	last            units
	baseline        units
	job             jobObservation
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
	return s.supervised() == nil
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
	stop, err := s.stop()
	marked, e := s.marker()
	return err == nil && stop == nil && e == nil && !marked
}

func (s *supervisor) open() bool {
	t := s.now()
	return t.UnixMilli() >= s.m.Checked && t.UnixMilli() < s.m.From+startCutoff && t.Before(s.first.Add(-launchMargin))
}

func (s *supervisor) verifyReady(ctx context.Context) bool {
	if !s.intact() || !s.open() || !s.noVeto() {
		return false
	}
	v, err := s.machine.show(ctx)
	if err != nil || !v.stillIdle(s.baseline) || !s.machine.empty() {
		return false
	}
	data, err := s.machine.inspect(ctx, prepared)
	if err != nil || !s.accept(data, prepared) {
		return false
	}
	again, err := s.machine.show(ctx)
	if err != nil || !again.stillIdle(v) || !s.machine.empty() || !s.intact() || !s.open() || !s.noVeto() {
		return false
	}
	s.baseline = again
	return true
}

func (s *supervisor) validClaim() bool {
	i, err := s.start()
	now := s.now().UnixMilli()
	return err == nil && i != nil && *i == s.claimed && i.Issued <= now && now < i.Expires &&
		s.noVeto() && s.open() && s.now().UnixMilli() < i.Expires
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
		s.put("armed", armedCampaign{s.m.window, s.m.Signer}, false) != nil {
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
	var previous units
	for s.now().Before(limit) && s.now().Before(s.first) {
		if err := s.supervised(); err != nil {
			return err
		}
		if _, _, err := s.event(ctx); err != nil {
			return err
		}
		// Finish the bounded manager read even on terminal loss. A genuine
		// read error cannot safely select a code-executing latch.
		v, err := s.machine.show(context.WithoutCancel(ctx))
		if err != nil || !v.starting(previous, s.baseline, s.first) || !s.now().Before(limit) || !s.now().Before(s.first) {
			return errEvidence
		}
		previous = v
		if v.ready(s.first) {
			s.last = v
			return nil
		}
		s.pause(ctx, poll)
	}
	return errEvidence
}

// A manager query is not atomic across units. Tolerate only the two
// waiting/running edges of the scheduled one-shot. Never refresh a receipt
// on a mixed sample, a held read lease, or a transition between samples.
func (s *supervisor) scheduled(t time.Time) bool {
	return !t.Before(s.first) && t.Sub(s.first)%(5*time.Minute) < 96*time.Second
}

func (s *supervisor) nearEdge() bool {
	now := s.now()
	if s.until.Sub(now) <= 7*time.Second {
		return true
	}
	phase := (now.Sub(s.first) + 5*time.Minute) % (5 * time.Minute)
	return phase < 4*time.Second || phase >= 296*time.Second
}

func (s *supervisor) sample(ctx context.Context) (units, bool, error) {
	v, err := s.machine.show(ctx)
	if err != nil || !v.same(s.last) || !v.watching() || !s.trackJob(v) {
		return units{}, false, errEvidence
	}
	if v.live() {
		return v, false, nil
	}
	edge := (v.timer["SubState"] == "waiting" && v.reading()) || (v.timer["SubState"] == "running" && v.job.idle())
	if !s.scheduled(s.now()) || !edge {
		return units{}, false, errEvidence
	}
	stable, err := s.machine.show(ctx)
	if err != nil || !stable.same(v) || !stable.live() || !s.trackJob(stable) {
		return units{}, false, errEvidence
	}
	return stable, true, nil
}

func (s *supervisor) supervised() error {
	if !s.withinClock() || !s.machine.trusted() {
		return errEvidence
	}
	if !s.machine.healthy() {
		return errDetached
	}
	return nil
}

func (s *supervisor) observe(ctx context.Context) (bool, error) {
	if err := s.supervised(); err != nil {
		return false, err
	}
	if s.nearEdge() {
		return false, nil
	}
	v, moved, err := s.sample(ctx)
	if err != nil {
		return false, errEvidence
	}
	s.last = v
	if moved || !v.job.idle() || s.nearEdge() {
		return false, nil
	}
	data, inspectErr := s.machine.inspect(ctx, active)
	if inspectErr != nil && inspectErr != errInFlight {
		return false, errEvidence
	}
	after, moved, err := s.sample(ctx)
	if err != nil {
		return false, errEvidence
	}
	s.last = after
	if inspectErr == errInFlight {
		if !after.reading() || !s.scheduled(s.now()) {
			return false, errEvidence
		}
		return false, nil
	}
	if !s.accept(data, active) {
		return false, errEvidence
	}
	if err := s.supervised(); err != nil {
		return false, err
	}
	if moved || !after.job.idle() || after.job["ExecMainStartTimestampMonotonic"] != v.job["ExecMainStartTimestampMonotonic"] {
		return false, nil
	}
	return true, nil
}

const publishing = "publishing"

// Inspect the veto once, immediately before offering any new observation.
// A subsequent read cannot clear an already observed stop or contradiction.
func (s *supervisor) event(ctx context.Context) (string, time.Time, error) {
	stop, err := s.stop()
	marked, e := s.marker()
	now := s.now()
	if (err != nil && err != errPublishing) || e != nil || !s.withinClock() || !s.bound(s.claimed) ||
		(stop != nil && (stop.Issued < s.claimed.Issued || stop.Issued > now.UnixMilli())) {
		return "", now, errEvidence
	}
	if ctx.Err() != nil || !s.machine.healthy() {
		return "", now, errDetached
	}
	if err == errPublishing {
		return publishing, now, errVeto
	}
	if stop != nil && stop.Issued < s.m.Until {
		return emergency, time.UnixMilli(stop.Issued), errVeto
	}
	if !now.Before(s.until) {
		return expiry, s.until, errVeto
	}
	if marked {
		return "", now, errVeto
	}
	return "", now, nil
}

func (s *supervisor) monitor(ctx context.Context) (string, time.Time, bool) {
	var next time.Time
	var offer bool
	for {
		reason, now, err := s.event(ctx)
		if err != nil {
			return reason, now, err == errEvidence
		}
		if offer {
			if s.publish(active, &s.prior.Data, nil) != nil {
				return "", now, true
			}
			offer = false
			continue
		}
		if !now.Before(next) {
			offer, err = s.observe(context.WithoutCancel(ctx))
			if err != nil {
				// Lost evidence stays lost even if a legitimate veto or expiry
				// occurred inside the same manager or ledger query.
				return "", now, err != errDetached
			}
			next = s.now().Add(refresh)
			// Resume sampling promptly past an edge without touching the
			// running transaction or extending the UI freshness bound.
			if s.nearEdge() || s.last.reading() {
				next = s.now().Add(time.Second)
			}
			continue
		}
		s.pause(ctx, poll)
	}
}

func (s *supervisor) run(ctx context.Context) error {
	s.began = s.now()
	s.previous = s.began
	s.first = time.UnixMilli(s.m.From).Add(150 * time.Second)
	s.until = time.UnixMilli(s.m.Until)
	if s.arm(ctx) != nil || ctx.Err() != nil || !s.bound(s.claimed) || !s.validClaim() {
		return errEvidence
	}
	// After this boundary even a failed manager call can have scheduled work.
	// Never replay. Preserve direct terminal rollback independently of this UI.
	at := s.now()
	// Filesystem checks may span a millisecond boundary. The last
	// dispatch timestamp itself must still be inside the signed grant.
	if at.UnixMilli() < s.claimed.Issued || at.UnixMilli() >= s.claimed.Expires || ctx.Err() != nil {
		return errEvidence
	}
	if s.machine.launch(ctx) != nil {
		return s.drain("", at, true)
	}
	if err := s.confirm(ctx); err != nil {
		return s.drain("", at, err != errVeto && err != errDetached)
	}
	cause, at, unsafe := s.monitor(ctx)
	return s.drain(cause, at, unsafe)
}

// Run independently of a canceled foreground context. The fixed cap is
// measured from the original request or expiry, never from a later poll.
func (s *supervisor) drain(reason string, at time.Time, unsafe bool) error {
	// Detachment, manager errors and an owner veto may coincide. Neither
	// a lost terminal nor a later clean read can clear suspect custody.
	stop, stopErr := s.stop()
	if (stopErr != nil && stopErr != errPublishing) ||
		(stop != nil && (stop.Issued < s.claimed.Issued || stop.Issued > s.now().UnixMilli())) {
		unsafe = true
	} else if stop != nil && stop.Issued < at.UnixMilli() {
		at = time.UnixMilli(stop.Issued)
	}
	if at.After(s.until) {
		at = s.until
	}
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
		_ = s.publish("unknown", nil, nil)
	}
	marked, err := s.marker()
	unsafe = unsafe || err != nil || !s.machine.trusted() || !s.bound(s.claimed)
	// Preserve an independent ordinary STOP. A distinct STOP_ONLY still
	// vetoes an uncommitted latch on suspect custody, including at expiry.
	// Never write to a malformed channel or retry an uncertain write.
	if err == nil && (unsafe || (!marked && reason != expiry)) {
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
	if !forced {
		state := "draining"
		if reason == "" {
			state = "unknown"
		}
		if s.publish(state, nil, nil) != nil {
			escalate()
		}
	}
	// Drain is monotonic for each unit. Compare consecutive reads, so a
	// partially stopped unit cannot resume under the same invocation ID.
	previous := s.last
	for !expired() {
		before, err := s.machine.show(ctx)
		// A failed or replaced invocation and uncertain idle cgroups are
		// terminal on first observation, even if the manager later clears IDs.
		if forced {
			// Check twice after escalation. A failed unit can be quiet without
			// earning a successful receipt.
			if err == nil && before.quiet() && s.machine.empty() {
				s.pause(ctx, poll)
				after, e := s.machine.show(ctx)
				if e == nil && after.quiet() && s.machine.empty() {
					return errEvidence
				}
			}
		} else if err != nil || !before.draining(previous) || (before.idle() && !s.machine.empty()) {
			escalate()
		} else if before.idle() {
			s.pause(ctx, poll)
			after, e := s.machine.show(ctx)
			if e == nil && after.ended(before) && s.machine.empty() {
				if reason == "" {
					return errEvidence
				}
				if s.complete(ctx, reason, at, expired, after) == nil {
					return nil
				}
			}
			escalate()
		}
		previous = before
		if end.Sub(s.now()) < 12*time.Second {
			escalate()
		}
		s.pause(ctx, poll)
	}
	escalate()
	return errEvidence
}

func (s *supervisor) complete(ctx context.Context, reason string, at time.Time, expired func() bool, previous units) error {
	stop, err := s.stop()
	if err != nil || !s.bound(s.claimed) || (stop != nil && (stop.Issued < s.claimed.Issued || stop.Issued > s.now().UnixMilli())) {
		return errEvidence
	}
	if reason == publishing {
		if stop == nil || stop.Issued > at.UnixMilli() || stop.Issued >= s.m.Until {
			return errEvidence
		}
		reason, at = emergency, time.UnixMilli(stop.Issued)
	}
	if (reason == emergency && (stop == nil || stop.Issued != at.UnixMilli())) ||
		(reason == expiry && stop != nil && stop.Issued < s.m.Until) {
		return errEvidence
	}
	data, err := s.machine.inspect(ctx, terminal)
	if err != nil || !s.accept(data, terminal) || data.At < at.UnixMilli() ||
		!s.machine.journal(ctx, s.last.watch["InvocationID"], at.UnixMilli()) {
		return errEvidence
	}
	last, err := s.machine.show(ctx)
	if err != nil || !last.ended(previous) || !s.machine.empty() || !s.intact() || !s.bound(s.claimed) {
		return errEvidence
	}
	// The final inspection and journal reads run in other processes.
	// Require the original marker and the same pinned request afterwards.
	marked, e := s.marker()
	final, readErr := s.stop()
	if e != nil || marked != (reason == emergency) || readErr != nil || (stop == nil) != (final == nil) ||
		(stop != nil && *stop != *final) || expired() {
		return errEvidence
	}
	verified := s.now()
	if verified.UnixNano() < at.UnixNano() || verified.UnixNano()-at.UnixNano() > int64(drainLimit) {
		return errEvidence
	}
	p := proof{reason, at.UnixMilli(), verified.UnixMilli(), true, true, true, true, true, true, true, true, true, true}
	return s.publish(terminal, &data.Data, &p)
}
