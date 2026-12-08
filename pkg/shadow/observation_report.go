package shadow

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"strings"
	"time"
)

type observationM29Report struct {
	Analysis observationM29Analysis `json:"analysis"`
	Input    json.RawMessage        `json:"input"`
}

type observationM29Analysis struct {
	DataBasis      string                 `json:"data_basis"`
	Model          string                 `json:"model"`
	AsOf           time.Time              `json:"as_of"`
	Spot           float64                `json:"spot"`
	Rate           float64                `json:"risk_free_rate"`
	DividendYield  float64                `json:"dividend_yield"`
	MaxQuoteAge    string                 `json:"max_quote_age"`
	ExpirationRule string                 `json:"expiration_time_convention"`
	Options        []observationM29Option `json:"options"`
}

type observationM29Option struct {
	Symbol     string     `json:"symbol"`
	Expiration string     `json:"expiration"`
	Type       string     `json:"type"`
	Strike     float64    `json:"strike"`
	Bid        *float64   `json:"bid"`
	Ask        *float64   `json:"ask"`
	Midpoint   *float64   `json:"midpoint"`
	QuoteAt    *time.Time `json:"quote_at"`
	Flags      []string   `json:"flags"`
	ImpliedVol *float64   `json:"implied_volatility"`
	Delta      *float64   `json:"delta"`
	Gamma      *float64   `json:"gamma"`
	Vega       *float64   `json:"vega"`
	Theta      *float64   `json:"theta"`
	Rho        *float64   `json:"rho"`
}

type observationM30Basis struct {
	DataBasis     string    `json:"data_basis"`
	AsOf          time.Time `json:"as_of"`
	Spot          float64   `json:"spot"`
	RiskFreeRate  float64   `json:"risk_free_rate"`
	DividendYield float64   `json:"dividend_yield"`
	PremiumBasis  string    `json:"premium_basis"`
}

type observationM30Report struct {
	DataBasis      string                `json:"data_basis"`
	Interpretation string                `json:"interpretation"`
	Chain          observationM30Basis   `json:"chain"`
	ChainReport    json.RawMessage       `json:"chain_report"`
	Input          json.RawMessage       `json:"input"`
	Structures     []json.RawMessage     `json:"structures"`
}

type observationDefinitionInput struct {
	Structures []observationDefinition `json:"structures"`
}

type observationDefinition struct {
	ID   string                `json:"id"`
	Kind string                `json:"kind"`
	Legs []observationInputLeg `json:"legs"`
}

type observationInputLeg struct {
	Symbol     string `json:"symbol"`
	Quantity   int64  `json:"quantity"`
	Multiplier int64  `json:"multiplier"`
}

type observationM30Structure struct {
	ID               string          `json:"id"`
	Kind             string          `json:"kind"`
	Status           string          `json:"status"`
	Reasons          json.RawMessage `json:"reasons"`
	QuoteCoverage    json.RawMessage `json:"quote_coverage"`
	ModelCoverage    json.RawMessage `json:"model_coverage"`
	Legs             json.RawMessage `json:"legs"`
	ExpirationPayoff json.RawMessage `json:"expiration_payoff"`
	NetModelValue    json.RawMessage `json:"net_model_value"`
	NetGreeks        json.RawMessage `json:"net_greeks"`
	RiskCheck        json.RawMessage `json:"risk_check"`
}

func validShadowObservationSourceReport(kind string, report json.RawMessage) bool {
	if len(report) == 0 || len(report) > ShadowObservationMaxReportSize || !json.Valid(report) || !validUniqueJSONKeys(report) {
		return false
	}
	if kind == "m29_options_chain" {
		return validObservationM29(report)
	}
	if kind == "m30_scan_spreads" {
		return validObservationM30(report)
	}
	return false
}

