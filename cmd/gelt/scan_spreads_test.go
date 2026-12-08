package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gelt/pkg/pricing"
)

const scanSpreadAsOf = "2026-12-07T15:00:00Z"

type scanSpreadFixtureContract struct {
	typeName string
	strike   float64
}

var scanSpreadFixtureContracts = map[string]scanSpreadFixtureContract{
	"MOCK270115C00100000": {typeName: "call", strike: 100},
	"MOCK270115C00095000": {typeName: "call", strike: 95},
	"MOCK270115C00102000": {typeName: "call", strike: 102},
	"MOCK270115C00105000": {typeName: "call", strike: 105},
	"MOCK270115P00095000": {typeName: "put", strike: 95},
	"MOCK270115P00098000": {typeName: "put", strike: 98},
	"MOCK270115P00100000": {typeName: "put", strike: 100},
}

func scanSpreadChainFixture(t *testing.T, crossedSymbol string, lowMidSymbol string) []byte {
	t.Helper()
	asOf, _ := time.Parse(time.RFC3339Nano, scanSpreadAsOf)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	expiration := time.Date(2027, time.January, 15, 16, 0, 0, 0, zone)
	years := expiration.Sub(asOf).Hours() / (24 * 365)
	snapshots := map[string]any{}
	for symbol, contract := range scanSpreadFixtureContracts {
		mid := 0.0
		if symbol == lowMidSymbol {
			mid = 0.1
		} else {
			model, err := pricing.Calculate(pricing.Inputs{
				Option: pricing.OptionType(contract.typeName), Spot: 100, Strike: contract.strike,
				Years: years, Rate: .03, Volatility: .25,
			})
			if err != nil {
				t.Fatal(err)
			}
			mid = model.Price
		}
		bid, ask := mid-.1, mid+.1
		if bid <= 0 {
			bid = mid / 2
			ask = mid + (mid - bid)
		}
		if symbol == crossedSymbol {
			bid, ask = ask, bid
		}
		snapshots[symbol] = map[string]any{"latestQuote": map[string]any{
			"bp": bid, "ap": ask, "bs": 5, "as": 5, "t": "2026-12-07T14:59:00Z",
		}}
	}
	page, err := json.Marshal(map[string]any{"source": "synthetic-chain-fixture", "snapshots": snapshots, "next_page_token": nil})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func makeScanSpreadM29Report(t *testing.T, page []byte) []byte {
	t.Helper()
	selection, err := parseChainEnrichArgs([]string{"chain.json", "--spot=100", "--rate=0.03", "--as-of=" + scanSpreadAsOf})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := enrichOptionChain(page, selection)
	if err != nil {
		t.Fatal(err)
	}
	asOf, _ := time.Parse(time.RFC3339Nano, selection.asOf)
	encoded, err := json.Marshal(chainEnrichReport{Input: page, Analysis: chainEnrichAnalysis{
		DataBasis: "caller_supplied_unverified", Model: "European Black-Scholes; descriptive only",
		AsOf: asOf, Spot: selection.spot, Rate: selection.rate, DividendYield: 0,
		MaxQuoteAge: selection.maxAge.String(), ExpirationRule: "16:00 America/New_York on OCC expiration date", Options: rows,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func scanSpreadDefinitions() scanSpreadsInput {
	return scanSpreadsInput{Structures: []scanSpreadDefinition{
		{ID: "vertical", Kind: pricing.VerticalSpread, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115C00105000", Quantity: -1, Multiplier: 100},
		}},
		{ID: "condor", Kind: pricing.IronCondor, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115P00095000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115P00098000", Quantity: -1, Multiplier: 100},
			{Symbol: "MOCK270115C00102000", Quantity: -1, Multiplier: 100},
			{Symbol: "MOCK270115C00105000", Quantity: 1, Multiplier: 100},
		}},
		{ID: "straddle", Kind: pricing.Straddle, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115P00100000", Quantity: 1, Multiplier: 100},
		}},
		{ID: "strangle", Kind: pricing.Strangle, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115P00095000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115C00105000", Quantity: 1, Multiplier: 100},
		}},
	}}
}

func TestScanSpreadsCLIAnalyzesExplicitStructureKindsAndPreservesInputs(t *testing.T) {
	chainRaw := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	definitionRaw, err := json.Marshal(scanSpreadDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	chainPath, inputPath := filepath.Join(dir, "enriched.json"), filepath.Join(dir, "structures.json")
	if err := os.WriteFile(chainPath, chainRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inputPath, definitionRaw, 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := runScanSpreads([]string{chainPath, inputPath}, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	var report scanSpreadReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.DataBasis != "caller_supplied_unverified" || len(report.Structures) != 4 ||
		report.Chain.PremiumBasis != "fresh_quote_quality_pass_midpoint" ||
		report.Interpretation == "" || !bytes.Contains(report.ChainReport, []byte("synthetic-chain-fixture")) {
		t.Fatalf("incomplete report: %s", out.String())
	}
	for i, result := range report.Structures {
		if result.ID != scanSpreadDefinitions().Structures[i].ID || result.Status != "analyzed" || result.ExpirationPayoff == nil || result.NetModelValue == nil || result.NetGreeks == nil || result.RiskCheck == nil {
			t.Fatalf("structure %d missing analytics: %+v", i, result)
		}
		if result.QuoteCoverage.Available != result.QuoteCoverage.Required || result.ModelCoverage.Available != result.ModelCoverage.Required ||
			result.RiskCheck.DataBasis != "caller_supplied_unverified" || result.RiskCheck.NetGreeks.Delta.Value == nil {
			t.Fatalf("structure coverage/risk report is incomplete: %+v", result)
		}
		if !result.ExpirationPayoff.MaxLossPnl.Unbounded && result.ExpirationPayoff.MaxLossPnl.Value > 0 {
			t.Fatalf("signed max-loss P&L unexpectedly positive: %+v", result.ExpirationPayoff.MaxLossPnl)
		}
	}
	var retained, original any
	if err := json.Unmarshal(report.ChainReport, &retained); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(chainRaw, &original); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(retained, original) {
		t.Fatal("M29 source report changed in output")
	}
	if !bytes.Contains(report.Input, []byte(`"structures"`)) {
		t.Fatal("hypothetical structure declarations were not retained")
	}
}

func TestScanSpreadsExposesUnavailableQuoteAndModelCoverage(t *testing.T) {
	defs := scanSpreadsInput{Structures: []scanSpreadDefinition{
		{ID: "crossed", Kind: pricing.VerticalSpread, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115C00105000", Quantity: -1, Multiplier: 100},
		}},
	}}
	reportBytes := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "MOCK270115C00100000", ""))
	var source scanSpreadChainReport
	if err := json.Unmarshal(reportBytes, &source); err != nil {
		t.Fatal(err)
	}
	defsBytes, _ := json.Marshal(defs)
	result, err := analyzeScanSpreads(source, reportBytes, defs, defsBytes)
	if err != nil {
		t.Fatal(err)
	}
	spread := result.Structures[0]
	if spread.Status != "unavailable" || spread.ExpirationPayoff != nil || spread.QuoteCoverage.Available != 1 ||
		!containsString(spread.Legs[0].Flags, "crossed_market") || spread.RiskCheck == nil || spread.RiskCheck.NetGreeks.Delta.Value != nil {
		t.Fatalf("crossed quote did not fail closed with coverage: %+v", spread)
	}

	defs.Structures[0].Legs[0].Symbol = "MOCK270115C00095000"
	reportBytes = makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", "MOCK270115C00095000"))
	if err := json.Unmarshal(reportBytes, &source); err != nil {
		t.Fatal(err)
	}
	defsBytes, _ = json.Marshal(defs)
	result, err = analyzeScanSpreads(source, reportBytes, defs, defsBytes)
	if err != nil {
		t.Fatal(err)
	}
	spread = result.Structures[0]
	if spread.Status != "partial" || spread.ExpirationPayoff == nil || spread.NetModelValue != nil || spread.NetGreeks != nil ||
		spread.QuoteCoverage.Available != 2 || spread.ModelCoverage.Available != 1 || !containsString(spread.Reasons, "model_coverage_incomplete") {
		t.Fatalf("unavailable IV did not preserve payoff while exposing model gap: %+v", spread)
	}
}

func TestScanSpreadsRejectsUnrecognizedQuoteFlags(t *testing.T) {
	chainRaw := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	var chain scanSpreadChainReport
	if err := json.Unmarshal(chainRaw, &chain); err != nil {
		t.Fatal(err)
	}
	definition := scanSpreadDefinitions().Structures[0]
	quotes := make(map[string]chainEnrichOption, len(chain.Analysis.Options))
	for _, option := range chain.Analysis.Options {
		if option.Symbol == definition.Legs[0].Symbol {
			option.Flags = append(option.Flags, "future_quote_quality_failure")
		}
		quotes[option.Symbol] = option
	}
	result := analyzeOneScanSpread(chain.Analysis, definition, quotes)
	if result.Status != "unavailable" || result.ExpirationPayoff != nil || result.QuoteCoverage.Available != 1 ||
		!containsString(result.Legs[0].Reasons, "unrecognized_quote_flag") || !containsString(result.Reasons, "unrecognized_quote_flag") {
		t.Fatalf("unknown quote flag did not fail closed: %+v", result)
	}
}

func TestScanSpreadsInvalidDefinitionsAndM29Tampering(t *testing.T) {
	chainRaw := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	var chain scanSpreadChainReport
	if err := json.Unmarshal(chainRaw, &chain); err != nil {
		t.Fatal(err)
	}
	invalid := scanSpreadsInput{Structures: []scanSpreadDefinition{
		{ID: "wrong-shape", Kind: pricing.VerticalSpread, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115P00100000", Quantity: 1, Multiplier: 100},
		}},
		{ID: "missing-symbol", Kind: pricing.Straddle, Legs: []scanSpreadLeg{
			{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100},
			{Symbol: "MOCK270115P00100000", Quantity: 1, Multiplier: 100},
		}},
	}}
	invalid.Structures[1].Legs[1].Symbol = "MOCK270115P00099000"
	encoded, _ := json.Marshal(invalid)
	result, err := analyzeScanSpreads(chain, chainRaw, invalid, encoded)
	if err != nil {
		t.Fatal(err)
	}
	if result.Structures[0].Status != "invalid" || !containsString(result.Structures[0].Reasons, "invalid_structure_shape_or_terms") ||
		result.Structures[0].RiskCheck != nil || !containsString(result.Structures[0].Reasons, "risk_analysis_unavailable_invalid_structure") {
		t.Fatalf("shape error not exposed: %+v", result.Structures[0])
	}
	if result.Structures[1].Status != "unavailable" || !containsString(result.Structures[1].Reasons, "symbol_not_in_chain") || result.Structures[1].RiskCheck == nil ||
		result.Structures[1].RiskCheck.Exposure.NetOptionMarketValueUSD.Value != nil {
		t.Fatalf("missing contract not explicit in risk coverage: %+v", result.Structures[1])
	}
	chain.Analysis.Options[0].Flags = append(chain.Analysis.Options[0].Flags, "stale_quote")
	if validateM29ChainReport(chain) {
		t.Fatal("tampered M29 quality status accepted")
	}
}

