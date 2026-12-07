package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"gelt/pkg/risk"
)

const riskReportMaxInputBytes = 1 << 20

const riskReportHelp = `Usage: gelt risk-report INPUT.json

Reads one explicitly supplied local JSON portfolio snapshot (maximum 1 MiB).
Positions, option marks, spots, Greeks, equity, and optional limits come only
from that file. Null or omitted mark/spot/Greek/equity fields remain unavailable;
incomplete aggregates are reported with coverage and are never filled with zero.
Output is deterministic JSON. A limit status is informational only: this command
does not select, recommend, allow, block, or execute anything.
No configuration, account, provider, credentials, or network request is used.
Use -- before a path that begins with a dash. --help and -h show this text.
`

func runRiskReport(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "risk-report: "+code)
		}
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if stdout == nil {
			return fail("output_error")
		}
		if n, err := io.WriteString(stdout, riskReportHelp); err != nil || n != len(riskReportHelp) {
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
	data, readErr := io.ReadAll(io.LimitReader(f, riskReportMaxInputBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return fail("input_file")
	}
	if len(data) > riskReportMaxInputBytes {
		return fail("resource_limit")
	}
	if !validRiskReportJSON(data) {
		return fail("invalid_input")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var input risk.PortfolioRiskInput
	if err := decoder.Decode(&input); err != nil {
		return fail("invalid_input")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fail("invalid_input")
	}
	report, err := risk.AnalyzePortfolioRisk(input)
	if err != nil {
		return fail("invalid_input")
	}
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fail("report_error")
	}
	body = append(body, '\n')
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}

// validRiskReportJSON rejects invalid UTF-8, duplicate keys, and noncanonical
// object fields before encoding/json can apply its case-insensitive matching.
func validRiskReportJSON(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	positionSchema := &riskReportJSONSchema{objectFields: map[string]*riskReportJSONSchema{}}
	for _, key := range []string{"id", "underlying", "option_type", "quantity", "multiplier", "option_mark_usd", "underlying_spot_usd", "delta", "gamma", "theta", "vega"} {
		positionSchema.objectFields[key] = nil
	}
	limitsSchema := &riskReportJSONSchema{objectFields: map[string]*riskReportJSONSchema{}}
	for _, key := range []string{"max_gross_option_market_value_usd", "max_gross_delta_adjusted_exposure_usd", "max_absolute_net_delta_adjusted_exposure_usd", "max_drawdown_pct"} {
		limitsSchema.objectFields[key] = nil
	}
	positionsSchema := &riskReportJSONSchema{arrayElement: positionSchema}
	rootSchema := &riskReportJSONSchema{objectFields: map[string]*riskReportJSONSchema{
		"positions":          positionsSchema,
		"current_equity_usd": nil,
		"peak_equity_usd":    nil,
		"limits":             limitsSchema,
	}}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if !consumeRiskReportJSONValue(decoder, rootSchema) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

type riskReportJSONSchema struct {
	objectFields map[string]*riskReportJSONSchema
	arrayElement *riskReportJSONSchema
}

func consumeRiskReportJSONValue(decoder *json.Decoder, schema *riskReportJSONSchema) bool {
	token, err := decoder.Token()
	if err != nil {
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
			keyToken, err := decoder.Token()
			if err != nil {
				return false
			}
			key, ok := keyToken.(string)
			if !ok {
				return false
			}
			var childSchema *riskReportJSONSchema
			if schema != nil && schema.objectFields != nil {
				var allowed bool
				childSchema, allowed = schema.objectFields[key]
				if !allowed {
					return false
				}
			}
			if _, exists := seen[key]; exists {
				return false
			}
			seen[key] = struct{}{}
			if !consumeRiskReportJSONValue(decoder, childSchema) {
				return false
			}
		}
		closeToken, err := decoder.Token()
		return err == nil && closeToken == json.Delim('}')
	case '[':
		for decoder.More() {
			var elementSchema *riskReportJSONSchema
			if schema != nil {
				elementSchema = schema.arrayElement
			}
			if !consumeRiskReportJSONValue(decoder, elementSchema) {
				return false
			}
		}
		closeToken, err := decoder.Token()
		return err == nil && closeToken == json.Delim(']')
	default:
		return false
	}
}
