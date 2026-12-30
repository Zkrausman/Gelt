package risk

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"

	"gelt/internal/money"
)

// Tier3FixtureLimit bounds the synthetic JSON input before decoding.
const Tier3FixtureLimit = 256 << 10

// Tier3Readiness is an offline diagnostic. Neither status grants authority.
type Tier3Readiness struct {
	Status           string `json:"status"`
	Tier3Locked      bool   `json:"tier3_locked"`
	Reason           string `json:"reason,omitempty"`
	Sessions         int    `json:"sessions,omitempty"`
	MedianAbsDrift   string `json:"median_abs_drift_bps,omitempty"`
	StressedHeadroom string `json:"headroom_usd_2x,omitempty"`
}

// EvaluateTier3Readiness uses only the supplied synthetic fixture. In
// particular, no lifecycle policy, runtime breaker or owner grant is read.
func EvaluateTier3Readiness(raw []byte) Tier3Readiness {
	report := Tier3Readiness{Status: "HOLD", Tier3Locked: true, Reason: "invalid_evidence"}
	if len(raw) == 0 || len(raw) > Tier3FixtureLimit {
		return report
	}

	var schema string
	var locked bool
	var trips, breaches uint64
	var sessions []json.RawMessage
	var edge, fees, equity tier3Decimal
	if !tier3Object(raw, map[string]any{
		"schema":                          &schema,
		"tier3_locked":                    &locked,
		"completed_stage2_paper_sessions": &sessions,
		"breaker_trips":                   &trips,
		"owner_btc_floor_breaches":        &breaches,
		"pre_fee_edge_usd":                &edge,
		"round_trip_fees_usd":             &fees,
		"account_equity_usd":              &equity,
	}) || schema != "gelt.synthetic.tier3_readiness.v1" || !locked ||
		fees.Sign() <= 0 || equity.Sign() < 0 {
		return report
	}

	floor := money.MustParse("0.000207247")
	breaker := money.MustParse("425.00")
	drifts := make([]money.Decimal, len(sessions))
	for i, row := range sessions {
		var session int
		var drift, minEquity, minBTC tier3Decimal
		if !tier3Object(row, map[string]any{
			"session":        &session,
			"drift_bps":      &drift,
			"min_equity_usd": &minEquity,
			"min_owner_btc":  &minBTC,
		}) || session != i+1 {
			return report
		}
		// A claimed zero incident count cannot override an observed breach.
		if minEquity.Cmp(breaker) <= 0 || minBTC.Cmp(floor) < 0 {
			report.Reason = "soak_limit_violation"
			return report
		}
		drifts[i] = drift.Abs()
	}
	report.Sessions = len(sessions)
	if len(sessions) < 20 {
		report.Reason = "insufficient_sessions"
		return report
	}
	if trips != 0 || breaches != 0 {
		report.Reason = "soak_incident"
		return report
	}

	slices.SortFunc(drifts, money.Decimal.Cmp)
	n := len(drifts)
	median := drifts[(n-1)/2].Add(drifts[n/2]).Quo(money.Int(2))
	headroom := edge.Sub(fees.Mul(money.Int(2)))
	report.MedianAbsDrift = median.String()
	report.StressedHeadroom = headroom.String()
	switch {
	case median.Cmp(money.Int(10)) > 0:
		report.Reason = "excess_drift"
	case headroom.Sign() <= 0:
		report.Reason = "insufficient_headroom"
	case equity.Cmp(money.MustParse("2500.00")) < 0:
		report.Reason = "insufficient_equity"
	default:
		report.Status = "ELIGIBLE_FOR_OWNER_UNLOCK_REVIEW"
		report.Reason = ""
	}
	return report
}

// Require bounded plain decimal strings. Decimal's journal decoder also
// accepts exponents and recurring fractions, which are outside this schema.
type tier3Decimal struct{ money.Decimal }

func (d *tier3Decimal) UnmarshalJSON(raw []byte) error {
	var wire money.WireDecimal
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	v, err := money.Parse(wire.String())
	d.Decimal = v
	return err
}

// Decode each required key exactly once. Struct decoding alone permits
// case aliases, last-key wins and null silently leaving a zero counter.
func tier3Object(raw []byte, required map[string]any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || required[name] == nil {
			return false
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, required[name]) != nil {
			return false
		}
		delete(required, name)
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || len(required) != 0 {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}
