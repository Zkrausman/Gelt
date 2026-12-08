package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/shadow"
)

func makeShadowCycleM30Report(t *testing.T) []byte {
	t.Helper()
	chainRaw := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	var chain scanSpreadChainReport
	if err := json.Unmarshal(chainRaw, &chain); err != nil {
		t.Fatal(err)
	}
	definitions := scanSpreadsInput{Structures: []scanSpreadDefinition{scanSpreadDefinitions().Structures[0]}}
	inputRaw, err := json.Marshal(definitions)
	if err != nil {
		t.Fatal(err)
	}
	report, err := analyzeScanSpreads(chain, chainRaw, definitions, inputRaw)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func makeShadowCycleM30InvalidLegReport(t *testing.T) []byte {
	t.Helper()
	chainRaw := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	var chain scanSpreadChainReport
	if err := json.Unmarshal(chainRaw, &chain); err != nil {
		t.Fatal(err)
	}
	definitions := scanSpreadsInput{Structures: []scanSpreadDefinition{scanSpreadDefinitions().Structures[0]}}
	definitions.Structures[0].Legs[0].Quantity = 0
	inputRaw, err := json.Marshal(definitions)
	if err != nil {
		t.Fatal(err)
	}
	report, err := analyzeScanSpreads(chain, chainRaw, definitions, inputRaw)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Structures) != 1 || report.Structures[0].Status != "invalid" {
		t.Fatalf("fixture should describe an invalid structure: %+v", report.Structures)
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func writeShadowCycleInputs(t *testing.T, dir string, report []byte, riskStatus, breakerStatus, observedAt string) (string, string) {
	t.Helper()
	reportPath := filepath.Join(dir, "analysis.json")
	statusPath := filepath.Join(dir, "status.json")
	status, err := json.Marshal(shadowCycleStatusInput{ObservedAt: observedAt, RiskStatus: riskStatus, CircuitBreakerStatus: breakerStatus})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportPath, report, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statusPath, status, 0600); err != nil {
		t.Fatal(err)
	}
	return reportPath, statusPath
}

func TestShadowCycleDryRunM29JournalRoundTripAndReadOnlyIntegration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	report := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	reportPath, statusPath := writeShadowCycleInputs(t, t.TempDir(), report, "within_limits", "clear", "2026-12-08T15:00:00-05:00")
	var out, diagnostic bytes.Buffer
	args := []string{"--dry-run", reportPath, statusPath}
	if code := runShadowCycle(args, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	var receipt shadowCycleReceipt
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.DataBasis != "caller_supplied_unverified" || !receipt.RoundTripVerified || receipt.Observation.SourceKind != "m29_options_chain" ||
		receipt.Observation.RiskStatus != "within_limits" || receipt.Observation.CircuitBreakerStatus != "clear" ||
		receipt.Observation.ObservedAt.Location() != time.UTC || receipt.Observation.AlreadyPresent {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || entries[0].ID != receipt.Observation.ID {
		t.Fatalf("observation entries=%+v err=%v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gelt", "journals", "shadow_journal.json")); !os.IsNotExist(err) {
		t.Fatalf("analytical observation created or changed trade journal: %v", err)
	}
	out.Reset()
	if code := runShadowCycle(args, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 || !strings.Contains(out.String(), `"already_present":true`) {
		t.Fatalf("idempotent replay code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
	}

	var statusOut, statusErr bytes.Buffer
	if code := runShadowStatus(nil, &statusOut, &statusErr); code != 0 || statusErr.Len() != 0 ||
		!strings.Contains(statusOut.String(), "Recorded entries: 0 (open=0 closed=0)") ||
		!strings.Contains(statusOut.String(), "Supplied analytical observations (not trades): 1 (risk within_limits=1") {
		t.Fatalf("status did not report separated observation: code=%d out=%q stderr=%q", code, statusOut.String(), statusErr.String())
	}
	statusOut.Reset()
	if code := runShadowStatus([]string{"--json"}, &statusOut, &statusErr); code != 0 || statusErr.Len() != 0 ||
		!strings.Contains(statusOut.String(), `"analytical_observation_count":1`) || !strings.Contains(statusOut.String(), `"supplied_circuit_breaker_clear_count":1`) {
		t.Fatalf("JSON status omitted observation summary: code=%d out=%q stderr=%q", code, statusOut.String(), statusErr.String())
	}
	tradePath := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	if err := os.WriteFile(tradePath, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	var metricsOut, metricsErr bytes.Buffer
	if code := runShadowMetrics([]string{tradePath}, &metricsOut, &metricsErr); code != 0 || metricsErr.Len() != 0 ||
		!strings.Contains(metricsOut.String(), "Supplied analytical observations (not trade metrics): 1") ||
		!strings.Contains(metricsOut.String(), "Recorded entries: 0") || !strings.Contains(metricsOut.String(), "row sum (USD): N/A") {
		t.Fatalf("metrics did not keep records separate: code=%d out=%q stderr=%q", code, metricsOut.String(), metricsErr.String())
	}
}

func TestShadowCycleDryRunAcceptsValidatedM30AndRejectsBadInputsWithoutJournal(t *testing.T) {
	for _, tc := range []struct {
		name        string
		report      []byte
		status      string
		wantKind    string
		wantFailure string
	}{
		{"M30", makeShadowCycleM30Report(t), `{"observed_at":"2026-12-08T20:00:00Z","risk_status":"limit_exceeded","circuit_breaker_status":"halted"}`, "m30_scan_spreads", ""},
		{"M29 tamper", []byte(`{"analysis":{},"input":{}}`), `{"observed_at":"2026-12-08T20:00:00Z","risk_status":"within_limits","circuit_breaker_status":"clear"}`, "", "invalid_report"},
		{"status missing", makeShadowCycleM30Report(t), `{"observed_at":"2026-12-08T20:00:00Z","risk_status":"within_limits"}`, "", "invalid_status"},
		{"status duplicate", makeShadowCycleM30Report(t), `{"observed_at":"2026-12-08T20:00:00Z","risk_status":"within_limits","risk_status":"limit_exceeded","circuit_breaker_status":"clear"}`, "", "invalid_status"},
		{"status invalid", makeShadowCycleM30Report(t), `{"observed_at":"2026-12-08T20:00:00Z","risk_status":"safe","circuit_breaker_status":"clear"}`, "", "invalid_status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			dir := t.TempDir()
			reportPath := filepath.Join(dir, "report.json")
			statusPath := filepath.Join(dir, "status.json")
			if err := os.WriteFile(reportPath, tc.report, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(statusPath, []byte(tc.status), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostic bytes.Buffer
			code := runShadowCycle([]string{"--dry-run", reportPath, statusPath}, &out, &diagnostic)
			journalPath := shadow.ShadowObservationJournalPath(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"))
			if tc.wantFailure != "" {
				if code != 1 || out.Len() != 0 || diagnostic.String() != "shadow-cycle: "+tc.wantFailure+"\n" {
					t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), diagnostic.String())
				}
				if _, err := os.Stat(journalPath); !os.IsNotExist(err) {
					t.Fatalf("invalid inputs created journal: %v", err)
				}
				return
			}
			var receipt shadowCycleReceipt
			if code != 0 || diagnostic.Len() != 0 || json.Unmarshal(out.Bytes(), &receipt) != nil || receipt.Observation.SourceKind != tc.wantKind {
				t.Fatalf("code=%d receipt=%+v out=%q stderr=%q", code, receipt, out.String(), diagnostic.String())
			}
		})
	}
}

func TestShadowCyclePreservesValidatedM30InvalidStructure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	reportPath, statusPath := writeShadowCycleInputs(t, t.TempDir(), makeShadowCycleM30InvalidLegReport(t),
		"unavailable", "unavailable", "2026-12-08T20:00:00Z")
	var out, diagnostic bytes.Buffer
	if code := runShadowCycle([]string{"--dry-run", reportPath, statusPath}, &out, &diagnostic); code != 0 {
		t.Fatalf("validated invalid-structure report was not preserved: code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || entries[0].SourceKind != "m30_scan_spreads" {
		t.Fatalf("validated invalid-structure observation missing: entries=%d err=%v", len(entries), err)
	}
}

func TestShadowCycleRejectsSchemaValidButCounterfeitAnalyticalResults(t *testing.T) {
	validM29 := makeScanSpreadM29Report(t, scanSpreadChainFixture(t, "", ""))
	var m29 map[string]any
	if err := json.Unmarshal(validM29, &m29); err != nil {
		t.Fatal(err)
	}
	analysis := m29["analysis"].(map[string]any)
	options := analysis["options"].([]any)
	if len(options) == 0 {
		t.Fatal("fixture has no option to tamper")
	}
	options[0].(map[string]any)["delta"] = 0.123456
	for _, tc := range []struct {
		name   string
		report []byte
	}{
		{"M29 fabricated Greek", mustShadowCycleJSON(t, m29)},
		{"M30 fabricated payoff", func() []byte {
			var report map[string]any
			if err := json.Unmarshal(makeShadowCycleM30Report(t), &report); err != nil {
				t.Fatal(err)
			}
			structures := report["structures"].([]any)
			payoff := structures[0].(map[string]any)["expiration_payoff"].(map[string]any)
			payoff["max_profit_pnl"].(map[string]any)["value"] = 123456.0
			return mustShadowCycleJSON(t, report)
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			reportPath, statusPath := writeShadowCycleInputs(t, t.TempDir(), tc.report,
				"within_limits", "clear", "2026-12-08T20:00:00Z")
			var out, diagnostic bytes.Buffer
			if code := runShadowCycle([]string{"--dry-run", reportPath, statusPath}, &out, &diagnostic); code == 0 ||
				!strings.Contains(diagnostic.String(), "invalid_report") {
				t.Fatalf("counterfeit report accepted: code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
			store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
			if entries, err := store.LoadShadowObservations(); err != nil || len(entries) != 0 {
				t.Fatalf("counterfeit analysis mutated journal: entries=%d err=%v", len(entries), err)
			}
		})
	}
}

func mustShadowCycleJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestShadowCycleHelpAndArgumentValidation(t *testing.T) {
	for _, args := range [][]string{nil, {"--dry-run"}, {"--daemon", "a", "b"}, {"--dry-run", "a", "a"}} {
		var out, diagnostic bytes.Buffer
		if code := runShadowCycle(args, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.Len() == 0 {
			t.Fatalf("args=%q code=%d out=%q stderr=%q", args, code, out.String(), diagnostic.String())
		}
	}
	for _, args := range [][]string{{"help", "shadow-cycle"}, {"shadow-cycle", "--help"}, {"shadow-cycle", "-h"}} {
		var out, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diagnostic); !handled || code != 0 || out.String() != shadowCycleHelp || diagnostic.Len() != 0 {
			t.Fatalf("bad help %q: handled=%t code=%d out=%q err=%q", args, handled, code, out.String(), diagnostic.String())
		}
	}
	if !strings.Contains(globalHelp(Version), "shadow-cycle") {
		t.Fatal("shadow-cycle missing from global help")
	}
}

func FuzzDecodeShadowCycleStatus(f *testing.F) {
	f.Add(`{"observed_at":"2026-12-08T20:00:00Z","risk_status":"within_limits","circuit_breaker_status":"clear"}`)
	f.Add(`{"observed_at":"x","risk_status":"x","circuit_breaker_status":"x"}`)
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > shadowCycleStatusMaxBytes {
			return
		}
		status, err := decodeShadowCycleStatus([]byte(input))
		if err == nil && (status.ObservedAt == "" || status.RiskStatus == "" || status.CircuitBreakerStatus == "") {
			t.Fatal("accepted incomplete status")
		}
	})
}
