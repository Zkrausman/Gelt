package execsim

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

// DriftFloorInput carries the matched evidence from --audit-paper-drift.
// Keep decimal text until validation so missing values cannot become zero.
type DriftFloorInput struct {
	FailClosed                      bool
	Matched, UnmatchedShadow        int
	ThresholdBPS, MedianAbsDriftBPS string
	Reason, RecommendAction         string
	SpreadFloorAdjustmentBPS        map[string]string
	Fills                           []DriftFloorFill
}

type DriftFloorFill struct {
	Key, Strategy, Symbol, Bar, Side string
	FillBPS, AbsFillBPS              string
	FeeBPS, AbsFeeBPS                string
	SlippageBPS, AbsSlippageBPS      string
}

// FloorRecalibrateConfig is expressed in whole one-way spread bps.
// Omitted symbols start at baseline. A zero cap selects 200 bps.
type FloorRecalibrateConfig struct {
	CurrentFloorBPS map[string]int64
	MaxFloorBPS     int64
}

type FloorRecalibrateReceipt struct {
	MaxFloorBPS money.Decimal
	Floors      []SpreadFloorDecision
}

type SpreadFloorDecision struct {
	Symbol, Action               string
	Matched                      int
	MedianAbsDriftBPS            money.Decimal
	CurrentFloorBPS, NewFloorBPS money.Decimal
}

// calibrationTier includes costs beyond the spread. Only reuse its
// supported universe, not the 25/40 bps cost recommendations.
var spreadSymbols = [...]string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD"}

func spreadBaseline(symbol string) int64 {
	if symbol == "BTC/USD" || symbol == "ETH/USD" {
		return 20
	}
	return 35
}

