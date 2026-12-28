// Package observer compares offline evidence without changing trading state.
package observer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

// DriftAudit is a display report. No rounded value participates in a decision.
type DriftAudit struct {
	FailClosed               bool                         `json:"fail_closed"`
	Reason                   string                       `json:"reason,omitempty"`
	RecommendAction          string                       `json:"recommend_action,omitempty"`
	ThresholdBPS             money.WireDecimal            `json:"threshold_bps"`
	MedianAbsDriftBPS        money.WireDecimal            `json:"median_abs_drift_bps"`
	Matched                  int                          `json:"matched"`
	UnmatchedShadow          int                          `json:"unmatched_shadow"`
	Fills                    []FillDrift                  `json:"fills,omitempty"`
	SpreadFloorAdjustmentBPS map[string]money.WireDecimal `json:"spread_floor_adjustment_bps,omitempty"`
}

type FillDrift struct {
	Key            string            `json:"idempotency_key,omitempty"`
	Strategy       string            `json:"strategy_id,omitempty"`
	Symbol         string            `json:"symbol"`
	Bar            string            `json:"bar_utc,omitempty"`
	Side           string            `json:"side"`
	FillBPS        money.WireDecimal `json:"fill_bps"`
	AbsFillBPS     money.WireDecimal `json:"abs_fill_bps"`
	FeeBPS         money.WireDecimal `json:"fee_bps"`
	AbsFeeBPS      money.WireDecimal `json:"abs_fee_bps"`
	SlippageBPS    money.WireDecimal `json:"slippage_bps"`
	AbsSlippageBPS money.WireDecimal `json:"abs_slippage_bps"`
}

type decisionBar struct {
	strategy, symbol, bar, side string
}

type driftFill struct {
	decisionBar
	key                   string
	price, fee, benchmark money.Decimal
}

