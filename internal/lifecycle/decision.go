package lifecycle

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/pkg/notify"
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

func (r Receipt) events() []notify.Event {
	var out []notify.Event
	send := func(kind notify.EventType, severity notify.AlertSeverity, reason string) {
		out = append(out, notify.Event{Type: kind, Severity: severity, StrategyID: r.ID, Message: "offline " + r.To + " " + reason})
	}
	if r.From != r.To {
		switch r.To {
		case demoted:
			send(notify.StrategyDemoted, notify.SeverityWarning, r.Reason)
		case paused, retired:
			send(notify.CircuitBreakerTripped, notify.SeverityCritical, r.Reason)
		default:
			send(notify.StrategyPromoted, notify.SeverityInfo, r.Reason)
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
		e.Realized == nil || e.Modeled == nil || p.Allocator != "equal_weight" && e.Vol == nil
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
	case from == demoted && (m["loss_watch"] == "1" || m["slippage_watch"] == "1"):
		r.Reason = "WATCH"
	case from == demoted:
		count, _ := strconv.Atoi(prior.Metrics["clean_bars"])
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
	r.Key = r.key(s.Last)
	return r, nil
}
