//go:build gelt_btc_paper

package main

import (
	"testing"
	"time"
)

// Both fixtures have the same synthetic account and different physical
// journals. No operational entry, owner directory, key or network is used.
func successor(t *testing.T) (*fixture, plan, breakoutGate, *fixture) {
	old := setup(t)
	pin := old.arm()
	f := setup(t)
	end := f.now.UTC
	f.now.UTC = end.Add(-time.Hour)
	args := f.prepare()
	args[3] = f.now.UTC.Add(24 * time.Hour).Format(time.RFC3339)
	approval := f.perform(args...).Approval
	f.perform("--verify-rollback", approval)
	m, err := f.runner().state.load(approval, release)
	if err != nil {
		t.Fatal(err)
	}
	g := breakoutGate{prior: old.runner().state, priorPin: pin, priorRelease: release, seedAt: f.now, seedEnd: end.Add(-24 * time.Hour), signalEnd: end, priorCloses: make([]string, 150), close: "100.01"}
	for i := range g.priorCloses {
		g.priorCloses[i] = "100"
	}
	f.now.UTC = end.Add(30 * time.Second)
	f.now.Boot += int64(time.Hour + 30*time.Second)
	g.knownAt = f.now
	return f, m, g, old
}

func attempt(t *testing.T, r runner, m plan, g breakoutGate) error {
	t.Helper()
	bounded, err := r.forBreakout(m, g)
	if err != nil {
		return err
	}
	_, err = bounded.submit(t.Context(), m)
	return err
}

func TestHeadlessPriorHold(t *testing.T) {
	f, m, g, old := successor(t)
	old.lost = true
	old.deny("--submit-once", g.priorPin)
	old.missing = true
	old.deny("--inspect", g.priorPin)
	before := string(g.prior.read("intent"))
	if before == "" || old.posts != 1 || old.lookups != 1 {
		t.Fatal("missing predecessor")
	}
	for range 2 {
		g.prior = old.runner().state
		r := f.runner()
		r.api.key = "rotated"
		if attempt(t, r, m, g) == nil || f.posts != 0 || !r.state.absent("intent") || string(g.prior.read("intent")) != before {
			t.Fatal("unresolved predecessor admitted")
		}
	}
}

func TestHeadlessRefusals(t *testing.T) {
	for _, mode := range []string{"unstopped", "early", "missing", "stale", "tie", "short", "late", "stop", "elapsed", "commit-expiry", "wrong-pin"} {
		t.Run(mode, func(t *testing.T) {
			f, m, g, old := successor(t)
			r := f.runner()
			if mode != "unstopped" {
				old.perform("--stop")
			}
			switch mode {
			case "early":
				g.knownAt.UTC = g.signalEnd.Add(29 * time.Second)
			case "missing":
				g.close = ""
			case "stale":
				g.signalEnd = g.seedEnd
			case "tie":
				g.close = "100.00"
			case "short":
				g.priorCloses = g.priorCloses[:149]
			case "late":
				f.now.UTC = g.signalEnd.Add(120 * time.Second)
			case "stop":
				f.perform("--stop")
			case "elapsed":
				f.now.Boot = m.Start.Boot + int64(24*time.Hour)
			case "commit-expiry":
				r.now = func() instant {
					if !r.state.absent("intent") {
						f.now.Boot += int64(90 * time.Second)
					}
					return f.now
				}
			case "wrong-pin":
				g.priorPin = m.approval()
			}
			if attempt(t, r, m, g) == nil || f.posts != 0 {
				t.Fatal("unexpected grant")
			}
		})
	}
}

func TestHeadlessLostAck(t *testing.T) {
	f, m, g, old := successor(t)
	old.perform("--stop")
	f.lost = true
	if attempt(t, f.runner(), m, g) == nil || f.posts != 1 || f.client != m.client() {
		t.Fatal("expected uncertain original")
	}
	if attempt(t, f.runner(), m, g) == nil || f.posts != 1 {
		t.Fatal("duplicate")
	}
	got := f.perform("--inspect", m.approval())
	if !got.Hold || got.BrokerID != orderID || f.lookups != 1 || f.posts != 1 {
		t.Fatal("recovery")
	}
}

func TestHeadlessSignalConsumedBeforeIntent(t *testing.T) {
	f, m, g, old := successor(t)
	old.perform("--stop")
	r := f.runner()
	if _, err := r.forBreakout(m, g); err != nil {
		t.Fatal(err)
	}
	before := string(r.state.read("breakout"))
	g.close = "101"
	if attempt(t, f.runner(), m, g) == nil || f.posts != 0 || len(before) != 64 || string(r.state.read("breakout")) != before || !r.state.absent("intent") {
		t.Fatal("revised signal rearmed")
	}
}

func TestHeadlessCashCannotBecomeLong(t *testing.T) {
	f, m, g, old := successor(t)
	old.perform("--stop")
	g.close = "100.00"
	if attempt(t, f.runner(), m, g) == nil {
		t.Fatal("tie admitted")
	}
	r := f.runner()
	before := string(r.state.read("breakout"))
	g.close = "100.01"
	f.now.UTC = f.now.UTC.Add(time.Second)
	f.now.Boot += int64(time.Second)
	g.knownAt = f.now
	if attempt(t, f.runner(), m, g) == nil || f.posts != 0 || len(before) != 64 || string(r.state.read("breakout")) != before || !r.state.absent("intent") {
		t.Fatal("revised CASH decision rearmed")
	}
}