func TestScanSpreadsInputValidationPathsHelpAndBounds(t *testing.T) {
	for _, raw := range []string{
		`{"structures":[],"structures":[]}`,
		`{"structures":[],"unknown":true}`,
		`{"structures":[{"id":"x","kind":"straddle","legs":[{"symbol":"A","quantity":1,"multiplier":1,"Symbol":"B"}]}]}`,
		`{"structures":[]} {}`,
	} {
		if validScanSpreadDefinitionsJSON([]byte(raw)) {
			t.Fatalf("accepted malformed definitions: %s", raw)
		}
	}
	for _, args := range [][]string{nil, {"one.json"}, {"a", "a"}, {"--bad", "input"}} {
		if _, _, ok := parseScanSpreadsPaths(args); ok {
			t.Fatalf("accepted paths %q", args)
		}
	}
	if a, b, ok := parseScanSpreadsPaths([]string{"--", "-chain.json", "-structures.json"}); !ok || a != "-chain.json" || b != "-structures.json" {
		t.Fatal("explicit dash-prefixed paths rejected")
	}
	var help, diagnostic bytes.Buffer
	if code := runScanSpreads([]string{"--help"}, &help, &diagnostic); code != 0 || diagnostic.Len() != 0 || !bytes.Contains(help.Bytes(), []byte("no candidates are selected")) {
		t.Fatal("scan-spreads help missing scope disclosure")
	}
	if handled, code := runOfflineHelp([]string{"help", "scan-spreads"}, &help, &diagnostic); !handled || code != 0 {
		t.Fatal("offline help dispatch failed")
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func FuzzScanSpreadDefinitionsJSON(f *testing.F) {
	f.Add(`{"structures":[{"id":"vertical","kind":"vertical_spread","legs":[{"symbol":"MOCK270115C00100000","quantity":1,"multiplier":100},{"symbol":"MOCK270115C00105000","quantity":-1,"multiplier":100}]}]}`)
	f.Add(`{"structures":[],"structures":[]}`)
	f.Add(`[]`)
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > scanSpreadsDefinitionsMaxSize || !validScanSpreadDefinitionsJSON([]byte(input)) {
			return
		}
		var parsed scanSpreadsInput
		decoder := json.NewDecoder(bytes.NewBufferString(input))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&parsed); err == nil {
			_ = validScanSpreadDefinitions(parsed)
		}
	})
}
