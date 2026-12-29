package lifecycle

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"gelt/internal/money"
)

// IsCappedCore keeps the router and checkpoint on the same exact IDs.
func IsCappedCore(id string) bool {
	switch id {
	case "lowvol-capped-core", "barbell500-lowvol-capped-core-fixed", "barbell500-lowvol-capped-core-invvol":
		return true
	}
	return false
}

// Keep the most recent suppressed trip for each sleeve. Its receipt is
// immutable. Later clean observations cannot establish that the exit filled.
type coreRetryExit struct {
	Seq         int
	Key, Reason string
}

// A non-breach invalidation revokes credit without replacing the last
// exit. Only the latest reset matters when counting consecutive bars.
type coreRetryReset struct {
	Seq int
	Key string
}

func (pin *checkpoint) validateCoreRetries(rows []Receipt, mode string, p Policy) error {
	bound := func(id string, seq int, key string) bool {
		return mode == "replay" && p.Schema == "lifecycle.policy.v2" && IsCappedCore(id) &&
			seq > 0 && seq <= len(rows) && rows[seq-1].Key == key && rows[seq-1].ID == id
	}
	for id, reset := range pin.CoreResets {
		if !bound(id, reset.Seq, reset.Key) {
			return errors.New("unbound capped-core retry reset")
		}
	}
	for id, exit := range pin.CoreExits {
		if !bound(id, exit.Seq, exit.Key) {
			return errors.New("unbound capped-core retry exit")
		}
		switch exit.Reason {
		case "CUSUM", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT", "HARD_BREAKER", "HALTED":
		default:
			return errors.New("invalid capped-core retry reason")
		}
	}
	return nil
}

func (pin *checkpoint) recordCoreRetry(prior, retry Receipt, p Policy) error {
	if retry.Mode != "replay" || p.Schema != "lifecycle.policy.v2" || !IsCappedCore(retry.ID) ||
		pin.CoreExits[retry.ID].Key == prior.Key {
		return nil
	}
	// The next stage's burn-in test cannot revoke a completed cooldown.
	// Still check current drift, detectors, freshness and watches.
	if prior.Reason == "COOLDOWN_COMPLETE" && retry.Reason == "SHADOW_BURN_IN" {
		retry.Reason = prior.Reason
	}
	reason, healthy, err := coreHealth(retry, p)
	if err != nil || healthy {
		return err
	}
	if reason == "" {
		if pin.CoreResets == nil {
			pin.CoreResets = make(map[string]coreRetryReset)
		}
		pin.CoreResets[retry.ID] = coreRetryReset{Seq: prior.Seq, Key: prior.Key}
		return nil
	}
	if pin.CoreExits == nil {
		pin.CoreExits = make(map[string]coreRetryExit)
	}
	pin.CoreExits[retry.ID] = coreRetryExit{Seq: prior.Seq, Key: prior.Key, Reason: reason}
	return nil
}

// CappedCoreGate is an offline projection of a verified replay. The last
// exit survives recovery because a receipt alone cannot prove settlement.
type CappedCoreGate struct {
	ExitKey, ExitReason string
	Trip, Eligible      bool
	Healthy             int
}

type coreStreak struct {
	CappedCoreGate
	last time.Time
}

// CappedCoreReentry uses the same inputs as Preview. Replay the full chain,
// not the snapshot's bounded display tail or a caller-supplied streak.
func (sim Simulation) CappedCoreReentry(id string, policyJSON, fleet, extra []byte) (CappedCoreGate, error) {
	var s coreStreak
	p, err := parsePolicy(policyJSON)
	if err != nil {
		return CappedCoreGate{}, err
	}
	r := sim.Latest[id]
	if !sim.Snapshot.Locked || r.To == live {
		return CappedCoreGate{}, ErrTier3
	}
	if r.ID != id || id == "" || r.Mode != "replay" || p.Schema != "lifecycle.policy.v2" {
		return CappedCoreGate{}, errors.New("unbound capped-core replay")
	}
	exit := sim.Snapshot.coreExits[id]
	reset := sim.Snapshot.coreResets[id]
	var before Receipt
	for _, prior := range sim.Committed {
		if prior.ID == id {
			if prior.Seq < r.Seq {
				before = prior
			}
			// Apply the checkpoint to this local copy only, at the original
			// position in the streak, including when replaying a cached prefix.
			if prior.Key == exit.Key {
				prior.Reason = exit.Reason
			}
			if err := s.observe(prior, p); err != nil {
				return CappedCoreGate{}, err
			}
			if prior.Key == reset.Key {
				s.Healthy, s.Eligible = 0, false
			}
		}
	}
	if r.Seq > len(sim.Committed) {
		if err := s.observe(r, p); err != nil {
			return CappedCoreGate{}, err
		}
		return s.CappedCoreGate, nil
	}

	// Preview suppresses duplicate bar keys. A retry cannot earn credit,
	// but its current observations can be worse than the committed ones
	// (e.g. 11 bps against a generic policy allowing 15).
	f, rows, err := parseInputs(fleet, extra)
	if err != nil {
		return CappedCoreGate{}, err
	}
	for _, state := range f.Fleet {
		if state.ID != id {
			continue
		}
		e := rows[id]
		if e.Target == r.To {
			e.Target = ""
		}
		// Check an earned recovery from the same stage as its original
		// observation. Advancing from shadow again would apply next bar's
		// burn-in requirements to a completed cooldown.
		basis := r
		if s.Eligible && s.ExitKey != "" {
			basis = before
		}
		observation, err := decide(state, e, basis, sim.Snapshot.Generated, f.Expected, p)
		if err != nil {
			return CappedCoreGate{}, err
		}
		reason, healthy, err := coreHealth(observation, p)
		if err != nil {
			return CappedCoreGate{}, err
		}
		if reason != "" && !s.Trip {
			s.Trip, s.ExitKey, s.ExitReason = true, r.Key, reason
		}
		if !healthy {
			s.Healthy = 0
		}
		// A clean retry preserves earned recovery without issuing a new
		// initial qualification or incrementing the committed streak.
		s.Eligible = s.Eligible && s.ExitKey != "" && healthy
		return s.CappedCoreGate, nil
	}
	return CappedCoreGate{}, errors.New("missing capped-core observation")
}

