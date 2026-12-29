package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

const makerUsage = "-maker-fill-model FIXTURE.json [--markdown]"

var errMakerFixture = errors.New("expected a complete local synthetic maker fixture")

func makerFixture(path string) ([]byte, error) {
	if filepath.Clean(path) != path || strings.HasPrefix(path, "-") ||
		!strings.HasSuffix(path, ".json") || strings.ContainsAny(path, ":\\") {
		return nil, errMakerFixture
	}
	for part := range strings.SplitSeq(strings.ToLower(path), "/") {
		if strings.HasPrefix(part, ".") || strings.Contains(part, "holdout") {
			return nil, errMakerFixture
		}
	}
	// Pin the entire parent without symlink traversal. parityRead opens
	// nonblocking beneath it and checks the actual descriptor and link count.
	dir, err := parityDirectory(filepath.Dir(path))
	if err != nil {
		return nil, errMakerFixture
	}
	defer func() { _ = dir.Close() }()
	raw, err := parityRead(dir, "", filepath.Base(path))
	if err != nil || len(raw) > 16<<10 || !utf8.Valid(raw) {
		return nil, errMakerFixture
	}
	return raw, nil
}

type makerAssumptions struct {
	Spread       money.WireDecimal `json:"spread_bps"`
	Adverse      money.WireDecimal `json:"adverse_selection_bps"`
	Chase        money.WireDecimal `json:"missed_chase_bps"`
	TimeoutChase money.WireDecimal `json:"timeout_chase_bps"`
	Probability  money.WireDecimal `json:"fill_probability"`
	Ratio        money.WireDecimal `json:"timeout_fill_ratio"`
}

func decodeMakerScenario(raw json.RawMessage) (makerAssumptions, execsim.MakerScenario, error) {
	var a makerAssumptions
	var s execsim.MakerScenario
	if !driftObject(raw, map[string]any{
		"spread_bps": &a.Spread, "adverse_selection_bps": &a.Adverse,
		"missed_chase_bps": &a.Chase, "timeout_chase_bps": &a.TimeoutChase,
		"fill_probability": &a.Probability, "timeout_fill_ratio": &a.Ratio,
	}, nil) {
		return a, s, errMakerFixture
	}
	for dst, src := range map[*money.Decimal]money.WireDecimal{
		&s.Spread: a.Spread, &s.AdverseSelection: a.Adverse,
		&s.MissedChase: a.Chase, &s.TimeoutChase: a.TimeoutChase,
		&s.FillProbability: a.Probability, &s.TimeoutRatio: a.Ratio,
	} {
		value, err := money.Parse(src.String())
		if err != nil {
			return a, s, errMakerFixture
		}
		*dst = value
	}
	return a, s, nil
}

type makerCostJSON struct {
	BPS money.WireDecimal `json:"expected_cost_bps"`
	USD money.WireDecimal `json:"expected_cost_usd"`
}

type makerThresholdJSON struct {
	Numerator   money.WireDecimal `json:"numerator_bps"`
	Denominator money.WireDecimal `json:"denominator_bps"`
	Probability money.WireDecimal `json:"probability"`
}

type makerComparisonJSON struct {
	Asset     string              `json:"asset"`
	Stress    int                 `json:"fee_multiplier"`
	MakerFee  money.WireDecimal   `json:"maker_fee_bps"`
	TakerFee  money.WireDecimal   `json:"taker_fee_bps"`
	Taker     makerCostJSON       `json:"taker_collar"`
	Rest      makerCostJSON       `json:"maker_rest"`
	Timeout   makerCostJSON       `json:"maker_timeout_cross"`
	Threshold *makerThresholdJSON `json:"breakeven"`
	Beats     bool                `json:"maker_rest_beats_taker"`
}

type makerRegime struct {
	Name        string                `json:"regime"`
	Assumptions makerAssumptions      `json:"modeled_inputs"`
	Rows        []makerComparisonJSON `json:"comparisons"`
}

type makerReport struct {
	Schema    string            `json:"schema"`
	Status    string            `json:"status"`
	Route     string            `json:"route"`
	Locked    bool              `json:"tier3_locked"`
	Synthetic bool              `json:"synthetic"`
	Floor     money.WireDecimal `json:"owner_btc_floor"`
	Cap       money.WireDecimal `json:"sleeve_cap_usd"`
	Regimes   []makerRegime     `json:"regimes"`
}

