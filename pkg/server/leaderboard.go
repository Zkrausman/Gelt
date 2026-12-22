package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

const leaderboardLimit = 16 << 20

// A missing field never calls UnmarshalJSON. A present null is evidence
// that the producer explicitly marked this metric unavailable.
type benchmarkMetric struct {
	present bool
	value   *big.Rat
}

func (m *benchmarkMetric) UnmarshalJSON(raw []byte) error {
	*m = benchmarkMetric{present: true}
	if string(raw) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || len(s) > 512 || !amountSyntax.MatchString(s) {
		return errors.New("invalid benchmark metric")
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return errors.New("invalid ratio")
	}
	m.value = v
	return nil
}

func (m benchmarkMetric) Number() string {
	if m.value == nil {
		return "Unavailable"
	}
	return m.value.FloatString(3)
}

func (m benchmarkMetric) Percent() string {
	if m.value == nil {
		return "Unavailable"
	}
	return new(big.Rat).Mul(m.value, big.NewRat(100, 1)).FloatString(2) + "%"
}

type benchmarkRegime struct {
	Regime string
	Net    benchmarkMetric `json:"net_return"`
	Count  *int            `json:"sample_count"`
}

// Bound allocation during decoding. Even a small file can contain millions
// of nulls which would otherwise allocate a full struct per element.
type benchmarkList[T benchmarkRow | benchmarkRegime | benchmarkPoint | transferRow | verdictRow | string] []T

func (list *benchmarkList[T]) UnmarshalJSON(raw []byte) error {
	var item T
	limit := 256
	switch any(item).(type) {
	case benchmarkRegime:
		limit = 3
	case benchmarkPoint:
		limit = 65536
	case string:
		limit = 1024
	}
	if string(raw) == "null" {
		*list = nil
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return errors.New("expected array")
	}
	*list = benchmarkList[T]{}
	for dec.More() {
		var element T
		if len(*list) >= limit || dec.Decode(&element) != nil {
			return errors.New("invalid benchmark list")
		}
		*list = append(*list, element)
	}
	return nil
}

type leaderboard struct {
	Schema string `json:"schema_version"`
	Rows   benchmarkList[benchmarkRow]
	Gaps   benchmarkList[string] `json:"data_gaps"`
	Ranked int                   `json:"-"`
}

type benchmarkRow struct {
	Strategy         string `json:"strategy_id"`
	Symbol           string
	SHA              string `json:"dataset_sha256"`
	Tier             string `json:"fee_tier"`
	Start            string `json:"oos_start"`
	End              string `json:"oos_end"`
	Status, Outcome  string
	Net              benchmarkMetric `json:"net_return"`
	Vol              benchmarkMetric `json:"annualized_vol"`
	Sharpe, Turnover benchmarkMetric
	Drawdown         benchmarkMetric `json:"-"`
	Wins             benchmarkMetric `json:"win_rate"`
	Note             string          `json:"evidence_note"`
	Regimes          benchmarkList[benchmarkRegime]
	Curve            benchmarkList[benchmarkPoint]
	Rank             int            `json:"-"`
	Chart            benchmarkChart `json:"-"`
}

// Keep the exact ratio for Percent and distinguish absent, null and zero
// before projecting a row to the fixed-scale JSON contract.
type benchmarkRowFields benchmarkRow

// transferRow embeds benchmarkRow, so its JSON methods must also retain
// the two transfer-specific fields.
type transferFields struct {
	Qualification string
	ExportRank    json.RawMessage `json:"rank"`
}

func (r *benchmarkRow) UnmarshalJSON(raw []byte) error {
	if err := json.Unmarshal(raw, (*benchmarkRowFields)(r)); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if dd, ok := fields["max_drawdown"]; ok {
		return json.Unmarshal(dd, &r.Drawdown)
	}
	return nil
}

