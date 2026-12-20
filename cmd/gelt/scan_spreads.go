package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/pkg/pricing"
	"gelt/pkg/risk"
)

const (
	scanSpreadsChainMaxBytes      = 8 << 20
	scanSpreadsDefinitionsMaxSize = 1 << 20
	scanSpreadsOutputMaxBytes     = 16 << 20
	scanSpreadsMaxStructures      = 50
	scanSpreadsMaxLegs            = 200
)

const scanSpreadsHelp = `Usage: gelt scan-spreads ENRICHED_CHAIN.json STRUCTURES.json

Analyzes only the explicitly supplied hypothetical option structures against a
local ` + "`options-chain --enrich`" + ` report. STRUCTURES.json contains one to fifty
named structures with kind vertical_spread, iron_condor, straddle, or strangle,
and legs containing OCC symbol, signed quantity, and explicit multiplier.
Premiums use supplied midpoints only when M29's freshness and quote-quality
checks pass; this is not an execution-quality guarantee. Output reports
expiration payoff bounds, breakevens, model/quote coverage and descriptive
pkg/risk exposures. Invalid or unavailable values carry reason codes and remain
null. The report preserves both source files and labels them unverified.

Structure order follows input order; no candidates are selected, ranked or
recommended. No configuration, credentials, account, provider, network,
strategy automation, order, or execution is used. Inputs are bounded to 8 MiB
chain JSON and 1 MiB structures JSON. Use -- before paths beginning with '-'.
--help and -h show this text.
`

type scanSpreadsInput struct {
	Structures []scanSpreadDefinition `json:"structures"`
}

type scanSpreadDefinition struct {
	ID   string                `json:"id"`
	Kind pricing.StructureKind `json:"kind"`
	Legs []scanSpreadLeg       `json:"legs"`
}

type scanSpreadLeg struct {
	Symbol     string `json:"symbol"`
	Quantity   int64  `json:"quantity"`
	Multiplier int64  `json:"multiplier"`
}

type scanSpreadReport struct {
	DataBasis      string               `json:"data_basis"`
	Interpretation string               `json:"interpretation"`
	Chain          scanSpreadChainBasis `json:"chain"`
	ChainReport    json.RawMessage      `json:"chain_report"`
	Input          json.RawMessage      `json:"input"`
	Structures     []scanSpreadResult   `json:"structures"`
}

type scanSpreadChainBasis struct {
	DataBasis     string    `json:"data_basis"`
	AsOf          time.Time `json:"as_of"`
	Spot          float64   `json:"spot"`
	RiskFreeRate  float64   `json:"risk_free_rate"`
	DividendYield float64   `json:"dividend_yield"`
	PremiumBasis  string    `json:"premium_basis"`
}

type scanSpreadResult struct {
	runnerRisk       runnerPayoff              // computed only for execution from the supplied raw chain
	ID               string                    `json:"id"`
	Kind             pricing.StructureKind     `json:"kind"`
	Status           string                    `json:"status"`
	Reasons          []string                  `json:"reasons"`
	QuoteCoverage    scanSpreadCoverage        `json:"quote_coverage"`
	ModelCoverage    scanSpreadCoverage        `json:"model_coverage"`
	Legs             []scanSpreadLegResult     `json:"legs"`
	ExpirationPayoff *scanSpreadPayoff         `json:"expiration_payoff"`
	NetModelValue    *float64                  `json:"net_model_value"`
	NetGreeks        *pricing.StructureGreeks  `json:"net_greeks"`
	RiskCheck        *risk.PortfolioRiskReport `json:"risk_check"`
}

type scanSpreadCoverage struct {
	Required  int `json:"required"`
	Available int `json:"available"`
}

type scanSpreadLegResult struct {
	Symbol          string     `json:"symbol"`
	Quantity        int64      `json:"quantity"`
	Multiplier      int64      `json:"multiplier"`
	Bid             *float64   `json:"bid"`
	Ask             *float64   `json:"ask"`
	Midpoint        *float64   `json:"midpoint"`
	QuoteAt         *time.Time `json:"quote_at"`
	LiquidityStatus string     `json:"liquidity_status"`
	ModelStatus     string     `json:"model_status"`
	Flags           []string   `json:"flags"`
	Reasons         []string   `json:"reasons"`
}

