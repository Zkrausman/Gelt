package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/pricing"
	"gelt/pkg/shadow"
)

const m33AsOf = "2026-12-07T15:00:00Z"

type m33Contract struct {
	symbol  string
	quoteAt string
	stale   bool
	lowVega bool
	strike  float64
	option  pricing.OptionType
	expiry  string
}

func TestM33MultiExpirySuppliedAnalyticsJournalRoundTrip(t *testing.T) {
	contracts := []m33Contract{
		{symbol: "MOCK261207C00095000", quoteAt: "2026-12-07T14:59:00Z", lowVega: true, strike: 95, option: pricing.Call, expiry: "2026-12-07"},
		{symbol: "MOCK261207P00100000", quoteAt: "2026-12-07T14:45:00Z", strike: 100, option: pricing.Put, expiry: "2026-12-07"},
		{symbol: "MOCK261207C00100000", quoteAt: "2026-12-07T14:59:00Z", strike: 100, option: pricing.Call, expiry: "2026-12-07"},
		{symbol: "MOCK270115C00100000", quoteAt: "2026-12-07T14:59:00Z", strike: 100, option: pricing.Call, expiry: "2027-01-15"},
		{symbol: "MOCK270115C00105000", quoteAt: "2026-12-07T14:59:00Z", strike: 105, option: pricing.Call, expiry: "2027-01-15"},
		{symbol: "MOCK270319C00100000", quoteAt: "2026-12-07T14:59:00Z", strike: 100, option: pricing.Call, expiry: "2027-03-19"},
		{symbol: "MOCK270319C00105000", quoteAt: "2026-12-07T14:59:00Z", strike: 105, option: pricing.Call, expiry: "2027-03-19"},
		{symbol: "MOCK270115P00095000", quoteAt: "2026-12-07T14:44:59.999999999Z", stale: true, strike: 95, option: pricing.Put, expiry: "2027-01-15"},
		{symbol: "MOCK270115P00100000", quoteAt: "2026-12-07T14:59:00Z", strike: 100, option: pricing.Put, expiry: "2027-01-15"},
	}
	chainRaw, expectedMidpoints := m33SyntheticChain(t, contracts)
	workDir := t.TempDir()
	chainPath := filepath.Join(workDir, "synthetic-chain.json")
	m33Write(t, chainPath, chainRaw)

	var enrichedOutput, diagnostic bytes.Buffer
	enrichArgs := []string{"--enrich", chainPath, "--spot", "100", "--rate", "0.03", "--as-of", m33AsOf, "--max-quote-age", "15m"}
	if code := runOptionsChain(enrichArgs, &enrichedOutput, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("M29 enrich code=%d stderr=%q", code, diagnostic.String())
	}
	var enriched chainEnrichReport
	if err := json.Unmarshal(enrichedOutput.Bytes(), &enriched); err != nil {
		t.Fatal(err)
	}
	if enriched.Analysis.DataBasis != "caller_supplied_unverified" || len(enriched.Analysis.Options) != len(contracts) || !m33JSONEqual(enriched.Input, chainRaw) {
		t.Fatalf("M29 provenance/options mismatch: basis=%q options=%d", enriched.Analysis.DataBasis, len(enriched.Analysis.Options))
	}
	rows := make(map[string]chainEnrichOption, len(enriched.Analysis.Options))
	expirations := make(map[string]struct{})
	for _, row := range enriched.Analysis.Options {
		rows[row.Symbol] = row
		expirations[row.Expiration] = struct{}{}
	}
	if len(expirations) != 3 {
		t.Fatalf("M29 expiration count=%d, want same-day plus Jan/Mar expirations", len(expirations))
	}
	for _, contract := range contracts {
		row := rows[contract.symbol]
		if row.Symbol == "" {
			t.Fatalf("M29 omitted %s", contract.symbol)
		}
		if contract.stale {
			if !hasAnyFlag(row.Flags, "stale_quote") || row.ImpliedVol != nil || row.Delta != nil {
				t.Fatalf("one-nanosecond stale quote acquired model data: %+v", row)
			}
			continue
		}
		if contract.lowVega {
			if !hasAnyFlag(row.Flags, "iv_unavailable") || row.ImpliedVol != nil || row.Delta != nil {
				t.Fatalf("low-vega near-expiry quote did not remain explicitly unavailable: %+v", row)
			}
			continue
		}
		if hasAnyFlag(row.Flags, "stale_quote") || row.ImpliedVol == nil || row.Delta == nil || row.Gamma == nil || row.Vega == nil || row.Theta == nil || row.Rho == nil {
			t.Fatalf("fresh %s quote did not receive full model data: %+v", contract.symbol, row)
		}
		if math.Abs(*row.ImpliedVol-.25) > 5e-4 {
			t.Fatalf("%s implied volatility %.12g, want 0.25 within solver tolerance", contract.symbol, *row.ImpliedVol)
		}
	}
	if rows["MOCK261207P00100000"].Midpoint == nil || *rows["MOCK261207P00100000"].Midpoint != expectedMidpoints["MOCK261207P00100000"] {
		t.Fatalf("quote at the exact 15-minute age boundary was not retained: %+v", rows["MOCK261207P00100000"])
	}

	definitions := scanSpreadsInput{Structures: []scanSpreadDefinition{
		m33Straddle("same-day", "MOCK261207C00100000", "MOCK261207P00100000"),
		m33Vertical("same-day-low-vega", "MOCK261207C00095000", "MOCK261207C00100000"),
		m33Vertical("january", "MOCK270115C00100000", "MOCK270115C00105000"),
		m33Vertical("march-after-dst", "MOCK270319C00100000", "MOCK270319C00105000"),
		m33Vertical("one-nanosecond-stale", "MOCK270115P00095000", "MOCK270115P00100000"),
	}}
	definitionsRaw, err := json.Marshal(definitions)
	if err != nil {
		t.Fatal(err)
	}
	enrichedPath := filepath.Join(workDir, "m29-enriched.json")
	definitionsPath := filepath.Join(workDir, "structures.json")
	m33Write(t, enrichedPath, enrichedOutput.Bytes())
	m33Write(t, definitionsPath, definitionsRaw)
	var spreadOutput bytes.Buffer
	if code := runScanSpreads([]string{enrichedPath, definitionsPath}, &spreadOutput, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("M30 scan code=%d stderr=%q", code, diagnostic.String())
	}
	var spread scanSpreadReport
	if err := json.Unmarshal(spreadOutput.Bytes(), &spread); err != nil {
		t.Fatal(err)
	}
	if spread.DataBasis != "caller_supplied_unverified" || len(spread.Structures) != len(definitions.Structures) || !m33JSONEqual(spread.ChainReport, enrichedOutput.Bytes()) || !m33JSONEqual(spread.Input, definitionsRaw) {
		t.Fatalf("M30 provenance/structure mismatch: basis=%q structures=%d", spread.DataBasis, len(spread.Structures))
	}
	for _, tc := range []struct {
		index int
		id    string
	}{{0, "same-day"}, {2, "january"}, {3, "march-after-dst"}} {
		result := spread.Structures[tc.index]
		if result.ID != tc.id || result.Status != "analyzed" || result.QuoteCoverage != (scanSpreadCoverage{Required: 2, Available: 2}) ||
			result.ModelCoverage != (scanSpreadCoverage{Required: 2, Available: 2}) || result.ExpirationPayoff == nil || result.RiskCheck == nil {
			t.Fatalf("M30 %s did not complete payoff/model/risk analysis: %+v", tc.id, result)
		}
		wantUnboundedProfit := tc.id == "same-day"
		if result.ExpirationPayoff.MaxProfitPnl.Unbounded != wantUnboundedProfit || result.ExpirationPayoff.MaxLossPnl.Unbounded {
			t.Fatalf("M30 %s payoff bounds do not preserve the expected finite/unbounded labels: %+v", tc.id, result.ExpirationPayoff)
		}
		for _, value := range []struct {
			value float64
			limit scanSpreadPayoffLimit
		}{{result.ExpirationPayoff.MaxProfitPnl.Value, result.ExpirationPayoff.MaxProfitPnl}, {result.ExpirationPayoff.MaxLossPnl.Value, result.ExpirationPayoff.MaxLossPnl}} {
			if !value.limit.Unbounded && (math.IsNaN(value.value) || math.IsInf(value.value, 0)) {
				t.Fatalf("M30 %s emitted nonfinite payoff value %v", tc.id, value.value)
			}
		}
		wantNetMark := 0.0
		for _, leg := range definitions.Structures[tc.index].Legs {
			wantNetMark += expectedMidpoints[leg.Symbol] * float64(leg.Quantity*leg.Multiplier)
		}
		metric := result.RiskCheck.Exposure.NetOptionMarketValueUSD
		if metric.Value == nil || metric.Coverage.RequiredCount != 2 || metric.Coverage.AvailableCount != 2 || math.Abs(*metric.Value-wantNetMark) > 1e-10*math.Max(1, math.Abs(wantNetMark)) {
			t.Fatalf("M30 %s net mark = %+v, want %.12g from signed midpoint marks", tc.id, metric, wantNetMark)
		}
	}
	lowVega := spread.Structures[1]
	if lowVega.ID != "same-day-low-vega" || lowVega.Status != "partial" || lowVega.QuoteCoverage != (scanSpreadCoverage{Required: 2, Available: 2}) ||
		lowVega.ModelCoverage != (scanSpreadCoverage{Required: 2, Available: 1}) || lowVega.ExpirationPayoff == nil || lowVega.NetModelValue != nil || lowVega.NetGreeks != nil || lowVega.RiskCheck == nil {
		t.Fatalf("M30 low-vega input did not retain payoff/mark risk while suppressing model values: %+v", lowVega)
	}
	lowVegaMetric := lowVega.RiskCheck.Exposure.NetOptionMarketValueUSD
	wantLowVegaMark := (expectedMidpoints["MOCK261207C00095000"] - expectedMidpoints["MOCK261207C00100000"]) * 100
	if lowVegaMetric.Value == nil || lowVegaMetric.Coverage.AvailableCount != 2 || math.Abs(*lowVegaMetric.Value-wantLowVegaMark) > 1e-10*math.Max(1, math.Abs(wantLowVegaMark)) {
		t.Fatalf("M30 low-vega quote failed to retain complete quote-mark coverage: %+v", lowVegaMetric)
	}
	stale := spread.Structures[4]
	if stale.Status != "unavailable" || stale.ExpirationPayoff != nil || stale.QuoteCoverage != (scanSpreadCoverage{Required: 2, Available: 1}) || stale.RiskCheck == nil {
		t.Fatalf("M30 stale structure was not kept unavailable: %+v", stale)
	}
	staleMetric := stale.RiskCheck.Exposure.NetOptionMarketValueUSD
	if staleMetric.Value != nil || staleMetric.Coverage.RequiredCount != 2 || staleMetric.Coverage.AvailableCount != 1 {
		t.Fatalf("M30 risk aggregation invented a net mark for incomplete quote coverage: %+v", staleMetric)
	}

	home := filepath.Join(workDir, "isolated-home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m30Path := filepath.Join(workDir, "m30-spreads.json")
	m33Write(t, m30Path, spreadOutput.Bytes())
	statusPath := filepath.Join(workDir, "supplied-status.json")
	statusRaw, err := json.Marshal(shadowCycleStatusInput{
		ObservedAt: "2026-12-08T20:00:00.000000001Z", RiskStatus: "unavailable", CircuitBreakerStatus: "unavailable",
	})
	if err != nil {
		t.Fatal(err)
	}
	m33Write(t, statusPath, statusRaw)
	var receiptOutput bytes.Buffer
	if code := runShadowCycle([]string{"--dry-run", m30Path, statusPath}, &receiptOutput, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("M31 journal append code=%d stderr=%q", code, diagnostic.String())
	}
	var receipt shadowCycleReceipt
	if err := json.Unmarshal(receiptOutput.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if !receipt.RoundTripVerified || receipt.DataBasis != "caller_supplied_unverified" || receipt.Observation.SourceKind != "m30_scan_spreads" ||
		receipt.Observation.RiskStatus != "unavailable" || receipt.Observation.CircuitBreakerStatus != "unavailable" || receipt.Observation.AlreadyPresent {
		t.Fatalf("M31 receipt changed caller-supplied provenance/status: %+v", receipt)
	}
	tradePath := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	store := shadow.NewStore(tradePath, "")
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || entries[0].ID != receipt.Observation.ID || entries[0].SourceKind != "m30_scan_spreads" ||
		entries[0].RiskStatus != "unavailable" || entries[0].CircuitBreakerStatus != "unavailable" || !m33JSONEqual(entries[0].SourceReport, spreadOutput.Bytes()) {
		t.Fatalf("M31 journal did not preserve the M30 report/status: entries=%+v err=%v", entries, err)
	}
	if _, err := os.Stat(tradePath); !os.IsNotExist(err) {
		t.Fatalf("offline observation created or modified trade journal: %v", err)
	}
	m33ExportOptionsDeskFixtures(t, enrichedOutput.Bytes(), spreadOutput.Bytes(), entries)
	receiptOutput.Reset()
	diagnostic.Reset()
	if code := runShadowCycle([]string{"--dry-run", m30Path, statusPath}, &receiptOutput, &diagnostic); code != 0 || diagnostic.Len() != 0 || !bytes.Contains(receiptOutput.Bytes(), []byte(`"already_present":true`)) {
		t.Fatalf("M31 identical observation replay was not idempotent: code=%d receipt=%q stderr=%q", code, receiptOutput.String(), diagnostic.String())
	}
}

func m33ExportOptionsDeskFixtures(t *testing.T, m29, m30 []byte, entries []shadow.ShadowObservation) {
	t.Helper()
	dir := os.Getenv("GELT_OPTIONS_DESK_FIXTURE_DIR")
	if dir == "" {
		return
	}
	destination, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	allowed := []string{os.TempDir()}
	if runnerTemp := os.Getenv("RUNNER_TEMP"); runnerTemp != "" {
		allowed = append(allowed, runnerTemp)
	}
	insideTemp := false
	for _, root := range allowed {
		absoluteRoot, rootErr := filepath.EvalSymlinks(root)
		if rootErr != nil {
			continue
		}
		if filepath.Dir(destination) == absoluteRoot && strings.HasPrefix(filepath.Base(destination), "gelt-options-desk-") {
			insideTemp = true
			break
		}
	}
	if !insideTemp {
		t.Fatalf("browser fixture output must be a dedicated directory below the system temp root: %q", destination)
	}
	//nolint:gosec // G703: an exclusive directory directly under a canonical temp root; no pre-existing path is followed.
	if err := os.Mkdir(destination, 0700); err != nil {
		t.Fatal(err)
	}
	m31, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// The directory is an exclusive, mode-0700 child of a canonical temp root;
	// names are fixed, so these are confined test fixture outputs.
	//nolint:gosec // G703: directory is exclusively created under a canonical temp root; filenames are constants.
	m33Write(t, filepath.Join(destination, "m29-enriched.json"), m29)
	//nolint:gosec // G703: directory is exclusively created under a canonical temp root; filenames are constants.
	m33Write(t, filepath.Join(destination, "m30-spreads.json"), m30)
	//nolint:gosec // G703: directory is exclusively created under a canonical temp root; filenames are constants.
	m33Write(t, filepath.Join(destination, "m31-observations.json"), m31)
}

func m33SyntheticChain(t *testing.T, contracts []m33Contract) ([]byte, map[string]float64) {
	t.Helper()
	asOf, err := time.Parse(time.RFC3339Nano, m33AsOf)
	if err != nil {
		t.Fatal(err)
	}
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	snapshots := make(map[string]any, len(contracts))
	midpoints := make(map[string]float64, len(contracts))
	for _, contract := range contracts {
		expiration, err := time.ParseInLocation("2006-01-02 15:04:05", contract.expiry+" 16:00:00", zone)
		if err != nil {
			t.Fatal(err)
		}
		years := expiration.Sub(asOf).Hours() / (24 * 365)
		model, err := pricing.Calculate(pricing.Inputs{
			Option: contract.option, Spot: 100, Strike: contract.strike, Years: years, Rate: .03, Volatility: .25,
		})
		if err != nil {
			t.Fatalf("synthetic %s model: %v", contract.symbol, err)
		}
		bid, ask := model.Price*.99, model.Price*1.01
		if bid <= 0 {
			bid, ask = model.Price/2, model.Price*1.5
		}
		mid := bid + (ask-bid)/2
		midpoints[contract.symbol] = mid
		quoteAt := contract.quoteAt
		if contract.stale {
			quoteAt = "2026-12-07T14:44:59.999999999Z"
		}
		snapshots[contract.symbol] = map[string]any{
			"latestQuote": map[string]any{"bp": bid, "ap": ask, "bs": 1, "as": 1, "t": quoteAt},
		}
	}
	raw, err := json.Marshal(map[string]any{
		"source": "m33-synthetic-multi-expiry", "metadata": map[string]string{"purpose": "offline-regression"},
		"snapshots": snapshots, "next_page_token": nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw, midpoints
}

func m33Vertical(id, longSymbol, shortSymbol string) scanSpreadDefinition {
	return scanSpreadDefinition{ID: id, Kind: pricing.VerticalSpread, Legs: []scanSpreadLeg{
		{Symbol: longSymbol, Quantity: 1, Multiplier: 100},
		{Symbol: shortSymbol, Quantity: -1, Multiplier: 100},
	}}
}

func m33Straddle(id, callSymbol, putSymbol string) scanSpreadDefinition {
	return scanSpreadDefinition{ID: id, Kind: pricing.Straddle, Legs: []scanSpreadLeg{
		{Symbol: callSymbol, Quantity: 1, Multiplier: 100},
		{Symbol: putSymbol, Quantity: 1, Multiplier: 100},
	}}
}

func m33Write(t *testing.T, path string, data []byte) {
	t.Helper()
	//nolint:gosec // G703: callers use fresh test temp paths or the validated exclusive M33 fixture directory.
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func m33JSONEqual(left, right []byte) bool {
	var leftValue, rightValue any
	if json.Unmarshal(left, &leftValue) != nil || json.Unmarshal(right, &rightValue) != nil {
		return false
	}
	return equalJSON(leftValue, rightValue)
}