func (r *transferRow) UnmarshalJSON(raw []byte) error {
	if err := r.benchmarkRow.UnmarshalJSON(raw); err != nil {
		return err
	}
	var extra transferFields
	if err := json.Unmarshal(raw, &extra); err != nil {
		return err
	}
	r.Qualification, r.ExportRank = extra.Qualification, extra.ExportRank
	return nil
}

func (r benchmarkRow) encode(extra *transferFields) ([]byte, error) {
	type fields struct {
		benchmarkRowFields
		*transferFields
	}
	base := fields{benchmarkRowFields(r), extra}
	if !r.Drawdown.present {
		return json.Marshal(base)
	}
	var dd *money.WireDecimal
	if r.Drawdown.value != nil {
		v, err := fleetNumber(r.Drawdown.value.RatString(), 2)
		if err != nil {
			return nil, err
		}
		dd = &v
	}
	return json.Marshal(struct {
		fields
		Drawdown *money.WireDecimal `json:"max_drawdown"`
	}{base, dd})
}

func (r benchmarkRow) MarshalJSON() ([]byte, error) { return r.encode(nil) }
func (r transferRow) MarshalJSON() ([]byte, error) {
	return r.encode(&transferFields{r.Qualification, r.ExportRank})
}

type benchmarkPoint struct {
	At               string
	Equity, Drawdown benchmarkMetric `json:"-"`
	instant          time.Time
}

// Chart coordinates and returns use the exact source metrics. Round only
// when the underlying point itself is exported as JSON.
func (p *benchmarkPoint) UnmarshalJSON(raw []byte) error {
	*p = benchmarkPoint{}
	return readSourceFields(raw, sourceField{"At", &p.At}, sourceField{"Equity", &p.Equity}, sourceField{"Drawdown", &p.Drawdown})
}

func (p benchmarkPoint) MarshalJSON() ([]byte, error) {
	if p.Equity.value == nil || p.Drawdown.value == nil {
		return nil, errors.New("incomplete benchmark point")
	}
	equity, err := fleetNumber(p.Equity.value.RatString(), 2)
	if err != nil {
		return nil, err
	}
	drawdown, err := fleetNumber(p.Drawdown.value.RatString(), 8)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		At               string
		Equity, Drawdown money.WireDecimal
	}{p.At, equity, drawdown})
}

var datasetDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func benchmarkTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil && (strings.HasSuffix(s, "Z") || strings.HasSuffix(s, "+00:00"))
}

func (r *benchmarkRow) valid() bool {
	start, ok := benchmarkTime(r.Start)
	end, endOK := benchmarkTime(r.End)
	if !ok || !endOK || end.Before(start) || strings.TrimSpace(r.Strategy) == "" || strings.TrimSpace(r.Symbol) == "" ||
		strings.TrimSpace(r.Tier) == "" || !datasetDigest.MatchString(r.SHA) ||
		!r.Net.present || !r.Vol.present || !r.Sharpe.present || !r.Drawdown.present || !r.Turnover.present || !r.Wins.present {
		return false
	}
	switch r.Status {
	case "SCORED":
		if r.Outcome != "beat" && r.Outcome != "lose" && r.Outcome != "tie" {
			return false
		}
	case "NOT_PROVED":
		if r.Outcome != "not_proved" {
			return false
		}
	default:
		return false
	}
	seen := map[string]bool{}
	for _, g := range r.Regimes {
		if (g.Regime != "bull" && g.Regime != "bear" && g.Regime != "chop") || seen[g.Regime] || g.Count == nil || *g.Count < 0 || !g.Net.present {
			return false
		}
		seen[g.Regime] = true
	}
	for i := range r.Curve {
		p := &r.Curve[i]
		p.instant, ok = benchmarkTime(p.At)
		if !ok || p.Equity.value == nil || p.Drawdown.value == nil || (i > 0 && !p.instant.After(r.Curve[i-1].instant)) {
			return false
		}
	}
	return true
}

