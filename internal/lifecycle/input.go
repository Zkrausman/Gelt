// Package lifecycle simulates lifecycle decisions on offline fleet exports.
package lifecycle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

type decimal = money.Decimal

var (
	one           = money.Int(1)
	ErrTier3      = errors.New("TIER3_LOCKED_OWNER_GATE")
	digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")
)

type policy = Policy

// Policy separates historical qualification from forward observation.
type Policy struct {
	Capital              *CapitalProfile `json:"capital_profile,omitempty"`
	MinShadowForwardDays int             `json:"min_shadow_forward_days,omitempty"`
	MinShadowTrades      int             `json:"min_shadow_trades,omitempty"`
	MinPaperDays         int             `json:"min_paper_days,omitempty"`
	Schema               string          `json:"schema"`
	Days                 int             `json:"min_oos_days"`
	Trades               int             `json:"min_closed_trades"`
	Expectancy           decimal         `json:"min_net_expectancy_bps_2x"`
	Drawdown             decimal         `json:"max_drawdown_bps"`
	Correlation          decimal         `json:"max_pairwise_corr"`
	Age                  int64           `json:"max_feed_age_seconds"`
	Drift                decimal         `json:"max_slippage_drift_bps"`
	Allocator            string          `json:"allocator_mode"`
	Cap                  decimal         `json:"max_strategy_weight"`
	Reserve              decimal         `json:"min_cash_reserve"`
	Locked               bool            `json:"tier3_locked"`
	Cooldown             int             `json:"cooldown_bars,omitempty"`
}

type export struct {
	Schema string
	Mode   string `json:"mode"`
	Source struct {
		Mode, SHA256 string
		Start        time.Time
		Enrolled     map[string]time.Time
	}
	Expected time.Time `json:"expected_bar_ts"`
	Fleet    []shadowfleet.State
}

// Evidence is supplied per observed bar. Nil observations are never zeroes.
type evidence struct {
	Execution *ExecutionObservation `json:"execution,omitempty"`

	ShadowDays   *int           `json:"shadow_forward_days,omitempty"`
	ShadowTrades *int           `json:"shadow_trades,omitempty"`
	ID           string         `json:"strategy_id"`
	Mode         string         `json:"mode"`
	Config       string         `json:"rule_digest"`
	Bar          time.Time      `json:"bar_ts"`
	Start        string         `json:"initial_stage,omitempty"`
	Target       string         `json:"target_stage,omitempty"`
	Days         *int           `json:"oos_days"`
	Trades       *int           `json:"closed_trades"`
	Expectancy   *decimal       `json:"net_expectancy_bps_2x"`
	Correlation  *decimal       `json:"max_pairwise_corr"`
	Realized     *decimal       `json:"realized_slippage_bps"`
	Modeled      *decimal       `json:"modeled_slippage_bps"`
	Vol          *decimal       `json:"volatility"`
	Decay        *decayEvidence `json:"decay,omitempty"`
}

// Reject repeated fields (including case aliases) before encoding/json can
// silently replace a lock, digest or measurement with a later value.
func checkValue(d *json.Decoder, field, origin string) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	if origin == "initial_stage" && (token == nil || token == "") {
		switch field {
		case "execution", "wide_spread_deferred", "intended_notional_usd", "unfinished_notional_usd", "exposure_completion_bps":
			return errExecution
		}
	}
	if field == "tier3_locked" && token != true {
		return ErrTier3
	}
	switch token {
	case json.Delim('{'), json.Delim('['):
		seen := map[string]bool{}
		for d.More() {
			var key string
			if token == json.Delim('{') {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key = strings.ToLower(k.(string))
			}
			// Inspect the value first so a repeated unlock still returns ErrTier3.
			if err := checkValue(d, key, origin); err != nil {
				return err
			}
			if token == json.Delim('{') {
				if seen[key] {
					return errors.New("duplicate JSON field")
				}
				seen[key] = true
			}
		}
		_, err = d.Token()
	case live:
		if origin == "" || field != origin {
			return ErrTier3
		}
	}
	return err
}

func decode(raw []byte, dst any, strict bool) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	// Only the offline evidence and receipt validators can consume a
	// modeled live origin. Never allow a live target or snapshot stage.
	var origin string
	switch dst.(type) {
	case *[]evidence:
		origin = "initial_stage"
	case *Receipt, *Snapshot:
		origin = "from_stage"
	}
	if err := checkValue(d, "", origin); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing JSON")
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	if strict {
		d.DisallowUnknownFields()
	}
	return d.Decode(dst)
}

// DecodeSimulationInput applies the same duplicate-field and Tier 3 guards
// to the simulator's supplemental inventory fixture.
func DecodeSimulationInput(raw []byte, dst any) error { return decode(raw, dst, true) }

