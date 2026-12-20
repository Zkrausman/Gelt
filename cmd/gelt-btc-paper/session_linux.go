//go:build gelt_btc_paper

package main

import (
	"context"
	"net/http"
	"time"

	"gelt/pkg/broker"
)

// Only test transports implement this private interface. In particular,
// neither fixedTransport nor a nil/default HTTP client can enter a session.
type replayTransport interface {
	http.RoundTripper
	offlinePaperReplay()
}

type dailyInput struct {
	seed, signal    broker.BTCDaily
	seedAt, knownAt instant
}

// Read both native windows from the qualified collector's typed output.
// Local acceptance can follow validation, never precede it.
func (d dailyInput) gate(start instant, prior store, pin, release string) (breakoutGate, error) {
	for _, w := range []broker.BTCDaily{d.seed, d.signal} {
		if !w.ValidTiming() || w.Started.Before(start.UTC) || w.Started.Before(w.End) {
			return breakoutGate{}, errHold
		}
	}
	if len(d.signal.Closes) != 1 || d.seed.AsOf.After(d.seedAt.UTC) || d.signal.AsOf.After(d.knownAt.UTC) ||
		d.signal.Started.Before(d.signal.End.Add(30*time.Second)) {
		return breakoutGate{}, errHold
	}
	return breakoutGate{
		prior: prior, priorPin: pin, priorRelease: release,
		seedEnd: d.seed.End, signalEnd: d.signal.End, seedAt: d.seedAt, knownAt: d.knownAt,
		priorCloses: d.seed.Closes, close: d.signal.Closes[0],
	}, nil
}

type paperSession struct {
	zero                         *terminalZero
	current                      runner
	approval                     string
	previous                     store
	previousPin, previousRelease string
}

// Advance one prepared session. No CLI dispatch, home selection, keys or
// observer callback. Recovery has priority over new data and time limits.
func (s paperSession) advance(ctx context.Context, d dailyInput) (receipt, error) {
	held := receipt{Hold: true, Status: "unresolved"}
	r := s.current
	if _, ok := r.api.rt.(replayTransport); !ok || r.state.dir == nil || r.now == nil || ctx.Err() != nil {
		return held, errHold
	}
	m, err := r.state.load(s.approval, r.release)
	if err != nil {
		return held, errHold
	}
	if !r.state.absent("intent") {
		if len(r.state.read("breakout")) != 64 {
			return held, errHold
		}
		out, err := r.rollback(ctx, m, "")
		if err != nil {
			return held, errHold
		}
		// Terminal evidence can retire the unfilled remainder only. The session
		// cannot authorize a new buy against an executed position.
		if out.settlement == nil || !same(out.FilledBTC, num("0")) {
			out.Hold = true
		}
		return out, nil
	}
	at := r.now()
	deadline := m.Start.UTC.Truncate(24 * time.Hour).Add(24*time.Hour + 120*time.Second)
	if m.remaining(at) <= 0 || !at.UTC.Before(deadline) {
		_ = r.state.stop()
		return held, errHold
	}
	g, err := d.gate(m.Start, s.previous, s.previousPin, s.previousRelease)
	if err != nil {
		return held, errHold
	}
	g.zero = s.zero
	bounded, err := r.forBreakout(m, g)
	if err != nil {
		return held, errHold
	}
	out, err := bounded.submitChecked(ctx, m, &g)
	if err != nil {
		return held, err
	}
	return out, nil
}
