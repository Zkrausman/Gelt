package observer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/barbellpaper"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// SoakStats reports absolute total slippage and the signed sum of fee deltas.
// An empty group has no quantiles.
type SoakStats struct {
	Matched  int                `json:"matched_fills"`
	Median   *money.WireDecimal `json:"median_drift_bps"`
	P95      *money.WireDecimal `json:"p95_drift_bps"`
	Max      *money.WireDecimal `json:"max_drift_bps"`
	FeeDelta money.WireDecimal  `json:"fee_delta_bps"`
}

type SoakKPIVerdict struct {
	Verdict  string `json:"verdict"`
	Reason   string `json:"reason,omitempty"`
	MinFills int    `json:"min_fills"`
	SoakStats
	BySleeve        map[string]SoakStats `json:"by_sleeve"`
	BySide          map[string]SoakStats `json:"by_side"`
	UnmatchedShadow int                  `json:"unmatched_shadow"`
	UnmatchedPaper  int                  `json:"unmatched_paper"`
	Partial         int                  `json:"partial_fills"`
	Rejected        int                  `json:"rejected"`
	Locked          bool                 `json:"tier3_locked"`
	FloorHeld       bool                 `json:"btc_floor_held"`
}

type soakGroup struct {
	drift []money.Decimal
	fees  money.Decimal
}

func (g *soakGroup) summarize() (SoakStats, money.Decimal, error) {
	n := len(g.drift)
	fees, err := driftWire(g.fees)
	stats := SoakStats{Matched: n, FeeDelta: fees}
	if err != nil || n == 0 {
		return stats, money.Decimal{}, err
	}
	// driftMedian sorts in place. Use nearest rank for the 95th percentile.
	median := driftMedian(g.drift)
	for _, item := range []struct {
		dst   **money.WireDecimal
		value money.Decimal
	}{{&stats.Median, median}, {&stats.P95, g.drift[n-1-n/20]}, {&stats.Max, g.drift[n-1]}} {
		v, err := driftWire(item.value)
		if err != nil {
			return SoakStats{}, money.Decimal{}, err
		}
		*item.dst = &v
	}
	return stats, median, nil
}

func soakSleeve(symbol string) string {
	if symbol == "BTC/USD" || symbol == "ETH/USD" {
		return "crypto"
	}
	if slices.Contains(etfshadow.Symbols(), symbol) {
		return "etf"
	}
	return ""
}

// soakOrder records the effective key for each shadow intent. A bar tuple
// can bridge a missing key for drift, but evidence must bind by durable key.
type soakOrder struct {
	key     string
	matched bool
}

func (v *SoakKPIVerdict) measure(shadow, paper []driftFill) ([]soakOrder, money.Decimal, error) {
	var zero money.Decimal
	idx, err := indexShadow(shadow)
	if err != nil {
		return nil, zero, err
	}
	if _, err := indexShadow(paper); err != nil {
		return nil, zero, errors.New("duplicate paper identity")
	}
	orders := make([]soakOrder, len(shadow))
	for i, s := range shadow {
		if soakSleeve(s.symbol) == "" {
			return nil, zero, errors.New("unsupported shadow symbol")
		}
		orders[i].key = s.key
	}
	groups := map[string]*soakGroup{"all": {}, "etf": {}, "crypto": {}, "buy": {}, "sell": {}}
	for _, p := range paper {
		sleeve := soakSleeve(p.symbol)
		if sleeve == "" {
			return nil, zero, errors.New("unsupported paper symbol")
		}
		i, ok := idx.match(shadow, p)
		if !ok {
			v.UnmatchedPaper++
			continue
		}
		if orders[i].matched {
			return nil, zero, errors.New("reused shadow intent")
		}
		s := shadow[i]
		row, _, drift, err := comparePair(s, p)
		if err != nil {
			return nil, zero, err
		}
		orders[i] = soakOrder{row.Key, true}
		fee := p.fee.Sub(s.fee)
		for _, name := range []string{"all", sleeve, p.side} {
			g := groups[name]
			g.drift = append(g.drift, drift)
			g.fees = g.fees.Add(fee)
			if !g.fees.Valid() {
				return nil, zero, errors.New("invalid cumulative fee delta")
			}
		}
	}
	var median money.Decimal
	v.SoakStats, median, err = groups["all"].summarize()
	if err != nil {
		return nil, money.Decimal{}, err
	}
	v.UnmatchedShadow = len(shadow) - v.Matched
	v.BySleeve, v.BySide = make(map[string]SoakStats), make(map[string]SoakStats)
	for _, name := range []string{"etf", "crypto", "buy", "sell"} {
		stats, _, err := groups[name].summarize()
		if err != nil {
			return nil, money.Decimal{}, err
		}
		if name == "etf" || name == "crypto" {
			v.BySleeve[name] = stats
		} else {
			v.BySide[name] = stats
		}
	}
	return orders, median, nil
}