func parsePolicy(raw []byte) (policy, error) {
	var p policy
	if err := decode(raw, &p, true); err != nil {
		return p, err
	}
	if !p.Locked {
		return p, ErrTier3
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return p, err
	}
	for _, key := range strings.Fields("schema min_oos_days min_closed_trades min_net_expectancy_bps_2x max_drawdown_bps max_pairwise_corr max_feed_age_seconds max_slippage_drift_bps allocator_mode max_strategy_weight min_cash_reserve tier3_locked") {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return p, fmt.Errorf("missing policy field %s", key)
		}
	}
	// Existing v1 journals keep their original gate. v2 opts into the
	// separate burn-in even when all three new thresholds use defaults.
	for _, gate := range []struct {
		key      string
		value    *int
		fallback int
	}{
		{"min_shadow_forward_days", &p.MinShadowForwardDays, 7},
		{"min_shadow_trades", &p.MinShadowTrades, 15},
		{"min_paper_days", &p.MinPaperDays, 90},
	} {
		_, present := fields[gate.key]
		if present && (p.Schema != "lifecycle.policy.v2" || *gate.value <= 0) || !present && *gate.value != 0 {
			return p, fmt.Errorf("invalid policy field %s", gate.key)
		}
		if !present && p.Schema == "lifecycle.policy.v2" {
			*gate.value = gate.fallback
		}
	}
	if p.Schema == "lifecycle.policy.v2" && p.MinPaperDays < 90 {
		return p, errors.New("paper observation requires at least 90 days")
	}
	invalidThresholds := p.Days < 0 || p.Trades < 0 || p.Age < 0 || p.Cooldown < 0 || p.Drift.Sign() < 0 ||
		p.Drawdown.Sign() < 0 || p.Drawdown.Cmp(money.Int(10000)) > 0 ||
		p.Correlation.Sign() < 0 || p.Correlation.Cmp(one) > 0
	invalidWeights := p.Cap.Sign() <= 0 || p.Cap.Cmp(one) > 0 || p.Reserve.Sign() < 0 ||
		p.Reserve.Cmp(one) > 0 || strings.Contains(p.Cap.String()+p.Reserve.String(), "/")
	if (p.Schema != "lifecycle.policy.v1" && p.Schema != "lifecycle.policy.v2") || invalidThresholds || invalidWeights {
		return p, errors.New("invalid policy bounds")
	}
	if p.Capital != nil || p.Allocator == "top_k_concentrated" {
		if p.Schema != "lifecycle.policy.v2" || p.Allocator != "top_k_concentrated" ||
			p.Capital == nil || *p.Capital != Small500() || p.Reserve != money.MustParse("0.10") || p.Cap != one.Sub(p.Reserve) {
			return p, errors.New("invalid small500 policy")
		}
		return p, nil
	}
	switch p.Allocator {
	case "equal_weight", "inverse_vol", "risk_parity":
		return p, nil
	}
	return p, errors.New("unknown allocator")
}

func parseInputs(raw, extra []byte) (export, map[string]evidence, error) {
	var f export
	if err := decode(raw, &f, false); err != nil {
		return f, nil, err
	}
	mode := f.Source.Mode
	replay := mode == "replay" && f.Schema == "gelt.synthetic.replay.v1" && digestPattern.MatchString(f.Source.SHA256) && f.Expected.IsZero()
	forward := mode == "live-forward" && f.Schema == "gelt.shadowfleet.forward.v1" && f.Mode == mode && !f.Expected.IsZero()
	if (!replay && !forward) || (f.Mode != "" && f.Mode != mode) || f.Fleet == nil {
		return f, nil, errors.New("invalid fleet source or mode")
	}
	if forward {
		if f.Source.Start.IsZero() || f.Source.Start != f.Source.Start.UTC().Truncate(24*time.Hour) || f.Source.Enrolled == nil {
			return f, nil, errors.New("missing or invalid forward source")
		}
		for _, first := range f.Source.Enrolled {
			if first.IsZero() || first != first.UTC().Truncate(24*time.Hour) || first.Before(f.Source.Start.AddDate(0, 0, 2)) {
				return f, nil, errors.New("invalid forward enrollment")
			}
		}
	}
	states := map[string]shadowfleet.State{}
	for _, s := range f.Fleet {
		if s.Mode != mode || s.ID == "" || states[s.ID].ID != "" || !digestPattern.MatchString(s.Config) || s.Bars < 0 || s.Last.Nanosecond() != 0 {
			return f, nil, errors.New("invalid or duplicate fleet state")
		}
		if forward && (s.TradeFrom.IsZero() || !s.TradeFrom.Equal(f.Source.Enrolled[s.ID])) {
			return f, nil, errors.New("forward enrollment does not match trade_from")
		}
		states[s.ID] = s
	}
	var rows []evidence
	if extra != nil {
		if err := decode(extra, &rows, true); err != nil {
			return f, nil, err
		}
	}
	result := map[string]evidence{}
	for _, e := range rows {
		s, ok := states[e.ID]
		if !ok || result[e.ID].ID != "" || e.Mode != mode || e.Config != s.Config || !s.Last.Equal(e.Bar) {
			return f, nil, errors.New("unbound or duplicate evidence")
		}
		if e.Execution != nil {
			if !replay || !decayMidnight(e.Bar) {
				return f, nil, errExecution
			}
			if _, err := e.Execution.impaired(nil); err != nil {
				return f, nil, err
			}
		}
		if e.ShadowDays != nil && *e.ShadowDays < 0 || e.ShadowTrades != nil && *e.ShadowTrades < 0 || e.Days != nil && *e.Days < 0 || e.Trades != nil && *e.Trades < 0 || e.Correlation != nil && e.Correlation.Abs().Cmp(one) > 0 || e.Vol != nil && e.Vol.Sign() < 0 {
			return f, nil, errors.New("invalid evidence bounds")
		}
		result[e.ID] = e
	}
	return f, result, nil
}

// State uses big.Rat's text decoder for both fractions and decimals.
// Convert without projecting a repeating value through Fixed or float64.
func exact(r *big.Rat) (decimal, error) {
	if r == nil {
		return decimal{}, errors.New("missing rational")
	}
	places, finite := r.FloatPrec()
	if finite && places <= 4096 {
		return money.Parse(r.FloatString(places))
	}
	var v decimal
	err := json.Unmarshal([]byte(`"`+r.RatString()+`"`), &v)
	return v, err
}