func validObservationM29(report json.RawMessage) bool {
	root, ok := observationJSONObject(report, []string{"analysis", "input"}, []string{"analysis", "input"})
	if !ok || !isObjectJSON(root["input"]) {
		return false
	}
	analysisKeys := []string{"data_basis", "model", "as_of", "spot", "risk_free_rate", "dividend_yield", "max_quote_age", "expiration_time_convention", "options"}
	analysisRaw, ok := observationJSONObject(root["analysis"], analysisKeys, analysisKeys)
	if !ok || !isArrayJSON(analysisRaw["options"]) {
		return false
	}
	var rawOptions []json.RawMessage
	if err := json.Unmarshal(analysisRaw["options"], &rawOptions); err != nil {
		return false
	}
	optionKeys := []string{"symbol", "expiration", "type", "strike", "bid", "ask", "midpoint", "quote_at", "flags", "implied_volatility", "delta", "gamma", "vega", "theta", "rho"}
	for _, option := range rawOptions {
		if _, ok := observationJSONObject(option, optionKeys, optionKeys); !ok {
			return false
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(report))
	decoder.DisallowUnknownFields()
	var value observationM29Report
	if err := decoder.Decode(&value); err != nil || decoder.Decode(new(any)) != io.EOF {
		return false
	}
	analysis := value.Analysis
	maxAge, err := time.ParseDuration(analysis.MaxQuoteAge)
	if err != nil || maxAge < 0 || maxAge > 24*time.Hour || len(analysis.Options) > 2000 ||
		analysis.DataBasis != "caller_supplied_unverified" || analysis.Model != "European Black-Scholes; descriptive only" ||
		analysis.AsOf.IsZero() || !finiteObservation(analysis.Spot) || analysis.Spot < .01 || analysis.Spot > 1e6 ||
		!finiteObservation(analysis.Rate) || analysis.Rate < -1 || analysis.Rate > 1 || analysis.DividendYield != 0 ||
		analysis.ExpirationRule != "16:00 America/New_York on OCC expiration date" {
		return false
	}
	for _, option := range analysis.Options {
		if option.Symbol == "" || len(option.Symbol) > 21 || (option.Type != "call" && option.Type != "put") ||
			!finiteObservation(option.Strike) || option.Strike < .01 || option.Strike > 1e6 {
			return false
		}
	}
	var input struct {
		Snapshots      json.RawMessage `json:"snapshots"`
		NextPageToken  json.RawMessage `json:"next_page_token"`
	}
	if err := json.Unmarshal(value.Input, &input); err != nil || !isObjectJSON(input.Snapshots) || string(bytes.TrimSpace(input.NextPageToken)) != "null" {
		return false
	}
	return true
}

func validObservationM30(report json.RawMessage) bool {
	rootKeys := []string{"data_basis", "interpretation", "chain", "chain_report", "input", "structures"}
	root, ok := observationJSONObject(report, rootKeys, rootKeys)
	if !ok || !isArrayJSON(root["structures"]) {
		return false
	}
	basisKeys := []string{"data_basis", "as_of", "spot", "risk_free_rate", "dividend_yield", "premium_basis"}
	if _, ok := observationJSONObject(root["chain"], basisKeys, basisKeys); !ok {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(report))
	decoder.DisallowUnknownFields()
	var value observationM30Report
	if err := decoder.Decode(&value); err != nil || decoder.Decode(new(any)) != io.EOF {
		return false
	}
	if value.DataBasis != "caller_supplied_unverified" ||
		value.Interpretation != "explicit_hypothetical_structure_analysis; no candidate ranking or recommendation" ||
		!validObservationM29(value.ChainReport) || !validObservationDefinitions(value.Input) {
		return false
	}
	var chain observationM29Report
	if err := json.Unmarshal(value.ChainReport, &chain); err != nil {
		return false
	}
	if value.Chain.DataBasis != chain.Analysis.DataBasis || !value.Chain.AsOf.Equal(chain.Analysis.AsOf) ||
		value.Chain.Spot != chain.Analysis.Spot || value.Chain.RiskFreeRate != chain.Analysis.Rate ||
		value.Chain.DividendYield != chain.Analysis.DividendYield || value.Chain.PremiumBasis != "fresh_quote_quality_pass_midpoint" {
		return false
	}
	var input observationDefinitionInput
	if err := json.Unmarshal(value.Input, &input); err != nil || len(value.Structures) != len(input.Structures) || len(value.Structures) == 0 || len(value.Structures) > 50 {
		return false
	}
	for i, raw := range value.Structures {
		keys := []string{"id", "kind", "status", "reasons", "quote_coverage", "model_coverage", "legs", "expiration_payoff", "net_model_value", "net_greeks", "risk_check"}
		if _, ok := observationJSONObject(raw, keys, keys); !ok {
			return false
		}
		structureDecoder := json.NewDecoder(bytes.NewReader(raw))
		structureDecoder.DisallowUnknownFields()
		var structure observationM30Structure
		if err := structureDecoder.Decode(&structure); err != nil || structureDecoder.Decode(new(any)) != io.EOF ||
			structure.ID != input.Structures[i].ID || structure.Kind != input.Structures[i].Kind ||
			(structure.Status != "analyzed" && structure.Status != "partial" && structure.Status != "unavailable" && structure.Status != "invalid") {
			return false
		}
	}
	return true
}

func validObservationDefinitions(raw json.RawMessage) bool {
	root, ok := observationJSONObject(raw, []string{"structures"}, []string{"structures"})
	if !ok || !isArrayJSON(root["structures"]) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var value observationDefinitionInput
	if err := decoder.Decode(&value); err != nil || decoder.Decode(new(any)) != io.EOF || len(value.Structures) == 0 || len(value.Structures) > 50 {
		return false
	}
	seen := make(map[string]struct{}, len(value.Structures))
	legCount := 0
	for _, structure := range value.Structures {
		if structure.ID == "" || len(structure.ID) > 128 || strings.TrimSpace(structure.ID) != structure.ID {
			return false
		}
		expectedLegs := 2
		switch structure.Kind {
		case "vertical_spread", "straddle", "strangle":
		case "iron_condor":
			expectedLegs = 4
		default:
			return false
		}
		if len(structure.Legs) != expectedLegs {
			return false
		}
		if _, exists := seen[structure.ID]; exists {
			return false
		}
		seen[structure.ID] = struct{}{}
		legCount += len(structure.Legs)
		if legCount > 200 {
			return false
		}
		for _, leg := range structure.Legs {
			if leg.Symbol == "" || len(leg.Symbol) > 21 || leg.Quantity == 0 || leg.Quantity < -10_000 || leg.Quantity > 10_000 || leg.Multiplier < 1 || leg.Multiplier > 10_000 {
				return false
			}
		}
	}
	return true
}

func observationJSONObject(raw json.RawMessage, allowed, required []string) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, false
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = struct{}{}
	}
	for key := range object {
		if _, ok := allowedSet[key]; !ok {
			return nil, false
		}
	}
	for _, key := range required {
		if _, ok := object[key]; !ok {
			return nil, false
		}
	}
	return object, true
}

func isObjectJSON(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}

func isArrayJSON(raw json.RawMessage) bool {
	var array []json.RawMessage
	return json.Unmarshal(raw, &array) == nil && array != nil
}

func finiteObservation(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
