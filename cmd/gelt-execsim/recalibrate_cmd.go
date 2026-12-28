package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

const floorReportLimit = 4 << 20

var errDriftReport = errors.New("expected one complete local drift audit")

func readFloorReport(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 G703 -- explicit read-only local audit.
	if err != nil {
		return nil, errDriftReport
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > floorReportLimit {
		return nil, errDriftReport
	}
	raw, err := io.ReadAll(io.LimitReader(f, floorReportLimit+1))
	if err != nil || int64(len(raw)) != info.Size() || !utf8.Valid(raw) {
		return nil, errDriftReport
	}
	return raw, nil
}

// collarObject consumes each exact key at most once and rejects nulls.
// Only nonempty optional strings may appear in a successful producer report.
func driftObject(raw []byte, required map[string]any, optional map[string]any) bool {
	for key, dst := range optional {
		required[key] = dst
	}
	if !collarObject(raw, required) {
		return false
	}
	for key, dst := range optional {
		if s, ok := dst.(*string); ok && required[key] == nil && *s == "" {
			return false
		}
		delete(required, key)
	}
	return len(required) == 0
}

func decodeFloorReport(raw []byte) (execsim.DriftFloorInput, error) {
	var r, empty execsim.DriftFloorInput
	var rows []json.RawMessage
	var adjustments json.RawMessage
	if !driftObject(raw, map[string]any{
		"fail_closed": &r.FailClosed, "matched": &r.Matched, "unmatched_shadow": &r.UnmatchedShadow,
		"threshold_bps": &r.ThresholdBPS, "median_abs_drift_bps": &r.MedianAbsDriftBPS,
		"fills": &rows,
	}, map[string]any{
		"reason": &r.Reason, "recommend_action": &r.RecommendAction,
		"spread_floor_adjustment_bps": &adjustments,
	}) || r.FailClosed || len(rows) == 0 || len(rows) != r.Matched {
		return empty, errDriftReport
	}
	symbols := make(map[string]any)
	for _, rawRow := range rows {
		var row execsim.DriftFloorFill
		if !driftObject(rawRow, map[string]any{
			"symbol": &row.Symbol, "side": &row.Side,
			"fill_bps": &row.FillBPS, "abs_fill_bps": &row.AbsFillBPS,
			"fee_bps": &row.FeeBPS, "abs_fee_bps": &row.AbsFeeBPS,
			"slippage_bps": &row.SlippageBPS, "abs_slippage_bps": &row.AbsSlippageBPS,
		}, map[string]any{"idempotency_key": &row.Key, "strategy_id": &row.Strategy, "bar_utc": &row.Bar}) {
			return empty, errDriftReport
		}
		symbols[row.Symbol] = new(string)
		r.Fills = append(r.Fills, row)
	}
	if adjustments != nil {
		r.SpreadFloorAdjustmentBPS = make(map[string]string)
		if !collarObject(adjustments, symbols) || len(symbols) != 0 || json.Unmarshal(adjustments, &r.SpreadFloorAdjustmentBPS) != nil {
			return empty, errDriftReport
		}
	}
	return r, nil
}

type floorJSON struct {
	Symbol  string             `json:"symbol"`
	Matched int                `json:"matched"`
	Median  *money.WireDecimal `json:"median_abs_drift_bps,omitempty"`
	Current money.WireDecimal  `json:"current_floor_bps"`
	New     money.WireDecimal  `json:"new_floor_bps"`
	Action  string             `json:"action"`
}

func writeFloors(out io.Writer, receipt execsim.FloorRecalibrateReceipt) error {
	wire := struct {
		Schema string            `json:"schema"`
		Max    money.WireDecimal `json:"max_floor_bps"`
		Floors []floorJSON       `json:"floors"`
	}{Schema: "gelt.execsim.spread_floors.v1"}
	var err error
	if wire.Max, err = money.NewWireDecimal(receipt.MaxFloorBPS, 0); err != nil {
		return err
	}
	for _, decision := range receipt.Floors {
		row := floorJSON{Symbol: decision.Symbol, Matched: decision.Matched, Action: decision.Action}
		if row.Current, err = money.NewWireDecimal(decision.CurrentFloorBPS, 0); err != nil {
			return err
		}
		if row.New, err = money.NewWireDecimal(decision.NewFloorBPS, 0); err != nil {
			return err
		}
		if row.Matched > 0 {
			// A midpoint of two 12-place producer values needs 13 places.
			median, err := money.NewWireDecimal(decision.MedianAbsDriftBPS, 13)
			if err != nil {
				return err
			}
			row.Median = &median
		}
		wire.Floors = append(wire.Floors, row)
	}
	return json.NewEncoder(out).Encode(wire)
}

func runRecalibrate(args []string, out io.Writer) error {
	usage := errors.New("usage: gelt-execsim --recalibrate-floors DRIFT_JSON [--current-floor-bps SYMBOL=N ...]")
	if len(args)%2 != 1 || args[0] == "" || args[0] == "-" {
		return usage
	}
	// This command is stateless. Carry forward each existing floor explicitly.
	cfg := execsim.FloorRecalibrateConfig{CurrentFloorBPS: make(map[string]int64)}
	for i := 1; i+1 < len(args); i += 2 {
		symbol, value, found := strings.Cut(args[i+1], "=")
		floor, err := strconv.ParseInt(value, 10, 64)
		_, duplicate := cfg.CurrentFloorBPS[symbol]
		if args[i] != "--current-floor-bps" || !found || duplicate || err != nil || floor <= 0 || strconv.FormatInt(floor, 10) != value {
			return usage
		}
		cfg.CurrentFloorBPS[symbol] = floor
	}
	raw, err := readFloorReport(args[0])
	if err != nil {
		return err
	}
	report, err := decodeFloorReport(raw)
	if err != nil {
		return err
	}
	receipt, err := execsim.RecalibrateSpreadFloors(report, cfg)
	if err != nil {
		return err
	}
	return writeFloors(out, receipt)
}
