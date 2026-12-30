package lifecycle

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gelt/internal/alerts"
	"gelt/internal/audit"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

const (
	shadow        = "shadow_active"
	paper         = "paper_allocated"
	live          = "live_allocated"
	demoted       = "demoted"
	paused        = "paused"
	retired       = "retired"
	frozen        = "PROMOTION_FROZEN_STALE_FEED"
	receiptSchema = "gelt.lifecycle.receipt.v1"
)

var next = map[string]string{"proposed": "compiled", "compiled": "qualified", "qualified": shadow, shadow: paper, paper: demoted, live: demoted, demoted: paused, paused: retired}

type Receipt struct {
	Schema  string            `json:"schema"`
	Seq     int               `json:"seq"`
	At      time.Time         `json:"ts_utc"`
	ID      string            `json:"strategy_id"`
	From    string            `json:"from_stage"`
	To      string            `json:"to_stage"`
	Digest  string            `json:"rule_digest"`
	Mode    string            `json:"mode"`
	Reason  string            `json:"reason_code"`
	Metrics map[string]string `json:"metrics"`
	Policy  string            `json:"policy_version"`
	Key     string            `json:"idempotency_key"`
}

func (r Receipt) key(bar time.Time) string {
	// Fixed-width UTC daily timestamp, closed stage vocabulary and SHA-256 hex.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(r.ID+bar.UTC().Format(time.RFC3339)+r.To+r.Digest)))
}

func (r Receipt) bar() (time.Time, error) {
	sec, err := strconv.ParseInt(r.Metrics["bar_unix"], 10, 64)
	return time.Unix(sec, 0).UTC(), err
}

// DisplayMetric projects recurring decimals for human readers only.
func (r Receipt) DisplayMetric(name string) (string, error) {
	var value decimal
	if err := json.Unmarshal([]byte(strconv.Quote(r.Metrics[name])), &value); err != nil {
		return "", err
	}
	if strings.Contains(value.String(), "/") {
		display, err := money.Parse(value.Fixed(8))
		return display.String(), err
	}
	return value.String(), nil
}

func (r Receipt) events() []audit.Event {
	var out []audit.Event
	send := func(kind audit.EventType, severity alerts.AlertSeverity, reason string) {
		out = append(out, audit.Event{Type: kind, Severity: severity, StrategyID: r.ID, Message: "offline " + r.To + " " + reason})
	}
	if r.From != r.To {
		switch r.To {
		case demoted:
			send(audit.StrategyDemoted, alerts.SeverityWarning, r.Reason)
		case paused, retired:
			send(audit.CircuitBreakerTripped, alerts.SeverityCritical, r.Reason)
		default:
			send(audit.StrategyPromoted, alerts.SeverityInfo, r.Reason)
		}
	}
	return out
}

func measurement(s shadowfleet.State, e evidence, now, expected time.Time, p policy) (map[string]string, string, error) {
	m := map[string]string{"bar_unix": strconv.FormatInt(s.Last.Unix(), 10)}
	age := now.Unix() - s.Last.Unix()
	if s.Last.IsZero() || s.Freshness != "current" || s.Bars == 0 || s.Last.After(now) || age > p.Age || age == p.Age && now.Nanosecond() > 0 || !expected.IsZero() && !expected.Equal(s.Last) {
		m["stale"] = "1"
	}
	if s.Freshness == "halted" {
		m["halted"] = "1"
	}
	if e.Vol != nil {
		m["volatility"] = e.Vol.String()
	}
	if e.Days != nil {
		m["oos_days"] = strconv.Itoa(*e.Days)
	}
	if e.Trades != nil {
		m["closed_trades"] = strconv.Itoa(*e.Trades)
	}
	if e.Expectancy != nil {
		m["net_expectancy_bps_2x"] = e.Expectancy.String()
	}
	if e.Correlation != nil {
		m["max_pairwise_corr"] = e.Correlation.String()
	}
	if s.Drawdown != nil {
		dd, err := exact(s.Drawdown)
		if err != nil || dd.Sign() < 0 {
			return nil, "", errors.New("invalid drawdown")
		}
		bps := dd.Mul(money.Int(10000))
		if !bps.Valid() {
			return nil, "", errors.New("drawdown out of range")
		}
		m["drawdown_bps"] = bps.String()
		if bps.Cmp(p.Drawdown) > 0 {
			return m, "DRAWDOWN_BREACH", nil
		}
	}
	if e.Realized != nil && e.Modeled != nil {
		drift := e.Realized.Sub(*e.Modeled)
		if !drift.Valid() {
			return nil, "", errors.New("drift out of range")
		}
		m["slippage_drift_bps"] = drift.String()
		if drift.Cmp(p.Drift) > 0 {
			return m, "SLIPPAGE_DRIFT", nil
		}
	}
	bookMissing := s.Drawdown == nil || s.TradeFrom.IsZero() || s.Last.Before(s.TradeFrom) ||
		s.Initial == nil || s.Initial.Sign() <= 0 || s.Equity == nil || s.Equity.Sign() <= 0 ||
		s.Peak == nil || s.Peak.Cmp(s.Equity) < 0 || len(s.Legs) == 0
	evidenceMissing := e.Days == nil || e.Trades == nil || e.Expectancy == nil || e.Correlation == nil ||
		e.Realized == nil || e.Modeled == nil || p.Allocator != "equal_weight" && p.Capital == nil && e.Vol == nil
	if bookMissing || evidenceMissing {
		return m, "INSUFFICIENT_EVIDENCE", nil
	}
	if *e.Days < p.Days || *e.Trades < p.Trades || e.Expectancy.Cmp(p.Expectancy) < 0 || e.Correlation.Abs().Cmp(p.Correlation) > 0 {
		return m, "QUALIFICATION_FAILED", nil
	}
	return m, "", nil
}

