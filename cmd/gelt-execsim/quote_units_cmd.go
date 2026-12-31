package main

import (
	"encoding/json"
	"errors"
	"io"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

const quoteUnitsUsage = "-normalize-equity-quotes FIXTURE.json"

type normalizedAsk struct {
	SessionDate    string            `json:"session_date"`
	Feed           string            `json:"feed"`
	SizeUnit       string            `json:"size_unit"`
	SchemaEra      string            `json:"schema_era"`
	Ask            money.WireDecimal `json:"ask"`
	Size           money.WireDecimal `json:"size"`
	Shares         money.WireDecimal `json:"shares"`
	Depth          money.WireDecimal `json:"displayed_depth_usd"`
	FillGuaranteed bool              `json:"fill_guaranteed"`
}

func normalizeAsk(raw json.RawMessage) (normalizedAsk, error) {
	var row normalizedAsk
	if !driftObject(raw, map[string]any{
		"session_date": &row.SessionDate, "feed": &row.Feed, "size_unit": &row.SizeUnit,
		"schema_era": &row.SchemaEra, "ask": &row.Ask, "size": &row.Size,
	}, nil) {
		return normalizedAsk{}, execsim.ErrUnavailableUnitConversion
	}
	ask, err := money.Parse(row.Ask.String())
	if err != nil {
		return normalizedAsk{}, execsim.ErrUnavailableUnitConversion
	}
	size, err := money.Parse(row.Size.String())
	if err != nil {
		return normalizedAsk{}, execsim.ErrUnavailableUnitConversion
	}
	result, err := execsim.NormalizeEquityQuote(execsim.EquityQuote{
		SessionDate: row.SessionDate, Feed: row.Feed, SizeUnit: row.SizeUnit,
		SchemaEra: row.SchemaEra, Ask: ask, Size: size,
	})
	if err != nil {
		return normalizedAsk{}, err
	}
	// Preserve all decimal places, or reject a product outside the wire limit.
	row.Shares, err = money.ParseWireDecimal(result.Shares.String())
	if err != nil {
		return normalizedAsk{}, execsim.ErrUnavailableUnitConversion
	}
	row.Depth, err = money.ParseWireDecimal(result.DisplayedDepthUSD.String())
	if err != nil {
		return normalizedAsk{}, execsim.ErrUnavailableUnitConversion
	}
	return row, nil
}

func runQuoteUnits(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: gelt-execsim " + quoteUnitsUsage)
	}
	raw, err := makerFixture(args[0])
	var schema string
	var locked, synthetic bool
	var quotes []json.RawMessage
	if err != nil || !driftObject(raw, map[string]any{
		"schema": &schema, "tier3_locked": &locked, "synthetic": &synthetic, "quotes": &quotes,
	}, nil) || schema != "gelt.synthetic.equity_quotes.v1" || !locked || !synthetic || len(quotes) == 0 {
		return execsim.ErrUnavailableUnitConversion
	}

	rows := make([]normalizedAsk, len(quotes))
	for i, quote := range quotes {
		rows[i], err = normalizeAsk(quote)
		if err != nil {
			return err
		}
	}
	return json.NewEncoder(out).Encode(struct {
		Schema    string          `json:"schema"`
		Locked    bool            `json:"tier3_locked"`
		Synthetic bool            `json:"synthetic"`
		Quotes    []normalizedAsk `json:"quotes"`
	}{"gelt.execsim.equity_quotes.v1", locked, synthetic, rows})
}