var utcBar = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]{1,9})?Z$`)

// Require exact field names and explicit fees, even when zero. Reject
// duplicate fields before they can replace an identity or economic value.
func parseDriftFill(line []byte) (driftFill, bool) {
	var f driftFill
	fields := map[string]any{
		"idempotency_key": &f.key, "strategy_id": &f.strategy, "symbol": &f.symbol,
		"bar_utc": &f.bar, "side": &f.side, "fill_price": &f.price,
		"fee_bps": &f.fee, "decision_price": &f.benchmark,
	}
	d := json.NewDecoder(bytes.NewReader(line))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') || !utf8.Valid(line) {
		return f, false
	}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || fields[key] == nil || d.Decode(fields[key]) != nil {
			return f, false
		}
		delete(fields, key)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || d.Decode(new(json.RawMessage)) != io.EOF {
		return f, false
	}
	for name, value := range map[string]string{"idempotency_key": f.key, "strategy_id": f.strategy, "bar_utc": f.bar, "symbol": f.symbol} {
		if fields[name] == nil && (value == "" || strings.TrimSpace(value) != value || strings.ContainsRune(value, utf8.RuneError)) {
			return f, false
		}
	}
	if f.bar != "" {
		at, err := time.Parse(time.RFC3339Nano, f.bar)
		if err != nil || at.IsZero() || !utcBar.MatchString(f.bar) {
			return f, false
		}
		f.bar = at.UTC().Format(time.RFC3339Nano)
	}
	return f, (f.key != "" || f.bar != "") && f.symbol != "" && (f.side == "buy" || f.side == "sell") &&
		f.price.Sign() > 0 && fields["fee_bps"] == nil && f.fee.Sign() >= 0 &&
		(fields["decision_price"] != nil || f.benchmark.Sign() > 0)
}

func readDriftFills(data []byte, source string) ([]driftFill, error) {
	var rows []driftFill
	scan := bufio.NewScanner(bytes.NewReader(data))
	for scan.Scan() {
		f, ok := parseDriftFill(scan.Bytes())
		if !ok {
			return nil, fmt.Errorf("invalid %s fill at line %d", source, len(rows)+1)
		}
		rows = append(rows, f)
	}
	if scan.Err() != nil || len(rows) == 0 {
		return nil, fmt.Errorf("empty or oversized %s input", source)
	}
	return rows, nil
}

type shadowIndex struct {
	keys map[string]int
	bars map[decisionBar]int
}

func indexShadow(rows []driftFill) (shadowIndex, error) {
	idx := shadowIndex{make(map[string]int), make(map[decisionBar]int)}
	for i, f := range rows {
		if f.key != "" {
			if _, exists := idx.keys[f.key]; exists {
				return idx, errors.New("duplicate shadow key")
			}
			idx.keys[f.key] = i
		}
		if f.bar != "" {
			if _, exists := idx.bars[f.decisionBar]; exists {
				return idx, errors.New("duplicate shadow decision")
			}
			idx.bars[f.decisionBar] = i
		}
	}
	return idx, nil
}

// Prefer the durable key. A tuple may bridge a missing key, never a
// conflicting key. Always check strategy, instrument, side and shared bar.
func (idx shadowIndex) match(rows []driftFill, p driftFill) (int, bool) {
	i, ok := idx.keys[p.key]
	if j, found := idx.bars[p.decisionBar]; found {
		if ok && i != j {
			return 0, false
		}
		i, ok = j, true
	}
	if !ok {
		return 0, false
	}
	s := rows[i]
	return i, p.strategy == s.strategy && p.symbol == s.symbol && p.side == s.side &&
		(p.bar == "" || s.bar == "" || p.bar == s.bar) &&
		(p.key == "" || s.key == "" || p.key == s.key) &&
		(p.benchmark.IsZero() || p.benchmark == s.benchmark)
}

func driftMedian(values []money.Decimal) money.Decimal {
	slices.SortFunc(values, money.Decimal.Cmp)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return values[mid]
	}
	return values[mid-1].Add(values[mid]).Quo(money.Int(2))
}

func driftWire(v money.Decimal) (money.WireDecimal, error) {
	w, err := money.NewWireDecimal(v, 12)
	if err != nil || len(w.String()) > 128 {
		return money.WireDecimal{}, errors.New("drift outside wire bounds")
	}
	return w, nil
}

func comparePair(s, p driftFill) (FillDrift, money.Decimal, money.Decimal, error) {
	benchmark := s.benchmark
	if benchmark.IsZero() {
		benchmark = s.price
	}
	fill := p.price.Sub(s.price).Mul(money.Int(10000)).Quo(benchmark)
	if s.side == "sell" {
		fill = fill.Mul(money.Int(-1))
	}
	fee := p.fee.Sub(s.fee)
	slip := fill.Add(fee)
	row := FillDrift{Key: s.key, Strategy: s.strategy, Bar: s.bar, Symbol: s.symbol, Side: s.side}
	if row.Key == "" {
		row.Key = p.key
	}
	if row.Bar == "" {
		row.Bar = p.bar
	}
	for _, pair := range []struct {
		value            money.Decimal
		signed, absolute *money.WireDecimal
	}{
		{fill, &row.FillBPS, &row.AbsFillBPS},
		{fee, &row.FeeBPS, &row.AbsFeeBPS},
		{slip, &row.SlippageBPS, &row.AbsSlippageBPS},
	} {
		var err error
		if *pair.signed, err = driftWire(pair.value); err != nil {
			return FillDrift{}, money.Decimal{}, money.Decimal{}, err
		}
		if *pair.absolute, err = driftWire(pair.value.Abs()); err != nil {
			return FillDrift{}, money.Decimal{}, money.Decimal{}, err
		}
	}
	return row, fill, slip.Abs(), nil
}

// CompareShadowVsPaperFills reconciles normalized 1x shadow fills against
// Paper observations. A zero threshold requests the 10 bps default.
func CompareShadowVsPaperFills(shadowJSONL, paperJSONL []byte, thresholdBPS money.Decimal) (DriftAudit, error) {
	report, err := auditDrift(shadowJSONL, paperJSONL, thresholdBPS)
	if err != nil {
		return DriftAudit{FailClosed: true, Reason: err.Error()}, err
	}
	return report, nil
}

func auditDrift(shadowJSONL, paperJSONL []byte, threshold money.Decimal) (DriftAudit, error) {
	var report DriftAudit
	if !threshold.Valid() || threshold.Sign() < 0 {
		return report, errors.New("invalid threshold")
	}
	if threshold.IsZero() {
		threshold = money.Int(10)
	}
	var err error
	if report.ThresholdBPS, err = driftWire(threshold); err != nil {
		return report, err
	}
	shadow, err := readDriftFills(shadowJSONL, "shadow")
	if err != nil {
		return report, err
	}
	idx, err := indexShadow(shadow)
	if err != nil {
		return report, err
	}
	paper, err := readDriftFills(paperJSONL, "paper")
	if err != nil {
		return report, err
	}
	used := make([]bool, len(shadow))
	keys := make(map[string]bool)
	bars := make(map[decisionBar]bool)
	var absolute []money.Decimal
	prices := make(map[string][]money.Decimal)
	for i, p := range paper {
		j, ok := idx.match(shadow, p)
		if !ok {
			return report, fmt.Errorf("missing or conflicting shadow intent at paper line %d", i+1)
		}
		if used[j] || (p.key != "" && keys[p.key]) || (p.bar != "" && bars[p.decisionBar]) {
			return report, fmt.Errorf("duplicate paper fill at line %d", i+1)
		}
		used[j], keys[p.key], bars[p.decisionBar] = true, true, true
		row, fill, drift, err := comparePair(shadow[j], p)
		if err != nil {
			return report, err
		}
		report.Fills = append(report.Fills, row)
		absolute = append(absolute, drift)
		prices[p.symbol] = append(prices[p.symbol], fill)
	}
	report.Matched = len(paper)
	report.UnmatchedShadow = len(shadow) - len(paper)
	median := driftMedian(absolute)
	if report.MedianAbsDriftBPS, err = driftWire(median); err != nil {
		return report, err
	}
	if median.Cmp(threshold) > 0 {
		report.Reason = "SLIPPAGE_DRIFT"
		report.RecommendAction = "DEMOTE_SLIPPAGE_DRIFT"
		report.SpreadFloorAdjustmentBPS = make(map[string]money.WireDecimal)
		for symbol, deltas := range prices {
			// Fees and favorable fills must never widen the modeled spread.
			adjustment := driftMedian(deltas)
			if adjustment.Sign() < 0 {
				adjustment = money.Decimal{}
			}
			if report.SpreadFloorAdjustmentBPS[symbol], err = driftWire(adjustment); err != nil {
				return report, err
			}
		}
	}
	return report, nil
}