func (s *coreStreak) observe(r Receipt, p Policy) error {
	bar, err := r.bar()
	if err != nil {
		return err
	}
	reason, healthy, err := coreHealth(r, p)
	if err != nil {
		return err
	}
	s.Trip, s.Eligible = reason != "", false
	if s.Trip {
		s.ExitKey, s.ExitReason = r.Key, reason
	}
	if !healthy || !decayMidnight(bar) || !bar.Equal(s.last.AddDate(0, 0, 1)) {
		s.Healthy = 0
	}
	s.last = bar
	if !healthy || !decayMidnight(bar) {
		return nil
	}
	if s.ExitKey == "" {
		s.Eligible = r.To == paper
		return nil
	}
	// A demoted receipt can carry a lower count after a checkpointed
	// same-bar reset. It can never supply credit we didn't observe.
	s.Healthy++
	if r.From == demoted {
		count, err := strconv.Atoi(r.Metrics["clean_bars"])
		if err != nil || count < 1 {
			return errors.New("invalid capped-core cooldown count")
		}
		s.Healthy = min(s.Healthy, count)
	}
	s.Eligible = p.Cooldown > 0 && s.Healthy >= p.Cooldown &&
		(r.To == paper || r.To == shadow && r.Reason == "COOLDOWN_COMPLETE")
	return nil
}

// Use the native lifecycle's detector vocabulary. ALPHA_DECAY is the
// slow loss CUSUM. A positive breach takes precedence over missing inputs.
func coreHealth(r Receipt, p Policy) (string, bool, error) {
	switch r.Reason {
	case "ALPHA_DECAY", "CUSUM":
		return "CUSUM", false, nil
	case "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT", "HARD_BREAKER", "HALTED":
		return r.Reason, false, nil
	}
	if r.To == demoted && r.From != demoted {
		return r.Reason, false, nil
	}
	m := r.Metrics
	complete := true
	for _, check := range []struct {
		key, reason string
		limit       money.Decimal
		inclusive   bool
	}{
		{"drawdown_bps", "DRAWDOWN_BREACH", p.Drawdown, false},
		{"slippage_drift_bps", "SLIPPAGE_DRIFT", money.Int(10), false},
		{"decay_slippage_drift_bps", "SLIPPAGE_DRIFT", money.Int(10), false},
		{"fast_down", "FAST_BREAK", money.Int(11), true},
		{"fast_up", "FAST_BREAK", money.Int(11), true},
		{"slow_loss", "CUSUM", money.Int(14), true},
	} {
		text := m[check.key]
		if text == "" {
			complete = false
			continue
		}
		var value money.Decimal
		if json.Unmarshal([]byte(strconv.Quote(text)), &value) != nil {
			return "", false, errors.New("invalid capped-core metric")
		}
		cmp := value.Cmp(check.limit)
		if cmp > 0 || cmp == 0 && check.inclusive {
			return check.reason, false, nil
		}
	}
	if m["halted"] == "1" {
		return "HALTED", false, nil
	}
	clean := complete && m["stale"] == "" && m["loss_watch"] == "" && m["slippage_watch"] == ""
	switch r.Reason {
	case "COOLDOWN", "COOLDOWN_COMPLETE", "POLICY_PASSED", "HOLD":
		return "", clean && (r.To == paper || r.To == shadow || r.To == demoted), nil
	}
	return "", false, nil
}
