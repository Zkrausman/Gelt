// Command options-fixture-generator creates the deterministic, read-only
// options fixture snapshot consumed by the V2 educational UI. All model values
// are calculated offline through gelt/pkg/pricing.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"gelt/pkg/pricing"
)

const (
	defaultOutputPath = "v2/web/lib/fictional-options.generated.json"
	dayCountBasis     = 365.0
)

type ModelAssumptions struct {
	UnderlyingSpot          float64 `json:"underlyingSpot"`
	AnnualRate              float64 `json:"annualRate"`
	ContinuousDividendYield float64 `json:"continuousDividendYield"`
}

type ModelResult struct {
	MidpointPrice     float64 `json:"midpointPrice"`
	ImpliedVolatility float64 `json:"impliedVolatility"`
	Delta             float64 `json:"delta"`
	Gamma             float64 `json:"gamma"`
	Vega              float64 `json:"vega"`
	Theta             float64 `json:"theta"`
	Rho               float64 `json:"rho"`
}

type OptionRow struct {
	ID         string       `json:"id"`
	Side       string       `json:"side"`
	Expiration string       `json:"expiration"`
	Strike     float64      `json:"strike"`
	Bid        *float64     `json:"bid"`
	Ask        *float64     `json:"ask"`
	Model      *ModelResult `json:"model"`
}

type Snapshot struct {
	AsOf        string           `json:"asOf"`
	Assumptions ModelAssumptions `json:"assumptions"`
	Rows        []OptionRow      `json:"rows"`
}

type sourceRow struct {
	id         string
	side       pricing.OptionType
	expiration string
	strike     float64
	bid        *float64
	ask        *float64
}

type sourceFixture struct {
	asOf        string
	assumptions ModelAssumptions
	rows        []sourceRow
}

func number(v float64) *float64 { return &v }

func fixtureSource() sourceFixture {
	return sourceFixture{
		asOf:        "2026-12-07",
		assumptions: ModelAssumptions{UnderlyingSpot: 90, AnnualRate: 0.02, ContinuousDividendYield: 0},
		rows: []sourceRow{
			{id: "Fiction A", side: pricing.Call, expiration: "2027-01-15", strike: 90, bid: number(4.1), ask: number(4.4)},
			{id: "Fiction B", side: pricing.Put, expiration: "2027-02-19", strike: 90, bid: number(0), ask: number(0.3)},
			{id: "Fiction C", side: pricing.Call, expiration: "2027-01-15", strike: 100, bid: number(2.2), ask: number(2.5)},
			{id: "Fiction D", side: pricing.Put, expiration: "2027-02-19", strike: 100},
		},
	}
}

func calculateModel(asOf string, row sourceRow, assumptions *ModelAssumptions) *ModelResult {
	if assumptions == nil || row.bid == nil || row.ask == nil || !finite(*row.bid) || !finite(*row.ask) || *row.bid < 0 || *row.ask < *row.bid {
		return nil
	}
	asOfDate, err := time.Parse("2006-01-02", asOf)
	if err != nil {
		return nil
	}
	expiration, err := time.Parse("2006-01-02", row.expiration)
	if err != nil || !expiration.After(asOfDate) {
		return nil
	}
	years := expiration.Sub(asOfDate).Hours() / 24 / dayCountBasis
	midpoint := (*row.bid + *row.ask) / 2
	if !finite(midpoint) || midpoint <= 0 {
		return nil
	}
	// ImpliedVolatility validates Inputs.Volatility before replacing it at each
	// bisection step. This bounded placeholder is not used as the reported IV.
	in := pricing.Inputs{
		Option:        row.side,
		Spot:          assumptions.UnderlyingSpot,
		Strike:        row.strike,
		Years:         years,
		Rate:          assumptions.AnnualRate,
		DividendYield: assumptions.ContinuousDividendYield,
		Volatility:    0.2,
	}
	iv, err := pricing.ImpliedVolatility(in, midpoint)
	if err != nil {
		return nil
	}
	in.Volatility = iv
	greeks, err := pricing.Calculate(in)
	if err != nil || !greeks.GreeksAvailable {
		return nil
	}
	return &ModelResult{
		MidpointPrice:     midpoint,
		ImpliedVolatility: iv,
		Delta:             greeks.Delta,
		Gamma:             greeks.Gamma,
		Vega:              greeks.Vega,
		Theta:             greeks.Theta,
		Rho:               greeks.Rho,
	}
}

func buildSnapshot(source sourceFixture) Snapshot {
	result := Snapshot{AsOf: source.asOf, Assumptions: source.assumptions, Rows: make([]OptionRow, 0, len(source.rows))}
	for _, row := range source.rows {
		result.Rows = append(result.Rows, OptionRow{
			ID: row.id, Side: string(row.side), Expiration: row.expiration,
			Strike: row.strike, Bid: row.bid, Ask: row.ask,
			Model: calculateModel(source.asOf, row, &source.assumptions),
		})
	}
	return result
}

func renderSnapshot(source sourceFixture) ([]byte, error) {
	encoded, err := json.MarshalIndent(buildSnapshot(source), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

func run(outputPath string, check bool) error {
	if outputPath == "" {
		return errors.New("output path is empty")
	}
	expected, err := renderSnapshot(fixtureSource())
	if err != nil {
		return err
	}
	if check {
		actual, err := os.ReadFile(outputPath)
		if err != nil {
			return err
		}
		if !bytes.Equal(actual, expected) {
			return fmt.Errorf("%s is stale; regenerate it with go run ./cmd/options-fixture-generator", outputPath)
		}
		return nil
	}
	return os.WriteFile(outputPath, expected, 0o644)
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func main() {
	output := flag.String("output", defaultOutputPath, "generated fixture JSON path")
	check := flag.Bool("check", false, "verify the generated JSON without writing it")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "options-fixture-generator: unexpected arguments")
		os.Exit(2)
	}
	if err := run(*output, *check); err != nil {
		fmt.Fprintf(os.Stderr, "options-fixture-generator: %v\n", err)
		os.Exit(1)
	}
}
