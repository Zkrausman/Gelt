package execsim

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"time"

	"gelt/internal/money"
)

const (
	calibrationWindow = 20
	calibrationLimit  = 4 << 20
)

type CalibrationReport struct {
	Schema       string                      `json:"schema"`
	Window       int                         `json:"window_fills"`
	Recommended  map[string]money.Decimal    `json:"recommended_cost_floors_bps"`
	Observations map[string]DriftObservation `json:"lifecycle_drift_observations"`
	Breached     []string                    `json:"breached_symbols"`
}

type DriftObservation struct {
	Count    int           `json:"fills"`
	AsOf     time.Time     `json:"filled_at"`
	Realized money.Decimal `json:"realized_slippage_bps"`
	Modeled  money.Decimal `json:"modeled_slippage_bps"`
	Drift    money.Decimal `json:"slippage_drift_bps"`
}

// Reporting tiers only. Qualification uses its own stress policy.
func calibrationTier(symbol string) int64 {
	switch symbol {
	case "BTC/USD", "ETH/USD":
		return 25
	case "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD":
		return 40
	default:
		return 0
	}
}

type calibrationFill struct {
	symbol, side                  string
	decision, price, fee, modeled money.Decimal
	stamp                         string
}

var calibrationTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

// Accept exactly seven distinct keys, including explicit zero fees and model.
// Decoding into a struct alone would allow case aliases and duplicate fields.
func parseCalibration(line []byte) (calibrationFill, time.Time, bool) {
	var f calibrationFill
	var zero time.Time
	fields := map[string]any{"symbol": &f.symbol, "side": &f.side, "decision_price": &f.decision, "fill_price": &f.price, "fee_bps": &f.fee, "modeled_one_way_bps": &f.modeled, "filled_at": &f.stamp}
	d := json.NewDecoder(bytes.NewReader(line))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return f, zero, false
	}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || fields[key] == nil || d.Decode(fields[key]) != nil {
			return f, zero, false
		}
		delete(fields, key)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || len(fields) != 0 || d.Decode(new(json.RawMessage)) != io.EOF {
		return f, zero, false
	}
	if calibrationTier(f.symbol) == 0 || (f.side != "buy" && f.side != "sell") || !positive(f.decision, f.price) || f.fee.Sign() < 0 || f.modeled.Sign() < 0 || !calibrationTime.MatchString(f.stamp) {
		return f, zero, false
	}
	at, err := time.Parse(time.RFC3339Nano, f.stamp)
	at = at.UTC()
	return f, at, err == nil && at.Year() > 0 && at.Year() <= 9999
}

type fillWindow struct {
	latest time.Time
	fills  [calibrationWindow]calibrationFill
	count  int
}

func (w *fillWindow) observation() (DriftObservation, error) {
	n := min(w.count, calibrationWindow)
	obs := DriftObservation{Count: n, AsOf: w.latest}
	invalid := errors.New("calibration arithmetic out of range")
	for _, f := range w.fills[:n] {
		change := f.price.Sub(f.decision)
		if f.side == "sell" {
			change = f.decision.Sub(f.price)
		}
		realized := change.Mul(scale).Quo(f.decision).Add(f.fee)
		obs.Realized = obs.Realized.Add(realized)
		obs.Modeled = obs.Modeled.Add(f.modeled)
		if !realized.Valid() || !obs.Realized.Valid() || !obs.Modeled.Valid() {
			return DriftObservation{}, invalid
		}
	}
	count := money.Int(int64(n))
	obs.Realized = obs.Realized.Quo(count)
	obs.Modeled = obs.Modeled.Quo(count)
	obs.Drift = obs.Realized.Sub(obs.Modeled)
	if !obs.Realized.Valid() || !obs.Modeled.Valid() || !obs.Drift.Valid() {
		return DriftObservation{}, invalid
	}
	return obs, nil
}

// Calibrate returns the latest equal-weight window for each observed symbol.
// Require chronological input per symbol. Equal times retain input order.
func Calibrate(input io.Reader) (CalibrationReport, error) {
	var empty CalibrationReport
	if input == nil {
		return empty, errors.New("missing fill stream")
	}
	limited := &io.LimitedReader{R: input, N: calibrationLimit + 1}
	scan := bufio.NewScanner(limited)
	windows := map[string]*fillWindow{}
	for line := 1; scan.Scan(); line++ {
		f, at, ok := parseCalibration(scan.Bytes())
		w := windows[f.symbol]
		if !ok || w != nil && at.Before(w.latest) {
			return empty, fmt.Errorf("line %d: invalid or unordered fill", line)
		}
		if w == nil {
			w = new(fillWindow)
			windows[f.symbol] = w
		}
		w.latest = at
		w.fills[w.count%calibrationWindow] = f
		w.count++
	}
	if limited.N == 0 || scan.Err() != nil || len(windows) == 0 {
		return empty, errors.New("empty, oversized or unreadable fill stream")
	}
	report := CalibrationReport{Schema: "gelt.execsim.calibration.v1", Window: calibrationWindow, Recommended: map[string]money.Decimal{}, Observations: map[string]DriftObservation{}, Breached: []string{}}
	for symbol, w := range windows {
		obs, err := w.observation()
		if err != nil {
			return empty, err
		}
		floor := money.Int(calibrationTier(symbol))
		if obs.Realized.Cmp(floor) > 0 {
			floor = obs.Realized
		}
		report.Recommended[symbol] = floor
		report.Observations[symbol] = obs
		if obs.Drift.Cmp(money.Int(10)) > 0 {
			report.Breached = append(report.Breached, symbol)
		}
	}
	slices.Sort(report.Breached)
	return report, nil
}