type scanSpreadPayoff struct {
	PremiumBasis   string                    `json:"premium_basis"`
	MaxProfitPnl   scanSpreadPayoffLimit     `json:"max_profit_pnl"`
	MaxLossPnl     scanSpreadPayoffLimit     `json:"max_loss_pnl"`
	BreakEvenAreas []pricing.BreakEvenRegion `json:"break_even_regions"`
}

type scanSpreadPayoffLimit struct {
	Value     float64 `json:"value"`
	Unbounded bool    `json:"unbounded"`
}

type scanSpreadChainReport struct {
	Analysis chainEnrichAnalysis `json:"analysis"`
	Input    json.RawMessage     `json:"input"`
}

func runScanSpreads(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "scan-spreads: "+code)
		}
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if stdout == nil {
			return fail("output_error")
		}
		if n, err := io.WriteString(stdout, scanSpreadsHelp); err != nil || n != len(scanSpreadsHelp) {
			return fail("output_error")
		}
		return 0
	}
	chainPath, definitionsPath, ok := parseScanSpreadsPaths(args)
	if !ok {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	chainRaw, err := readScanSpreadsFile(chainPath, scanSpreadsChainMaxBytes)
	if err != nil {
		return fail(err.Error())
	}
	definitionsRaw, err := readScanSpreadsFile(definitionsPath, scanSpreadsDefinitionsMaxSize)
	if err != nil {
		return fail(err.Error())
	}
	if !validChainEnrichJSON(chainRaw) || !validScanSpreadDefinitionsJSON(definitionsRaw) {
		return fail("invalid_input")
	}
	var chain scanSpreadChainReport
	if err := json.Unmarshal(chainRaw, &chain); err != nil || !validateM29ChainReport(chain) {
		return fail("invalid_chain_report")
	}
	var definitions scanSpreadsInput
	decoder := json.NewDecoder(bytes.NewReader(definitionsRaw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&definitions); err != nil || !validScanSpreadDefinitions(definitions) {
		return fail("invalid_input")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fail("invalid_input")
	}
	report, err := analyzeScanSpreads(chain, chainRaw, definitions, definitionsRaw)
	if err != nil {
		return fail("analysis_unavailable")
	}
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fail("report_error")
	}
	body = append(body, '\n')
	if len(body) > scanSpreadsOutputMaxBytes {
		return fail("report_too_large")
	}
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}

func parseScanSpreadsPaths(args []string) (string, string, bool) {
	paths := []string{}
	if len(args) == 3 && args[0] == "--" {
		paths = append(paths, args[1:]...)
	} else if len(args) == 2 {
		if strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
			return "", "", false
		}
		paths = append(paths, args...)
	} else {
		return "", "", false
	}
	if paths[0] == "" || paths[1] == "" || paths[0] == paths[1] {
		return "", "", false
	}
	return paths[0], paths[1], true
}

func readScanSpreadsFile(path string, maxBytes int) ([]byte, error) {
	f, err := openOfflineCSV(path)
	if err != nil {
		return nil, errors.New("input_file")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.New("input_file")
	}
	if len(data) > maxBytes {
		return nil, errors.New("resource_limit")
	}
	return data, nil
}

