package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsFrontierOp = "options-width-frontier"

func evaluateOptionsFrontier(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsFrontierOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "equity", "fee", "ticks", "premium-pct", "summaries", "out"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsFrontierOp {
		return errOperator
	}
	path := values["out"]
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.HasSuffix(name, ".json") ||
		strings.HasPrefix(name, ".") || snapshotName.MatchString(name) || strings.Contains(strings.ToUpper(path), "HOLDOUT") ||
		strings.Contains(path, "/gelt-datalake/") {
		return errOperator
	}
	cfg, err := frontierConfig(values)
	if err != nil {
		return errOperator
	}
	report, err := options.EvaluateWidthFrontier(cfg)
	if err != nil {
		return errOperator
	}
	data, err := marshalFrontier(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	// Same confined, owner-only, create-once publication as FLEET-783.
	if publishViability(path, data) != nil {
		return errSnapshot
	}
	_, err = out.Write(data)
	return err
}

func frontierNumber(s string) (money.Decimal, error) {
	if !optionPrice.MatchString(s) {
		return money.Decimal{}, errOperator
	}
	return money.Parse(s)
}

func frontierConfig(values map[string]string) (options.FrontierConfig, error) {
	var cfg options.FrontierConfig
	var err error
	cfg.EquityUSD, err = frontierNumber(values["equity"])
	if err != nil {
		return cfg, err
	}
	cfg.FeePerContractUSD, err = frontierNumber(values["fee"])
	if err != nil {
		return cfg, err
	}
	if raw := values["premium-pct"]; raw != "" {
		p, err := frontierNumber(raw)
		if err != nil {
			return cfg, err
		}
		cfg.PremiumPct = &p
	}
	if raw := values["ticks"]; raw != "" {
		for _, s := range strings.SplitN(raw, ",", 4) {
			tick, err := frontierNumber(s)
			if err != nil {
				return cfg, err
			}
			cfg.ComboSpreadsUSD = append(cfg.ComboSpreadsUSD, tick)
		}
	}
	if raw := values["summaries"]; raw != "" {
		cfg.Summaries, err = frontierSummaries(raw)
	}
	return cfg, err
}

type frontierSummaryJSON struct {
	Evidence              string            `json:"evidence"`
	Feed                  string            `json:"feed"`
	ContractTermsStatus   string            `json:"contract_terms_status"`
	Root                  string            `json:"root"`
	WidthUSD              money.WireDecimal `json:"width_usd"`
	Pairs                 int               `json:"pairs"`
	MedianNaturalComboUSD money.WireDecimal `json:"median_natural_combo_usd"`
}

// Accept only a bounded inline summary array. Require the documented
// field order and canonical encoding to reject duplicate or aliased keys.
func frontierSummaries(raw string) ([]options.FrontierSummary, error) {
	var rows []frontierSummaryJSON
	var compact bytes.Buffer
	if len(raw) > 8192 || json.Compact(&compact, []byte(raw)) != nil || json.Unmarshal(compact.Bytes(), &rows) != nil || len(rows) == 0 || len(rows) > 12 {
		return nil, errOperator
	}
	expected, err := json.Marshal(rows)
	if err != nil || !bytes.Equal(compact.Bytes(), expected) {
		return nil, errOperator
	}
	result := make([]options.FrontierSummary, 0, len(rows))
	for _, row := range rows {
		width, err := frontierNumber(row.WidthUSD.String())
		if err != nil {
			return nil, err
		}
		median, err := frontierNumber(row.MedianNaturalComboUSD.String())
		if err != nil {
			return nil, err
		}
		result = append(result, options.FrontierSummary{
			Evidence: row.Evidence, Feed: row.Feed, ContractTermsStatus: row.ContractTermsStatus,
			Root: row.Root, WidthUSD: width, Pairs: row.Pairs, MedianNaturalComboUSD: median,
		})
	}
	return result, nil
}

type frontierWidthJSON struct {
	LossCeilingUSD           money.WireDecimal  `json:"loss_ceiling_usd"`
	DragBPSFloor             money.WireDecimal  `json:"drag_bps_floor"`
	Meets150BPSBound         bool               `json:"meets_150_bps_bound"`
	WidthUSD                 money.WireDecimal  `json:"width_usd"`
	MaxLossUSD               *money.WireDecimal `json:"max_loss_usd"`
	ReservedUSD              money.WireDecimal  `json:"reserved_usd"`
	DragBPSOfMaxLoss         *money.WireDecimal `json:"drag_bps_of_max_loss"`
	MinAccountUSDFor15PctCap money.WireDecimal  `json:"min_account_usd_for_15_pct_cap"`
	Clears150BPSGate         bool               `json:"clears_150_bps_gate"`
	Fits15PctCap             bool               `json:"fits_15_pct_cap"`
}

type frontierScenarioJSON struct {
	Kind                 string              `json:"kind"`
	ComboSpreadUSD       money.WireDecimal   `json:"combo_spread_usd"`
	FeeMultiplier        int                 `json:"fee_multiplier"`
	FeePerContractUSD    money.WireDecimal   `json:"fee_per_contract_usd"`
	FeesUSD              money.WireDecimal   `json:"fees_usd"`
	OneSpreadBPSOfSleeve money.WireDecimal   `json:"one_spread_bps_of_sleeve"`
	RoundTripDragUSD     money.WireDecimal   `json:"round_trip_drag_usd"`
	MinWidthUSD          money.WireDecimal   `json:"min_width_usd"`
	MinEquityAtGateUSD   money.WireDecimal   `json:"min_equity_at_gate_usd"`
	MinTestedWidthUSD    *money.WireDecimal  `json:"min_tested_width_usd"`
	MinTestedEquityUSD   *money.WireDecimal  `json:"min_tested_equity_usd"`
	Widths               []frontierWidthJSON `json:"widths"`
}

type frontierComparisonJSON struct {
	frontierSummaryJSON
	TheoreticalComboUSD money.WireDecimal `json:"theoretical_combo_usd"`
	MedianMinusFloorUSD money.WireDecimal `json:"median_minus_floor_usd"`
}

type frontierReportJSON struct {
	ThresholdBasis       string                   `json:"threshold_basis"`
	Tier3Locked          bool                     `json:"tier3_locked"`
	Route                string                   `json:"route"`
	Qualification        string                   `json:"qualification"`
	OptionsLiveUnlockUSD string                   `json:"options_live_unlock_usd"`
	GateStatus           string                   `json:"gate_status"`
	Model                string                   `json:"model"`
	LossBasis            string                   `json:"loss_basis"`
	EquityUSD            money.WireDecimal        `json:"equity_usd"`
	SleeveUSD            money.WireDecimal        `json:"sleeve_usd"`
	PremiumPct           *money.WireDecimal       `json:"premium_pct"`
	Scenarios            []frontierScenarioJSON   `json:"scenarios"`
	ObservedStatus       string                   `json:"observed_status"`
	Comparisons          []frontierComparisonJSON `json:"comparisons"`
}

func marshalFrontier(r options.FrontierReport) ([]byte, error) {
	var err error
	wire := func(d money.Decimal, places int) money.WireDecimal {
		if err != nil {
			return money.WireDecimal{}
		}
		var w money.WireDecimal
		w, err = money.NewWireDecimal(d, places)
		return w
	}
	// Rounding to nearest alone can leave an account one cent short.
	ceiling := func(d money.Decimal, places int) money.WireDecimal {
		w := wire(d, places)
		if err != nil {
			return w
		}
		var rounded money.Decimal
		rounded, err = money.Parse(w.String())
		if err != nil || rounded.Cmp(d) >= 0 {
			return w
		}
		unit := money.Int(1)
		for range places {
			unit = unit.Mul(money.Int(10))
		}
		return wire(rounded.Add(money.Int(1).Quo(unit)), places)
	}
	out := frontierReportJSON{
		ThresholdBasis: r.ThresholdBasis,
		Tier3Locked:    r.Tier3Locked, Route: r.Route, Qualification: r.Qualification, OptionsLiveUnlockUSD: r.OptionsLiveUnlockUSD,
		GateStatus: r.GateStatus, Model: "THEORETICAL_FULL_SPREAD_EACH_SIDE", LossBasis: r.LossBasis,
		EquityUSD: wire(r.EquityUSD, 2), SleeveUSD: wire(r.SleeveUSD, 4), ObservedStatus: r.ObservedStatus,
		Comparisons: []frontierComparisonJSON{},
	}
	if r.PremiumPct != nil {
		p := wire(*r.PremiumPct, 2)
		out.PremiumPct = &p
	}
	for _, s := range r.Scenarios {
		row := frontierScenarioJSON{
			Kind: s.Kind, ComboSpreadUSD: wire(s.ComboSpreadUSD, 2), FeeMultiplier: s.FeeMultiplier,
			FeePerContractUSD: wire(s.FeePerContractUSD, 16), FeesUSD: wire(s.FeesUSD, 16),
			OneSpreadBPSOfSleeve: wire(s.OneSpreadBPSOfSleeve, 18), RoundTripDragUSD: wire(s.RoundTripDragUSD, 16),
			MinWidthUSD: ceiling(s.MinWidthUSD, 18), MinEquityAtGateUSD: ceiling(s.MinEquityAtGateUSD, 2),
		}
		if s.MinTestedWidthUSD != nil {
			width, account := wire(*s.MinTestedWidthUSD, 2), ceiling(*s.MinTestedEquityUSD, 2)
			row.MinTestedWidthUSD, row.MinTestedEquityUSD = &width, &account
		}
		for _, v := range s.Widths {
			w := frontierWidthJSON{
				LossCeilingUSD: wire(v.LossCeilingUSD, 2), DragBPSFloor: wire(v.DragBPSFloor, 18), Meets150BPSBound: v.Meets150BPSBound,
				WidthUSD: wire(v.WidthUSD, 2), ReservedUSD: wire(v.ReservedUSD, 16),
				MinAccountUSDFor15PctCap: ceiling(v.MinAccountUSDFor15PctCap, 2),
				Clears150BPSGate:         v.Clears150BPSGate, Fits15PctCap: v.Fits15PctCap,
			}
			if v.MaxLossUSD != nil {
				loss, ratio := wire(*v.MaxLossUSD, 2), wire(*v.DragBPSOfMaxLoss, 18)
				w.MaxLossUSD, w.DragBPSOfMaxLoss = &loss, &ratio
			}
			row.Widths = append(row.Widths, w)
		}
		out.Scenarios = append(out.Scenarios, row)
	}
	for _, c := range r.Comparisons {
		out.Comparisons = append(out.Comparisons, frontierComparisonJSON{
			frontierSummaryJSON: frontierSummaryJSON{c.Evidence, c.Feed, c.ContractTermsStatus, c.Root, wire(c.WidthUSD, 2), c.Pairs, wire(c.MedianNaturalComboUSD, 16)},
			TheoreticalComboUSD: wire(c.TheoreticalComboUSD, 2), MedianMinusFloorUSD: wire(c.MedianMinusFloorUSD, 16),
		})
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}