var (
	errFloorEvidence = errors.New("invalid or inconsistent matched drift evidence")
	floorDecimal     = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]{1,12})?$`)
	driftUnit        = money.MustParse("0.000000000001")
)

func floorValue(s string) (money.Decimal, bool) {
	if len(s) > 128 || !floorDecimal.MatchString(s) {
		return money.Decimal{}, false
	}
	d, err := money.Parse(s)
	return d, err == nil
}

func floorComponent(signed, absolute string) (money.Decimal, bool) {
	v, ok := floorValue(signed)
	return v, ok && strings.TrimPrefix(signed, "-") == absolute
}

type floorBar struct{ strategy, symbol, bar, side string }

type floorIdentities struct {
	keys map[string]bool
	bars map[floorBar]bool
}

// The producer can join by either identity. Reusing either is a duplicate,
// even if a second identity differs or the bar precision changes.
func (seen floorIdentities) accept(row DriftFloorFill) bool {
	if calibrationTier(row.Symbol) == 0 || (row.Side != "buy" && row.Side != "sell") ||
		(row.Key == "" && row.Bar == "") || seen.keys[row.Key] {
		return false
	}
	for _, s := range []string{row.Key, row.Strategy} {
		if strings.TrimSpace(s) != s || strings.ContainsRune(s, utf8.RuneError) {
			return false
		}
	}
	if row.Key != "" {
		seen.keys[row.Key] = true
	}
	if row.Bar != "" {
		at, err := time.Parse(time.RFC3339Nano, row.Bar)
		if err != nil || at.IsZero() || !strings.HasSuffix(row.Bar, "Z") || !calibrationTime.MatchString(row.Bar) {
			return false
		}
		bar := floorBar{row.Strategy, row.Symbol, at.Format(time.RFC3339Nano), row.Side}
		if seen.bars[bar] {
			return false
		}
		seen.bars[bar] = true
	}
	return true
}

func floorMedian(values []money.Decimal) money.Decimal {
	slices.SortFunc(values, money.Decimal.Cmp)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return values[mid]
	}
	return values[mid-1].Add(values[mid]).Quo(money.Int(2))
}

// The producer rounds the exact median and each input independently.
// An even midpoint may differ by half of one displayed unit.
func consistentMedian(values []money.Decimal, reported money.Decimal, positivePart bool) bool {
	want := floorMedian(values)
	if positivePart && want.Sign() < 0 {
		want = money.Decimal{}
	}
	if len(values)%2 == 1 {
		return want.Cmp(reported) == 0
	}
	return want.Sub(reported).Abs().Mul(money.Int(2)).Cmp(driftUnit) <= 0
}

func matchedDrift(r DriftFloorInput) (map[string][]money.Decimal, error) {
	threshold, ok := floorValue(r.ThresholdBPS)
	median, valid := floorValue(r.MedianAbsDriftBPS)
	if r.FailClosed || r.Matched <= 0 || r.Matched != len(r.Fills) || r.UnmatchedShadow < 0 ||
		!ok || threshold.Sign() <= 0 || !valid || strings.HasPrefix(r.MedianAbsDriftBPS, "-") {
		return nil, errFloorEvidence
	}
	seen := floorIdentities{make(map[string]bool), make(map[floorBar]bool)}
	total := make(map[string][]money.Decimal)
	prices := make(map[string][]money.Decimal)
	all := make([]money.Decimal, 0, r.Matched)
	for _, row := range r.Fills {
		fill, priceOK := floorComponent(row.FillBPS, row.AbsFillBPS)
		fee, feeOK := floorComponent(row.FeeBPS, row.AbsFeeBPS)
		slip, slipOK := floorComponent(row.SlippageBPS, row.AbsSlippageBPS)
		// The three independently rounded components may differ by one ulp.
		if !seen.accept(row) || !priceOK || !feeOK || !slipOK ||
			fill.Add(fee).Sub(slip).Abs().Cmp(driftUnit) > 0 {
			return nil, errFloorEvidence
		}
		absolute := slip.Abs()
		total[row.Symbol] = append(total[row.Symbol], absolute)
		prices[row.Symbol] = append(prices[row.Symbol], fill)
		all = append(all, absolute)
	}
	if !consistentMedian(all, median, false) {
		return nil, errFloorEvidence
	}
	// The audit's breach is global and tested before rounding. Its positive
	// signed price medians are cross-checks only, never floor increments.
	if r.Reason == "" && r.RecommendAction == "" && r.SpreadFloorAdjustmentBPS == nil {
		if median.Cmp(threshold) > 0 {
			return nil, errFloorEvidence
		}
		return total, nil
	}
	if r.Reason != "SLIPPAGE_DRIFT" || r.RecommendAction != "DEMOTE_SLIPPAGE_DRIFT" ||
		median.Cmp(threshold) < 0 || len(r.SpreadFloorAdjustmentBPS) != len(prices) {
		return nil, errFloorEvidence
	}
	for symbol, samples := range prices {
		raw := r.SpreadFloorAdjustmentBPS[symbol]
		v, ok := floorValue(raw)
		if !ok || strings.HasPrefix(raw, "-") || !consistentMedian(samples, v, true) {
			return nil, errFloorEvidence
		}
	}
	return total, nil
}

// RecalibrateSpreadFloors recommends floors only. No settings are persisted.
func RecalibrateSpreadFloors(report DriftFloorInput, cfg FloorRecalibrateConfig) (FloorRecalibrateReceipt, error) {
	var empty FloorRecalibrateReceipt
	if cfg.MaxFloorBPS == 0 {
		cfg.MaxFloorBPS = 200
	}
	if cfg.MaxFloorBPS < 35 {
		return empty, errors.New("cap below spread baseline")
	}
	for symbol, current := range cfg.CurrentFloorBPS {
		if !slices.Contains(spreadSymbols[:], symbol) || current < spreadBaseline(symbol) || current > cfg.MaxFloorBPS {
			return empty, errors.New("unknown symbol or current floor outside baseline and cap")
		}
	}
	bySymbol, err := matchedDrift(report)
	if err != nil {
		return empty, err
	}
	out := FloorRecalibrateReceipt{MaxFloorBPS: money.Int(cfg.MaxFloorBPS)}
	for _, symbol := range spreadSymbols {
		current := money.Int(max(spreadBaseline(symbol), cfg.CurrentFloorBPS[symbol]))
		values := bySymbol[symbol]
		d := SpreadFloorDecision{Symbol: symbol, Matched: len(values), CurrentFloorBPS: current, NewFloorBPS: current}
		if len(values) > 0 {
			d.MedianAbsDriftBPS = floorMedian(values)
		}
		switch {
		case d.Matched < 15:
			d.Action = "HOLD_INSUFFICIENT_SAMPLES"
		case d.MedianAbsDriftBPS.Cmp(money.Int(10)) <= 0:
			d.Action = "HOLD_WITHIN_THRESHOLD"
		default:
			// Round to a whole decimal and step up if it rounded down.
			increment, err := money.Parse(d.MedianAbsDriftBPS.Fixed(0))
			if err != nil {
				return empty, err
			}
			if increment.Cmp(d.MedianAbsDriftBPS) < 0 {
				increment = increment.Add(unit)
			}
			d.NewFloorBPS = current.Add(increment)
			d.Action = "RAISED_FLOOR"
			if d.NewFloorBPS.Cmp(out.MaxFloorBPS) >= 0 {
				d.NewFloorBPS = out.MaxFloorBPS
				d.Action = "CAPPED_HALT_RECOMMENDED"
			}
		}
		out.Floors = append(out.Floors, d)
	}
	return out, nil
}