func decide(s shadowfleet.State, e evidence, prior Receipt, now, expected time.Time, p policy) (Receipt, error) {
	if e.Target == live || !p.Locked || e.Start == live && s.Mode != "replay" {
		return Receipt{}, ErrTier3
	}
	// A modeled origin cannot replace an existing stage. Permit only
	// a retry of the original replay bar that already demoted.
	if e.Start == live && prior.To != "" {
		last, err := prior.bar()
		if err != nil || !last.Equal(s.Last) || prior.From != live || prior.To != demoted {
			return Receipt{}, ErrTier3
		}
	}
	from := prior.To
	if from == "" {
		from = e.Start
		if from == "" {
			from = shadow
		}
		if from != "proposed" && from != "compiled" && from != "qualified" && from != shadow && from != live {
			return Receipt{}, errors.New("invalid initial stage")
		}
	}
	m, failure, err := measurement(s, e, now, expected, p)
	if err != nil {
		return Receipt{}, err
	}
	signal, err := decaySignal(e, prior, s.Last, m, p)
	if err != nil {
		return Receipt{}, err
	}
	// Existing hard breaches retain precedence. Missing telemetry must
	// never hide a qualification failure or count as clean recovery.
	if failure == "" || (failure == "QUALIFICATION_FAILED" || failure == "INSUFFICIENT_EVIDENCE") && signal != "" && signal != "INSUFFICIENT_EVIDENCE" {
		failure = signal
	}
	execution, err := executionSignal(e.Execution, prior, s.Last, m)
	if err != nil {
		return Receipt{}, err
	}
	// A single impaired session is a watch, never a funded exit. Do not
	// override a risk breach, explicit safety request or actual price drift.
	if execution == ExecutionStarvation && e.Target == "" && (failure == "" || failure == "INSUFFICIENT_EVIDENCE") ||
		execution == "INSUFFICIENT_EVIDENCE" && failure == "" {
		failure = execution
	}
	failure = forwardGate(s, e, prior, from, m, p, failure)
	r := Receipt{Schema: receiptSchema, At: now, ID: s.ID, From: from, To: from, Digest: s.Config, Mode: s.Mode, Metrics: m, Policy: p.Schema, Reason: "HOLD"}
	allocated := from == paper || from == live
	if e.Target != "" && (e.Target != next[from] || (!allocated && from != demoted && from != paused)) {
		return Receipt{}, errors.New("invalid safety target")
	}
	switch {
	case allocated && failure != "" && failure != "INSUFFICIENT_EVIDENCE":
		r.To, r.Reason = demoted, failure
	case e.Target != "":
		r.To, r.Reason = e.Target, "SAFETY_REQUEST"
	case from == live:
		return Receipt{}, ErrTier3
	case from == demoted && s.Freshness == "halted":
		r.To, r.Reason = paused, "HALTED"
	case m["stale"] == "1":
		r.Reason = frozen
	case failure != "":
		r.Reason = failure
	case execution == executionWatch:
		r.Reason = executionWatch
	case from == demoted && (m["loss_watch"] == "1" || m["slippage_watch"] == "1"):
		r.Reason = "WATCH"
	case from == demoted:
		count, _ := strconv.Atoi(prior.Metrics["clean_bars"])
		if last, _ := prior.bar(); m["execution_streak"] != "" && !s.Last.Equal(last.AddDate(0, 0, 1)) {
			count = 0
		}
		count++
		m["clean_bars"] = strconv.Itoa(count)
		r.Reason = "COOLDOWN"
		if p.Cooldown > 0 && count >= p.Cooldown {
			r.To, r.Reason = shadow, "COOLDOWN_COMPLETE"
		}
	case from != paper && from != paused && from != retired:
		r.To, r.Reason = next[from], "POLICY_PASSED"
	}
	if from == live && r.To != demoted {
		return Receipt{}, ErrTier3
	}
	if p.Schema == "lifecycle.policy.v2" && from == shadow && r.To == paper {
		m["paper_days"] = "0"
		m["owner_gate_required"] = "1"
	}
	r.Key = r.key(s.Last)
	return r, nil
}