func validateM29ChainReport(chain scanSpreadChainReport) bool {
	a := chain.Analysis
	if a.DataBasis != "caller_supplied_unverified" || a.Model != "European Black-Scholes; descriptive only" ||
		a.AsOf.IsZero() || !finiteScanSpreadValue(a.Spot) || a.Spot < .01 || a.Spot > 1e6 || !finiteScanSpreadValue(a.Rate) || a.Rate < -1 || a.Rate > 1 ||
		a.DividendYield != 0 || a.ExpirationRule != "16:00 America/New_York on OCC expiration date" || len(a.Options) > 2000 || len(chain.Input) == 0 {
		return false
	}
	maxAge, err := time.ParseDuration(a.MaxQuoteAge)
	if err != nil || maxAge < 0 || maxAge > 24*time.Hour {
		return false
	}
	if !validChainEnrichJSON(chain.Input) {
		return false
	}
	selection := chainEnrichArgs{
		path: "supplied-chain", asOf: a.AsOf.UTC().Format(time.RFC3339Nano),
		spot: a.Spot, rate: a.Rate, maxAge: maxAge,
	}
	rows, err := enrichOptionChain(chain.Input, selection)
	if err != nil || !reflect.DeepEqual(rows, a.Options) {
		return false
	}
	underlying := ""
	for _, row := range rows {
		root := row.Symbol[:len(row.Symbol)-15]
		if underlying != "" && underlying != root {
			return false
		}
		underlying = root
	}
	return true
}

func validScanSpreadDefinitions(input scanSpreadsInput) bool {
	if len(input.Structures) == 0 || len(input.Structures) > scanSpreadsMaxStructures {
		return false
	}
	legCount := 0
	seen := make(map[string]struct{}, len(input.Structures))
	for _, structure := range input.Structures {
		if !validScanSpreadID(structure.ID) || structure.Kind == "" {
			return false
		}
		if _, exists := seen[structure.ID]; exists {
			return false
		}
		seen[structure.ID] = struct{}{}
		legCount += len(structure.Legs)
		if legCount > scanSpreadsMaxLegs {
			return false
		}
		for _, leg := range structure.Legs {
			if len(leg.Symbol) == 0 || len(leg.Symbol) > 21 {
				return false
			}
		}
	}
	return true
}

func validScanSpreadID(value string) bool {
	return value != "" && len(value) <= 128 && strings.TrimSpace(value) == value
}