func readLeaderboard(path string) (*leaderboard, int) {
	raw, status := readReport(path, leaderboardLimit)
	if raw == nil {
		return nil, status
	}
	var b leaderboard
	if !utf8.Valid(raw) || json.Unmarshal(raw, &b) != nil || b.Schema != "gelt-benchmark-leaderboard/v1" ||
		b.Rows == nil || b.Gaps == nil {
		return nil, http.StatusUnprocessableEntity
	}
	for _, gap := range b.Gaps {
		if strings.TrimSpace(gap) == "" {
			return nil, http.StatusUnprocessableEntity
		}
	}
	for i := range b.Rows {
		r := &b.Rows[i]
		if !r.valid() {
			return nil, http.StatusUnprocessableEntity
		}
		if r.Status == "SCORED" {
			b.Ranked++
			r.Rank = b.Ranked
		}
		if len(r.Curve) > 1 {
			r.Chart = plotBenchmark(r.Curve)
		}
	}
	return &b, http.StatusOK
}

type benchmarkChart struct {
	Equity                             string `json:"-"`
	Drawdown                           string
	Low, High, Floor, Peak, Start, End string
}

// Cobalt's legacy Equity key holds SVG points, not a monetary amount.
// Keep it first and let encoding/json escape both the points and the remaining fields.
func (c benchmarkChart) MarshalJSON() ([]byte, error) {
	points, err := json.Marshal(c.Equity)
	if err != nil {
		return nil, err
	}
	type chartFields benchmarkChart
	rest, err := json.Marshal(chartFields(c))
	if err != nil {
		return nil, err
	}
	out := append([]byte(`{"Equity":`), points...)
	out = append(out, ',')
	return append(out, rest[1:]...), nil
}

// Scale before rounding so adjacent values above 2^53 stay distinct.
func axisPosition(v, lo, hi *big.Rat, size int64) int64 {
	if hi.Cmp(lo) == 0 {
		return size / 2
	}
	scaled := new(big.Rat).Sub(v, lo)
	scaled.Quo(scaled, new(big.Rat).Sub(hi, lo))
	scaled.Mul(scaled, big.NewRat(size, 1))
	return new(big.Int).Quo(scaled.Num(), scaled.Denom()).Int64()
}

// Subtracting time.Time values as durations saturates after about 292 years.
// Keep the full RFC3339 date range and subsecond precision on the same axis.
func benchmarkSeconds(t time.Time) *big.Rat {
	return new(big.Rat).Add(big.NewRat(t.Unix(), 1), big.NewRat(int64(t.Nanosecond()), 1e9))
}

func plotBenchmark(points []benchmarkPoint) benchmarkChart {
	first, last := points[0], points[len(points)-1]
	low, high := first.Equity, first.Equity
	floor, peak := first.Drawdown, first.Drawdown
	for _, p := range points {
		if p.Equity.value.Cmp(low.value) < 0 {
			low = p.Equity
		}
		if p.Equity.value.Cmp(high.value) > 0 {
			high = p.Equity
		}
		if p.Drawdown.value.Cmp(floor.value) < 0 {
			floor = p.Drawdown
		}
		if p.Drawdown.value.Cmp(peak.value) > 0 {
			peak = p.Drawdown
		}
	}
	var equity, dd strings.Builder
	start, end := benchmarkSeconds(first.instant), benchmarkSeconds(last.instant)
	for _, p := range points {
		x := axisPosition(benchmarkSeconds(p.instant), start, end, 600)
		fmt.Fprintf(&equity, "%d,%d ", x, 82-axisPosition(p.Equity.value, low.value, high.value, 76))
		fmt.Fprintf(&dd, "%d,%d ", x, 144-axisPosition(p.Drawdown.value, floor.value, peak.value, 48))
	}
	return benchmarkChart{equity.String(), dd.String(), low.Number(), high.Number(), floor.Percent(), peak.Percent(), first.At, last.At}
}