// forwardGate never grants a live transition. It records the tenure of
// the current paper spell separately from cumulative shadow observations.
func forwardGate(s shadowfleet.State, e evidence, prior Receipt, from string, m map[string]string, p Policy, failure string) string {
	if p.Schema != "lifecycle.policy.v2" {
		return failure
	}
	days, _ := strconv.Atoi(prior.Metrics["shadow_forward_days"])
	trades, _ := strconv.Atoi(prior.Metrics["shadow_trades"])
	current := from == shadow && m["stale"] == "" && e.ShadowDays != nil && e.ShadowTrades != nil &&
		*e.ShadowDays >= days && *e.ShadowTrades >= trades &&
		!s.TradeFrom.IsZero() && *e.ShadowDays <= s.Bars && *e.ShadowDays <= int(s.Last.Sub(s.TradeFrom)/(24*time.Hour))+1
	if current {
		days, trades = *e.ShadowDays, *e.ShadowTrades
	}
	m["shadow_forward_days"], m["shadow_trades"] = strconv.Itoa(days), strconv.Itoa(trades)
	if from == paper {
		age := 0
		last, err := prior.bar()
		if err == nil && s.Last.Equal(last.AddDate(0, 0, 1)) && failure == "" && m["stale"] == "" {
			age, _ = strconv.Atoi(prior.Metrics["paper_days"])
			age++
		}
		m["paper_days"] = strconv.Itoa(age)
		if age >= p.MinPaperDays {
			m["paper_age_met"] = "1"
		}
		m["owner_gate_required"] = "1"
	}
	if from == shadow && failure == "" && (!current || days < p.MinShadowForwardDays || trades < p.MinShadowTrades) {
		return "SHADOW_BURN_IN"
	}
	return failure
}

// Simulation describes a single read-only evaluation. Latest includes all
// strategies, even when the snapshot's 20-receipt display window truncates a
// batch. Committed is the full verified prefix before this evaluation.
type Simulation struct {
	Symbols   map[string]string
	Snapshot  Snapshot
	Latest    map[string]Receipt
	Committed []Receipt
}

// Preview evaluates a synthetic replay against an optional, already committed
// replay history. It never appends receipts or changes the checkpoint.
func Preview(dir string, policyJSON, fleetJSON, extra []byte, at time.Time) (Simulation, error) {
	return (*ReplayHistory)(nil).Preview(dir, policyJSON, fleetJSON, extra, at)
}

// Preview requires the same complete, shared-locked checkpoint as Preview.
func (c *ReplayHistory) Preview(dir string, policyJSON, fleetJSON, extra []byte, at time.Time) (Simulation, error) {
	var result Simulation
	p, err := parsePolicy(policyJSON)
	if err != nil {
		return result, err
	}
	f, rows, err := parseInputs(fleetJSON, extra)
	if err != nil {
		return result, err
	}
	if p.Schema != "lifecycle.policy.v2" || f.Source.Mode != "replay" || len(f.Fleet) == 0 || at.IsZero() {
		return result, errors.New("simulation requires v2 policy, synthetic replay and timestamp")
	}
	var pin checkpoint
	var data []byte
	var binding string
	if dir == "" {
		pin.Gaps = map[string]bool{}
		pin.CooldownResets = map[string]string{}
	} else {
		lock, err := os.Open(dir) // #nosec G304 -- operator-specified offline replay directory
		if err != nil {
			return result, err
		}
		defer func() { _ = lock.Close() }()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
			return result, err
		}
		data, err = os.ReadFile(filepath.Join(dir, "receipts.jsonl")) // #nosec G304 -- fixed offline journal name
		if err != nil {
			return result, err
		}
		binding = fmt.Sprintf("replay:%s:%x", f.Source.SHA256, sha256.Sum256(policyJSON))
		if err := verify(dir, binding, data, false, &pin); err != nil {
			return result, err
		}
		if pin.Size != len(data) || pin.Gaps == nil {
			return result, errors.New("incomplete simulation checkpoint")
		}
	}
	h, err := c.restore(dir, binding, data, "replay", p)
	if err != nil {
		return result, err
	}
	result.Committed = h.rows[:len(h.rows):len(h.rows)]
	result.Snapshot, err = h.evaluate(f, rows, p, at.UTC(), &pin)
	if err != nil {
		return Simulation{}, err
	}
	if p.Capital != nil {
		result.Symbols = map[string]string{}
		for _, state := range f.Fleet {
			if len(state.Legs) != 1 || state.Legs[0].Symbol == "" {
				return Simulation{}, errors.New("capital preview requires single-leg sleeves")
			}
			result.Symbols[state.ID] = state.Legs[0].Symbol
		}
	}
	result.Latest = h.latest
	return result, nil
}