// Consume every required field exactly once, including in nested rows.
// The default struct decoder accepts duplicate keys and case aliases.
func soakObject(raw []byte, fields map[string]any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || fields[key] == nil || d.Decode(&value) != nil ||
			bytes.Equal(value, []byte("null")) || json.Unmarshal(value, fields[key]) != nil {
			return false
		}
		delete(fields, key)
	}
	token, err := d.Token()
	return err == nil && token == json.Delim('}') && len(fields) == 0 && d.Decode(new(json.RawMessage)) == io.EOF
}

func checkBalances(rows []json.RawMessage) bool {
	floor := money.MustParse(barbellpaper.OwnerBTCFloor)
	seen := make(map[time.Time]bool)
	for _, row := range rows {
		var bar string
		var qty, available money.Decimal
		if !soakObject(row, map[string]any{"bar_utc": &bar, "qty": &qty, "available": &available}) {
			return false
		}
		at, err := time.Parse(time.RFC3339Nano, bar)
		if err != nil || !utcBar.MatchString(bar) || at.IsZero() || seen[at] ||
			qty.Cmp(floor) < 0 || available.Cmp(floor) < 0 || available.Cmp(qty) > 0 {
			return false
		}
		seen[at] = true
	}
	return len(rows) > 0
}

func (v *SoakKPIVerdict) checkOutcomes(rows []json.RawMessage, orders []soakOrder) bool {
	expected := make(map[string]bool)
	for _, order := range orders {
		if _, duplicate := expected[order.key]; duplicate || order.key == "" {
			return false
		}
		expected[order.key] = order.matched
	}
	consistent := true
	for _, row := range rows {
		var key, status string
		var qty money.Decimal
		if !soakObject(row, map[string]any{"idempotency_key": &key, "status": &status, "filled_qty": &qty}) ||
			key == "" || strings.TrimSpace(key) != key || strings.ContainsRune(key, utf8.RuneError) || qty.Sign() < 0 {
			return false
		}
		matched, found := expected[key]
		delete(expected, key)
		if !found || matched != (qty.Sign() > 0) {
			consistent = false
		}
		switch status {
		case "filled":
			if qty.IsZero() {
				consistent = false
			}
		case "partial_fill":
			v.Partial++
			if qty.IsZero() {
				consistent = false
			}
		case "rejected":
			v.Rejected++
			if !qty.IsZero() {
				consistent = false
			}
		case "canceled", "expired":
			// A terminal cancellation with an execution is still partial.
			if qty.Sign() > 0 {
				v.Partial++
			}
		default:
			return false
		}
	}
	return consistent && len(expected) == 0
}

// EvaluateSoakKPI accepts nil evidence only for a metrics-only audit.
// A present but empty file is malformed. Never gate on wire rounding.
func EvaluateSoakKPI(shadowJSONL, paperJSONL, evidence []byte, minFills int) (SoakKPIVerdict, error) {
	failed := SoakKPIVerdict{Verdict: "FAIL", Reason: "invalid_input", MinFills: minFills}
	if minFills < 1 {
		return failed, errors.New("expected positive minimum fills")
	}
	shadow, err := readDriftFills(shadowJSONL, "shadow")
	if err != nil {
		return failed, err
	}
	paper, err := readDriftFills(paperJSONL, "paper")
	if err != nil {
		return failed, err
	}
	v := failed
	orders, median, err := v.measure(shadow, paper)
	if err != nil {
		return failed, err
	}
	if evidence == nil {
		v.Verdict, v.Reason = "INSUFFICIENT_EVIDENCE", "missing_evidence"
		return v, nil
	}
	var balances, outcomes []json.RawMessage
	if !utf8.Valid(evidence) || !soakObject(evidence, map[string]any{
		"tier3_locked": &v.Locked, "btc_balance_history": &balances, "order_outcomes": &outcomes,
	}) {
		v.Reason = "invalid_evidence"
		return v, nil
	}
	v.FloorHeld = checkBalances(balances)
	consistent := v.checkOutcomes(outcomes, orders)
	switch {
	case !v.Locked:
		v.Reason = "tier3_unlocked"
	case !v.FloorHeld:
		v.Reason = "btc_floor_unproven"
	case v.UnmatchedPaper > 0:
		v.Reason = "unmatched_paper"
	case !consistent:
		v.Reason = "inconsistent_outcomes"
	case v.Partial > 0 || v.Rejected > 0:
		v.Reason = "partial_or_rejected"
	case v.Matched < minFills:
		v.Reason = "too_few_fills"
	case median.Cmp(money.Int(10)) > 0:
		v.Reason = "median_drift"
	default:
		v.Verdict, v.Reason = "PASS", ""
	}
	return v, nil
}