func makerWireRow(r execsim.MakerComparison) (makerComparisonJSON, error) {
	var err error
	wire := func(d money.Decimal, places int) money.WireDecimal {
		var w money.WireDecimal
		if err == nil {
			w, err = money.NewWireDecimal(d, places)
		}
		return w
	}
	// Six input places, one for halving, six for weighting, four for USD.
	cost := func(c execsim.MakerCost) makerCostJSON {
		return makerCostJSON{BPS: wire(c.BPS, 13), USD: wire(c.USD, 17)}
	}
	row := makerComparisonJSON{
		Asset: r.Asset, Stress: r.Stress, Beats: r.RestBeatsTaker,
		MakerFee: wire(r.MakerFee, 0), TakerFee: wire(r.TakerFee, 0),
		Taker: cost(r.TakerCollar), Rest: cost(r.MakerRest), Timeout: cost(r.TimeoutCross),
	}
	if t := r.Breakeven; t != nil {
		row.Threshold = &makerThresholdJSON{
			Numerator: wire(t.Numerator, 6), Denominator: wire(t.Denominator, 6),
			Probability: wire(t.Probability, 18),
		}
	}
	return row, err
}

func modelMakerFixture(data []byte) (makerReport, error) {
	var schema string
	var locked, synthetic bool
	var etf, maker, taker money.WireDecimal
	names := [...]string{"flat", "trending", "gap_open", "high_vol_spike"}
	var inputs [len(names)]json.RawMessage
	fields := map[string]any{
		"schema": &schema, "tier3_locked": &locked, "synthetic": &synthetic,
		"etf_fee_bps": &etf, "crypto_maker_fee_bps": &maker, "crypto_taker_fee_bps": &taker,
	}
	for i, name := range names {
		fields[name] = &inputs[i]
	}
	if !driftObject(data, fields, nil) || schema != "gelt.synthetic.maker_fill.v1" || !locked || !synthetic ||
		etf.String() != money.Int(execsim.ETFFeeBPS).String() ||
		maker.String() != money.Int(execsim.CryptoMakerBPS).String() ||
		taker.String() != money.Int(execsim.CryptoTakerBPS).String() {
		return makerReport{}, errMakerFixture
	}
	report := makerReport{
		Schema: "gelt.execsim.maker_fill.v1", Status: "NOT_QUALIFIED", Route: "ROUTE_SHADOW_ONLY",
		Locked: true, Synthetic: true,
	}
	var err error
	report.Floor, err = money.ParseWireDecimal("0.000207247")
	if err != nil {
		return makerReport{}, err
	}
	report.Cap, err = money.NewWireDecimal(money.Int(execsim.MakerSleeveUSD), 2)
	if err != nil {
		return makerReport{}, err
	}
	for i, name := range names {
		a, scenario, err := decodeMakerScenario(inputs[i])
		if err != nil {
			return makerReport{}, err
		}
		rows, err := execsim.CompareMakerFill(scenario)
		if err != nil {
			return makerReport{}, errMakerFixture
		}
		regime := makerRegime{Name: name, Assumptions: a}
		for _, r := range rows {
			row, err := makerWireRow(r)
			if err != nil {
				return makerReport{}, err
			}
			regime.Rows = append(regime.Rows, row)
		}
		report.Regimes = append(report.Regimes, regime)
	}
	return report, nil
}

func runMakerFill(args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 || len(args) == 2 && args[1] != "--markdown" {
		return errors.New(makerUsage)
	}
	raw, err := makerFixture(args[0])
	if err != nil {
		return err
	}
	report, err := modelMakerFixture(raw)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		return json.NewEncoder(out).Encode(report)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Synthetic maker costs · %s · %s\n\ntier3_locked: %t · synthetic: %t · BTC floor %s · $%s per sleeve\n\n",
		report.Status, report.Route, report.Locked, report.Synthetic, report.Floor, report.Cap)
	b.WriteString("Modeled probabilities and ratios only. No observed fills or execution guidance. Costs are bps and USD per side. Rest beats taker strictly above the exact threshold.\n")
	for _, regime := range report.Regimes {
		a := regime.Assumptions
		fmt.Fprintf(&b, "\n## %s\n\nFill probability %s · timeout fraction %s · spread %s · adverse %s · chase %s · timeout chase %s bps\n\n",
			regime.Name, a.Probability, a.Ratio, a.Spread, a.Adverse, a.Chase, a.TimeoutChase)
		b.WriteString("| Asset | Fees | Maker, taker bps | taker_collar | maker_rest | maker_timeout_cross | Breakeven | Rest cheaper |\n|---|---|---|---|---|---|---|---|\n")
		for _, r := range regime.Rows {
			threshold := "impossible"
			if t := r.Threshold; t != nil {
				threshold = fmt.Sprintf("%s ÷ %s (≈ %s)", t.Numerator, t.Denominator, t.Probability)
			}
			fmt.Fprintf(&b, "| %s | %dx | %s, %s | %s, %s | %s, %s | %s, %s | %s | %t |\n",
				r.Asset, r.Stress, r.MakerFee, r.TakerFee, r.Taker.BPS, r.Taker.USD, r.Rest.BPS, r.Rest.USD,
				r.Timeout.BPS, r.Timeout.USD, threshold, r.Beats)
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}