func finiteScanSpreadValue(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func validScanSpreadDefinitionsJSON(data []byte) bool {
	if len(data) == 0 || !utf8.Valid(data) {
		return false
	}
	legSchema := &optionStressJSONSchema{objectFields: map[string]*optionStressJSONSchema{
		"symbol": nil, "quantity": nil, "multiplier": nil,
	}, requiredFields: []string{"symbol", "quantity", "multiplier"}}
	structureSchema := &optionStressJSONSchema{objectFields: map[string]*optionStressJSONSchema{
		"id": nil, "kind": nil, "legs": {arrayElement: legSchema},
	}, requiredFields: []string{"id", "kind", "legs"}}
	rootSchema := &optionStressJSONSchema{objectFields: map[string]*optionStressJSONSchema{
		"structures": {arrayElement: structureSchema},
	}, requiredFields: []string{"structures"}}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if !consumeOptionStressJSONValue(decoder, rootSchema) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

func analyzeScanSpreads(chain scanSpreadChainReport, chainRaw []byte, input scanSpreadsInput, inputRaw []byte) (scanSpreadReport, error) {
	quotes := make(map[string]chainEnrichOption, len(chain.Analysis.Options))
	for _, option := range chain.Analysis.Options {
		quotes[option.Symbol] = option
	}
	report := scanSpreadReport{
		DataBasis:      "caller_supplied_unverified",
		Interpretation: "explicit_hypothetical_structure_analysis; no candidate ranking or recommendation",
		Chain: scanSpreadChainBasis{
			DataBasis: chain.Analysis.DataBasis, AsOf: chain.Analysis.AsOf,
			Spot: chain.Analysis.Spot, RiskFreeRate: chain.Analysis.Rate,
			DividendYield: chain.Analysis.DividendYield,
			PremiumBasis:  "fresh_quote_quality_pass_midpoint",
		},
		ChainReport: append(json.RawMessage(nil), chainRaw...),
		Input:       append(json.RawMessage(nil), inputRaw...),
		Structures:  make([]scanSpreadResult, 0, len(input.Structures)),
	}
	for _, definition := range input.Structures {
		report.Structures = append(report.Structures, analyzeOneScanSpread(chain.Analysis, definition, quotes))
	}
	return report, nil
}

func analyzeOneScanSpread(chain chainEnrichAnalysis, definition scanSpreadDefinition, quotes map[string]chainEnrichOption) scanSpreadResult {
	result := scanSpreadResult{
		ID: definition.ID, Kind: definition.Kind, Status: "unavailable", Reasons: []string{},
		QuoteCoverage: scanSpreadCoverage{Required: len(definition.Legs)},
		ModelCoverage: scanSpreadCoverage{Required: len(definition.Legs)},
		Legs:          make([]scanSpreadLegResult, 0, len(definition.Legs)),
	}
	structure := pricing.OptionStructure{Kind: definition.Kind, Legs: make([]pricing.StructureLeg, 0, len(definition.Legs))}
	riskPositions := make([]risk.PortfolioRiskPosition, 0, len(definition.Legs))
	qualityReady := true
	modelReady := true
	structureInvalid := false
	riskInputsValid := true
	var commonUnderlying, commonExpiry string
	seenSymbols := map[string]struct{}{}
	expectedLegs, knownKind := scanSpreadExpectedLegs(definition.Kind)
	if !knownKind {
		structureInvalid = true
		result.Reasons = appendReason(result.Reasons, "unsupported_structure_kind")
	} else if len(definition.Legs) != expectedLegs {
		structureInvalid = true
		result.Reasons = appendReason(result.Reasons, "invalid_leg_count")
	}
	for _, requested := range definition.Legs {
		legResult := scanSpreadLegResult{
			Symbol: requested.Symbol, Quantity: requested.Quantity, Multiplier: requested.Multiplier,
			LiquidityStatus: "unavailable", ModelStatus: "unavailable", Flags: []string{}, Reasons: []string{},
		}
		identity, identityOK := parseEnrichOCC(requested.Symbol)
		if !identityOK {
			legResult.Reasons = append(legResult.Reasons, "invalid_occ_symbol")
			result.Reasons = appendReason(result.Reasons, "invalid_occ_symbol")
			structureInvalid = true
			riskInputsValid = false
			result.Legs = append(result.Legs, legResult)
			continue
		}
		if requested.Quantity == 0 || requested.Quantity < -10_000 || requested.Quantity > 10_000 || requested.Multiplier < 1 || requested.Multiplier > 10_000 {
			legResult.Reasons = appendReason(legResult.Reasons, "invalid_quantity_or_multiplier")
			result.Reasons = appendReason(result.Reasons, "invalid_quantity_or_multiplier")
			structureInvalid = true
		}
		if _, duplicate := seenSymbols[requested.Symbol]; duplicate {
			legResult.Reasons = append(legResult.Reasons, "duplicate_contract")
			result.Reasons = appendReason(result.Reasons, "duplicate_contract")
			structureInvalid = true
			riskInputsValid = false
			result.Legs = append(result.Legs, legResult)
			continue
		}
		seenSymbols[requested.Symbol] = struct{}{}
		if commonUnderlying == "" {
			commonUnderlying, commonExpiry = requested.Symbol[:len(requested.Symbol)-15], identity.expiry
		} else {
			if commonUnderlying != requested.Symbol[:len(requested.Symbol)-15] {
				legResult.Reasons = appendReason(legResult.Reasons, "mixed_underlying")
				result.Reasons = appendReason(result.Reasons, "mixed_underlying")
				structureInvalid, riskInputsValid = true, false
			} else if commonExpiry != identity.expiry {
				legResult.Reasons = appendReason(legResult.Reasons, "mixed_expiration")
				result.Reasons = appendReason(result.Reasons, "mixed_expiration")
				structureInvalid = true
			}
		}
		quote, exists := quotes[requested.Symbol]
		if !exists {
			legResult.Reasons = append(legResult.Reasons, "symbol_not_in_chain")
			result.Reasons = appendReason(result.Reasons, "symbol_not_in_chain")
			qualityReady, modelReady = false, false
			spot := chain.Spot
			riskPositions = append(riskPositions, risk.PortfolioRiskPosition{
				ID: requested.Symbol, Underlying: commonUnderlying, OptionType: pricing.OptionType(identity.optionType),
				Quantity: requested.Quantity, Multiplier: requested.Multiplier, UnderlyingSpotUSD: &spot,
			})
			result.Legs = append(result.Legs, legResult)
			continue
		}
		legResult.Bid, legResult.Ask, legResult.Midpoint, legResult.QuoteAt = quote.Bid, quote.Ask, quote.Midpoint, quote.QuoteAt
		legResult.Flags = append([]string(nil), quote.Flags...)
		for _, flag := range quote.Flags {
			if scanSpreadQuoteQualityFlag(flag) {
				legResult.Reasons = appendReason(legResult.Reasons, flag)
				qualityReady = false
			} else if !scanSpreadKnownQuoteFlag(flag) {
				legResult.Reasons = appendReason(legResult.Reasons, "unrecognized_quote_flag")
				result.Reasons = appendReason(result.Reasons, "unrecognized_quote_flag")
				qualityReady = false
			}
		}
		if hasAnyFlag(quote.Flags, "expired_or_at_expiration") {
			legResult.Reasons = appendReason(legResult.Reasons, "contract_expired_or_at_expiration")
			qualityReady = false
		}
		if quote.Midpoint != nil && scanSpreadQuoteFlagsEligible(quote.Flags) {
			legResult.LiquidityStatus = "fresh_quote_quality_pass"
			result.QuoteCoverage.Available++
		} else {
			if len(legResult.Reasons) == 0 {
				legResult.Reasons = append(legResult.Reasons, "quote_unavailable")
			}
			qualityReady = false
		}
		modelOK := quote.ImpliedVol != nil && quote.Delta != nil && quote.Gamma != nil && quote.Vega != nil && quote.Theta != nil && legResult.LiquidityStatus == "fresh_quote_quality_pass"
		if modelOK {
			legResult.ModelStatus = "available"
			result.ModelCoverage.Available++
		} else {
			modelReady = false
			if quote.ImpliedVol == nil {
				legResult.Reasons = appendReason(legResult.Reasons, "implied_volatility_unavailable")
			}
		}
		if quote.Midpoint != nil {
			optionType := pricing.OptionType(identity.optionType)
			volatility := 0.0
			if quote.ImpliedVol != nil {
				volatility = *quote.ImpliedVol
			}
			structure.Legs = append(structure.Legs, pricing.StructureLeg{
				Option: optionType, Strike: identity.strike, Quantity: requested.Quantity,
				Multiplier: requested.Multiplier, Premium: *quote.Midpoint, Volatility: volatility,
			})
		}
		spot := chain.Spot
		riskPosition := risk.PortfolioRiskPosition{
			ID: requested.Symbol, Underlying: commonUnderlying, OptionType: pricing.OptionType(identity.optionType),
			Quantity: requested.Quantity, Multiplier: requested.Multiplier, UnderlyingSpotUSD: &spot,
		}
		if legResult.LiquidityStatus == "fresh_quote_quality_pass" {
			riskPosition.OptionMarkUSD = quote.Midpoint
		}
		if legResult.ModelStatus == "available" {
			riskPosition.Delta, riskPosition.Gamma, riskPosition.Theta, riskPosition.Vega = quote.Delta, quote.Gamma, quote.Theta, quote.Vega
		}
		riskPositions = append(riskPositions, riskPosition)
		result.Legs = append(result.Legs, legResult)
	}
	if riskInputsValid && !structureInvalid {
		if riskReport, err := risk.AnalyzePortfolioRisk(risk.PortfolioRiskInput{Positions: riskPositions}); err == nil {
			result.RiskCheck = &riskReport
		} else {
			result.Reasons = appendReason(result.Reasons, "risk_analysis_invalid_input")
		}
	} else if structureInvalid {
		result.Reasons = appendReason(result.Reasons, "risk_analysis_unavailable_invalid_structure")
	} else {
		result.Reasons = appendReason(result.Reasons, "risk_analysis_unavailable_invalid_leg")
	}
	if structureInvalid {
		result.Status = "invalid"
		return result
	}
	if !qualityReady || len(structure.Legs) != len(definition.Legs) {
		result.Reasons = appendReason(result.Reasons, "quote_coverage_incomplete")
		result.Status = "unavailable"
		return result
	}
	payoff, err := pricing.AnalyzeExpirationPayoff(structure)
	if err != nil {
		result.Status = "invalid"
		result.RiskCheck = nil
		result.Reasons = appendReason(result.Reasons, "risk_analysis_unavailable_invalid_structure")
		if errors.Is(err, pricing.ErrInvalidStructure) {
			result.Reasons = appendReason(result.Reasons, "invalid_structure_shape_or_terms")
		} else {
			result.Reasons = appendReason(result.Reasons, "invalid_payoff_inputs")
		}
		return result
	}
	result.ExpirationPayoff = &scanSpreadPayoff{
		PremiumBasis:   "fresh_quote_quality_pass_midpoint",
		MaxProfitPnl:   scanSpreadPayoffLimit{Value: payoff.MaxProfit.Value, Unbounded: payoff.MaxProfit.Unbounded},
		MaxLossPnl:     scanSpreadPayoffLimit{Value: payoff.MaxLoss.Value, Unbounded: payoff.MaxLoss.Unbounded},
		BreakEvenAreas: payoff.BreakEvenRegions,
	}
	if modelReady {
		zone, zoneErr := time.LoadLocation("America/New_York")
		if zoneErr != nil {
			modelReady = false
			result.Reasons = appendReason(result.Reasons, "expiration_timezone_unavailable")
		} else {
			expiration, timeErr := time.ParseInLocation("2006-01-02 15:04:05", commonExpiry+" 16:00:00", zone)
			if timeErr != nil {
				modelReady = false
				result.Reasons = appendReason(result.Reasons, "expiration_time_unavailable")
			} else {
				years := expiration.Sub(chain.AsOf).Hours() / (24 * 365)
				analysis, err := pricing.AnalyzeStructure(structure, pricing.StructureMarket{
					Spot: chain.Spot, Years: years, Rate: chain.Rate, DividendYield: chain.DividendYield,
				})
				if err == nil {
					result.NetModelValue = &analysis.NetModelValue
					result.NetGreeks = analysis.NetGreeks
				} else {
					modelReady = false
					result.Reasons = appendReason(result.Reasons, "model_outside_pricing_domain")
				}
			}
		}
	}
	if !modelReady {
		result.Reasons = appendReason(result.Reasons, "model_coverage_incomplete")
	}
	if modelReady {
		result.Status = "analyzed"
	} else {
		result.Status = "partial"
	}
	return result
}

func scanSpreadExpectedLegs(kind pricing.StructureKind) (int, bool) {
	switch kind {
	case pricing.VerticalSpread, pricing.Straddle, pricing.Strangle:
		return 2, true
	case pricing.IronCondor:
		return 4, true
	default:
		return 0, false
	}
}

func scanSpreadQuoteQualityFlag(flag string) bool {
	switch flag {
	case "missing_quote", "missing_quote_timestamp", "stale_quote", "crossed_market", "locked_market", "illiquid":
		return true
	default:
		return false
	}
}

func scanSpreadKnownQuoteFlag(flag string) bool {
	switch flag {
	case "missing_quote", "missing_quote_timestamp", "stale_quote", "crossed_market", "locked_market", "illiquid",
		"expired_or_at_expiration", "iv_unavailable", "greeks_unavailable":
		return true
	default:
		return false
	}
}

func scanSpreadQuoteFlagsEligible(flags []string) bool {
	for _, flag := range flags {
		if !scanSpreadKnownQuoteFlag(flag) || scanSpreadQuoteQualityFlag(flag) || flag == "expired_or_at_expiration" {
			return false
		}
	}
	return true
}

func appendReason(reasons []string, reason string) []string {
	for _, prior := range reasons {
		if prior == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}
