package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"gelt/pkg/risk"
)

const (
	optionStressCLIInputMaxBytes  = 1 << 20
	optionStressCLIOutputMaxBytes = 8 << 20
	optionStressCLIHelp           = `Usage: gelt stress-test INPUT.json

Reads one explicitly supplied local option-position scenario input (maximum 1 MiB)
and writes a deterministic JSON stress report. The input supplies the reference
spot, rate, dividend yield, each option's strike, expiration, signed quantity,
multiplier and annualized IV, plus spot multipliers, additive IV shifts and
elapsed 24-hour decay days. Scenarios are descriptive model values relative to
the caller-supplied baseline. Unsupported spot, IV, time or post-expiration
scenarios remain unavailable with coverage and fixed reason codes.

The report also summarizes supplied IV skew by expiry/type and median term
structure by expiry. These diagnostics do not interpolate or recommend trades.
No configuration, credentials, account, market data, provider or network is
used. No strategy, recommendation, alert, order or execution is produced.
Values use bounded float64 European Black-Scholes assumptions, not exact
accounting. Use -- before an input path that begins with a dash.
`
)

func runOptionStressTest(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "stress-test: "+code)
		}
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if stdout == nil {
			return fail("output_error")
		}
		if n, err := io.WriteString(stdout, optionStressCLIHelp); err != nil || n != len(optionStressCLIHelp) {
			return fail("output_error")
		}
		return 0
	}
	inputPath := ""
	switch {
	case len(args) == 1:
		inputPath = args[0]
	case len(args) == 2 && args[0] == "--":
		inputPath = args[1]
	default:
		return fail("invalid_arguments")
	}
	if inputPath == "" {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	f, err := openOfflineCSV(inputPath)
	if err != nil {
		return fail("input_file")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, optionStressCLIInputMaxBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return fail("input_file")
	}
	if len(data) > optionStressCLIInputMaxBytes {
		return fail("resource_limit")
	}
	if !validOptionStressJSON(data) {
		return fail("invalid_input")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var input risk.OptionStressInput
	if err := decoder.Decode(&input); err != nil {
		return fail("invalid_input")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fail("invalid_input")
	}
	report, err := risk.AnalyzeOptionStress(input)
	if err != nil {
		return fail("invalid_input")
	}
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fail("report_error")
	}
	body = append(body, '\n')
	if len(body) > optionStressCLIOutputMaxBytes {
		return fail("report_too_large")
	}
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}

// validOptionStressJSON rejects invalid UTF-8, duplicate keys and noncanonical
// object fields before encoding/json's case-insensitive field matching runs.
func validOptionStressJSON(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	positionSchema := &optionStressJSONSchema{objectFields: map[string]*optionStressJSONSchema{}}
	for _, key := range []string{"id", "option_type", "strike", "expiration", "quantity", "multiplier", "implied_volatility"} {
		positionSchema.objectFields[key] = nil
	}
	positionSchema.requiredFields = []string{"id", "option_type", "strike", "expiration", "quantity", "multiplier", "implied_volatility"}
	gridSchema := &optionStressJSONSchema{objectFields: map[string]*optionStressJSONSchema{}}
	for _, key := range []string{"spot_multipliers", "volatility_shifts", "decay_days"} {
		gridSchema.objectFields[key] = &optionStressJSONSchema{}
	}
	gridSchema.requiredFields = []string{"spot_multipliers", "volatility_shifts", "decay_days"}
	rootSchema := &optionStressJSONSchema{objectFields: map[string]*optionStressJSONSchema{
		"underlying": nil, "as_of": nil, "spot": nil, "risk_free_rate": nil,
		"dividend_yield": nil, "positions": {arrayElement: positionSchema}, "grid": gridSchema,
	}}
	rootSchema.requiredFields = []string{"underlying", "as_of", "spot", "risk_free_rate", "dividend_yield", "positions", "grid"}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if !consumeOptionStressJSONValue(decoder, rootSchema) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

type optionStressJSONSchema struct {
	objectFields   map[string]*optionStressJSONSchema
	arrayElement   *optionStressJSONSchema
	requiredFields []string
}

func consumeOptionStressJSONValue(decoder *json.Decoder, schema *optionStressJSONSchema) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	if token == nil {
		return false
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return true
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, keyErr := decoder.Token()
			if keyErr != nil {
				return false
			}
			key, ok := keyToken.(string)
			if !ok {
				return false
			}
			var child *optionStressJSONSchema
			if schema != nil && schema.objectFields != nil {
				var allowed bool
				child, allowed = schema.objectFields[key]
				if !allowed {
					return false
				}
			}
			if _, exists := seen[key]; exists {
				return false
			}
			seen[key] = struct{}{}
			if !consumeOptionStressJSONValue(decoder, child) {
				return false
			}
		}
		closeToken, closeErr := decoder.Token()
		if closeErr != nil || closeToken != json.Delim('}') {
			return false
		}
		if schema != nil {
			for _, required := range schema.requiredFields {
				if _, exists := seen[required]; !exists {
					return false
				}
			}
		}
		return true
	case '[':
		for decoder.More() {
			var child *optionStressJSONSchema
			if schema != nil {
				child = schema.arrayElement
			}
			if !consumeOptionStressJSONValue(decoder, child) {
				return false
			}
		}
		closeToken, closeErr := decoder.Token()
		return closeErr == nil && closeToken == json.Delim(']')
	default:
		return false
	}
}
