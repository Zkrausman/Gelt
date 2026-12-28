package server

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"gelt/internal/money"
	"gelt/internal/observer"
)

const driftReportLimit = 256 << 10

// Only this projection is public. Never forward fill identities, paths,
// error text, or suggestions for changing a venue's spread model.
type venueDriftView struct {
	Status            string             `json:"status"`
	FailClosed        bool               `json:"fail_closed"`
	Median            *money.WireDecimal `json:"median_abs_drift_bps,omitempty"`
	RecommendedAction string             `json:"recommended_action,omitempty"`
}

// Pin a private publication for the duration of each snapshot or SSE read.
// Check the bound before opening and rewalk the parent after reading.
func readDriftReport(path string) []byte {
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") ||
		strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT-") || strings.Contains(path, "/gelt-datalake/") {
		return nil
	}
	root := forwardRoot(path, name)
	if root == nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	parent, err := root.Stat(".")
	if err != nil || !clockPrivate(parent, os.ModeDir|0700) {
		return nil
	}
	before, err := root.Lstat(name)
	if err != nil || !clockPrivate(before, 0600) || before.Size() <= 0 || before.Size() > driftReportLimit {
		return nil
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !clockPrivate(opened, 0600) || !clockUnchanged(before, opened) {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, opened.Size()+1))
	if err != nil || int64(len(raw)) != opened.Size() || !utf8.Valid(raw) || !forwardUnchanged(path, parent, opened) {
		return nil
	}
	return raw
}

// Compare the typed producer round trip without imposing object order.
// Missing, null, extra or case-folded fields must not silently become zero.
func driftShape(raw []byte, report observer.DriftAudit) bool {
	encoded, err := json.Marshal(report)
	if err != nil {
		return false
	}
	var a, b any
	decode := func(data []byte, dst *any) error {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		return d.Decode(dst)
	}
	return decode(raw, &a) == nil && decode(encoded, &b) == nil && reflect.DeepEqual(a, b)
}

// The producer compares unrounded values. Its breach survives even when
// the displayed median and threshold are equal at twelve decimal places.
func venueDrift(path string) venueDriftView {
	if path == "" {
		return venueDriftView{Status: "unavailable"}
	}
	closed := venueDriftView{Status: "fail_closed", FailClosed: true}
	raw := readDriftReport(path)
	var report observer.DriftAudit
	if !uniquePublication(raw) || json.Unmarshal(raw, &report) != nil || report.FailClosed ||
		!driftShape(raw, report) || report.Matched < 1 || report.Matched != len(report.Fills) || report.UnmatchedShadow < 0 {
		return closed
	}
	median, ok := new(big.Rat).SetString(report.MedianAbsDriftBPS.String())
	if !ok || strings.HasPrefix(report.MedianAbsDriftBPS.String(), "-") || !consistentDrift(report.Fills, median) {
		return closed
	}
	threshold, ok := new(big.Rat).SetString(report.ThresholdBPS.String())
	if !ok || threshold.Sign() <= 0 {
		return closed
	}
	view := venueDriftView{Status: "healthy", Median: &report.MedianAbsDriftBPS}
	switch {
	case report.Reason == "SLIPPAGE_DRIFT" && report.RecommendAction == "DEMOTE_SLIPPAGE_DRIFT":
		if median.Cmp(threshold) < 0 || len(report.SpreadFloorAdjustmentBPS) == 0 {
			return closed
		}
		for _, row := range report.Fills {
			v, ok := report.SpreadFloorAdjustmentBPS[row.Symbol]
			if !ok || strings.HasPrefix(v.String(), "-") {
				return closed
			}
		}
		view.Status, view.RecommendedAction = "slippage_drift", report.RecommendAction
	case report.Reason != "" || report.RecommendAction != "" || len(report.SpreadFloorAdjustmentBPS) != 0 || median.Cmp(threshold) > 0:
		return closed
	case median.Cmp(big.NewRat(10, 1)) > 0:
		// A custom producer threshold cannot raise Cobalt's green limit.
		view.Status = "above_limit"
	}
	return view
}

func consistentDrift(rows []observer.FillDrift, median *big.Rat) bool {
	values := make([]*big.Rat, len(rows))
	for i, row := range rows {
		if row.Symbol == "" || (row.Side != "buy" && row.Side != "sell") || (row.Key == "" && row.Bar == "") {
			return false
		}
		for _, pair := range [][2]money.WireDecimal{{row.FillBPS, row.AbsFillBPS}, {row.FeeBPS, row.AbsFeeBPS}, {row.SlippageBPS, row.AbsSlippageBPS}} {
			if strings.TrimPrefix(pair[0].String(), "-") != pair[1].String() {
				return false
			}
		}
		fill, fillOK := new(big.Rat).SetString(row.FillBPS.String())
		fee, feeOK := new(big.Rat).SetString(row.FeeBPS.String())
		slip, slipOK := new(big.Rat).SetString(row.SlippageBPS.String())
		if !fillOK || !feeOK || !slipOK {
			return false
		}
		// The producer rounds fill, fee and their sum independently to
		// twelve places. Their displayed sum can differ by one last unit.
		residual := new(big.Rat).Add(fill, fee)
		residual.Sub(residual, slip)
		if residual.Abs(residual).Cmp(big.NewRat(1, 1_000_000_000_000)) > 0 {
			return false
		}
		values[i] = slip.Abs(slip)
	}
	slices.SortFunc(values, (*big.Rat).Cmp)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return median.Cmp(values[mid]) == 0
	}
	// The independently rounded midpoint can differ from the average
	// of two rounded endpoints by half a unit in the last place.
	average := new(big.Rat).Add(values[mid-1], values[mid])
	average.Quo(average, big.NewRat(2, 1))
	delta := new(big.Rat).Sub(median, average)
	return delta.Abs(delta).Cmp(big.NewRat(1, 2_000_000_000_000)) <= 0
}
