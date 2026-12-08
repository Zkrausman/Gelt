package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"
	"unicode/utf8"

	"gelt/pkg/shadow"
)

const (
	shadowCycleReportMaxBytes  = 16 << 20
	shadowCycleStatusMaxBytes  = 4 << 10
	shadowCycleReceiptMaxBytes = 8 << 10
)

const shadowCycleHelp = `Usage: gelt shadow-cycle --dry-run REPORT.json STATUS.json

Appends one immutable caller-supplied observation to the local shadow
observation journal. REPORT.json must be a validated M29 options-chain enrich
or M30 scan-spreads analytical report. STATUS.json must supply observed_at
(RFC3339), risk_status (within_limits, limit_exceeded, unavailable), and
circuit_breaker_status (clear, halted, unavailable). Identity is a deterministic
SHA-256 of normalized report JSON, supplied time, and supplied statuses.
Repeating the same observation is idempotent; changed content never overwrites
an existing ID. The command round-trips and verifies the journal before
reporting success.

Data is labeled caller_supplied_unverified. This records descriptions only; it
creates no trade, simulated fill, recommendation, market/account claim, risk
decision, or action. No provider, broker, configuration, credentials, network,
strategy automation, or order is accessed. Report input is limited to 16 MiB,
status input to 4 KiB, journal to 64 MiB and 4096 entries.
--help and -h show this text.
`

type shadowCycleStatusInput struct {
	ObservedAt           string `json:"observed_at"`
	RiskStatus           string `json:"risk_status"`
	CircuitBreakerStatus string `json:"circuit_breaker_status"`
}

type shadowCycleReceipt struct {
	DataBasis         string                   `json:"data_basis"`
	Interpretation    string                   `json:"interpretation"`
	RoundTripVerified bool                     `json:"round_trip_verified"`
	Observation       shadowCycleReceiptRecord `json:"observation"`
}

type shadowCycleReceiptRecord struct {
	ID                   string    `json:"id"`
	ObservedAt           time.Time `json:"observed_at"`
	SourceKind           string    `json:"source_kind"`
	SourceSHA256         string    `json:"source_sha256"`
	RiskStatus           string    `json:"risk_status"`
	CircuitBreakerStatus string    `json:"circuit_breaker_status"`
	AlreadyPresent       bool      `json:"already_present"`
}

func runShadowCycle(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "shadow-cycle: "+code)
		}
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if stdout == nil {
			return fail("output_error")
		}
		if n, err := io.WriteString(stdout, shadowCycleHelp); err != nil || n != len(shadowCycleHelp) {
			return fail("output_error")
		}
		return 0
	}
	if len(args) != 3 || args[0] != "--dry-run" || args[1] == "" || args[2] == "" || args[1] == args[2] {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	reportRaw, err := readShadowCycleInput(args[1], shadowCycleReportMaxBytes)
	if err != nil {
		return fail(err.Error())
	}
	statusRaw, err := readShadowCycleInput(args[2], shadowCycleStatusMaxBytes)
	if err != nil {
		return fail(err.Error())
	}
	sourceKind, observedAt, err := validateShadowCycleReport(reportRaw)
	if err != nil {
		return fail("invalid_report")
	}
	status, err := decodeShadowCycleStatus(statusRaw)
	if err != nil {
		return fail("invalid_status")
	}
	statusTime, err := time.Parse(time.RFC3339Nano, status.ObservedAt)
	if err != nil || statusTime.IsZero() || observedAt.IsZero() {
		return fail("invalid_observation_time")
	}
	statusTime = statusTime.UTC()
	canonicalReport := canonicalShadowCycleJSON(reportRaw)
	reportDigest := sha256.Sum256(canonicalReport)
	reportHash := hex.EncodeToString(reportDigest[:])
	id := shadow.ShadowObservationID(reportHash, statusTime, status.RiskStatus, status.CircuitBreakerStatus)
	observation := shadow.ShadowObservation{
		SchemaVersion: shadow.ShadowObservationSchemaVersion,
		ID:            id, ObservedAt: statusTime, SourceKind: sourceKind,
		SourceSHA256: reportHash, SourceReport: append(json.RawMessage(nil), reportRaw...),
		RiskStatus: status.RiskStatus, CircuitBreakerStatus: status.CircuitBreakerStatus,
		DataBasis: "caller_supplied_unverified",
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return fail("home_unavailable")
	}
	tradeJournal := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	store := shadow.NewStore(tradeJournal, "")
	created, err := store.AppendShadowObservation(observation)
	if err != nil {
		return fail("journal_unavailable")
	}
	entries, err := store.LoadShadowObservations()
	if err != nil {
		return fail("journal_roundtrip_unavailable")
	}
	var persisted *shadow.ShadowObservation
	for i := range entries {
		if entries[i].ID == id {
			persisted = &entries[i]
			break
		}
	}
	if persisted == nil || persisted.SourceSHA256 != reportHash || persisted.SourceKind != sourceKind ||
		!persisted.ObservedAt.Equal(statusTime) || persisted.RiskStatus != status.RiskStatus ||
		persisted.CircuitBreakerStatus != status.CircuitBreakerStatus || !jsonEquivalent(persisted.SourceReport, reportRaw) {
		return fail("journal_roundtrip_mismatch")
	}
	receipt := shadowCycleReceipt{
		DataBasis:         "caller_supplied_unverified",
		Interpretation:    "immutable_offline_observation; no trade, fill, recommendation, or decision",
		RoundTripVerified: true,
		Observation: shadowCycleReceiptRecord{
			ID: persisted.ID, ObservedAt: persisted.ObservedAt,
			SourceKind: persisted.SourceKind, SourceSHA256: persisted.SourceSHA256,
			RiskStatus: persisted.RiskStatus, CircuitBreakerStatus: persisted.CircuitBreakerStatus,
			AlreadyPresent: !created,
		},
	}
	body, err := json.Marshal(receipt)
	if err != nil || len(body)+1 > shadowCycleReceiptMaxBytes {
		return fail("receipt_error")
	}
	body = append(body, '\n')
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}

func readShadowCycleInput(path string, limit int) ([]byte, error) {
	f, err := openOfflineCSV(path)
	if err != nil {
		return nil, errors.New("input_file")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.New("input_file")
	}
	if len(data) > limit {
		return nil, errors.New("resource_limit")
	}
	return data, nil
}

func decodeShadowCycleStatus(data []byte) (shadowCycleStatusInput, error) {
	if len(data) == 0 || !utf8.Valid(data) {
		return shadowCycleStatusInput{}, fmt.Errorf("invalid status")
	}
	schema := &riskReportJSONSchema{objectFields: map[string]*riskReportJSONSchema{
		"observed_at": nil, "risk_status": nil, "circuit_breaker_status": nil,
	}}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if !consumeRiskReportJSONValue(decoder, schema) {
		return shadowCycleStatusInput{}, fmt.Errorf("invalid status")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return shadowCycleStatusInput{}, fmt.Errorf("invalid status")
	}
	decoder = json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var status shadowCycleStatusInput
	if err := decoder.Decode(&status); err != nil {
		return shadowCycleStatusInput{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return shadowCycleStatusInput{}, fmt.Errorf("invalid status")
	}
	if status.ObservedAt == "" ||
		(status.RiskStatus != "within_limits" && status.RiskStatus != "limit_exceeded" && status.RiskStatus != "unavailable") ||
		(status.CircuitBreakerStatus != "clear" && status.CircuitBreakerStatus != "halted" && status.CircuitBreakerStatus != "unavailable") {
		return shadowCycleStatusInput{}, fmt.Errorf("invalid status")
	}
	return status, nil
}

func validateShadowCycleReport(data []byte) (string, time.Time, error) {
	if !validChainEnrichJSON(data) {
		return "", time.Time{}, fmt.Errorf("duplicate or invalid JSON")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return "", time.Time{}, err
	}
	if len(root) == 2 && root["analysis"] != nil && root["input"] != nil {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var report chainEnrichReport
		if err := decoder.Decode(&report); err != nil || !validateM29ChainReport(scanSpreadChainReport(report)) {
			return "", time.Time{}, fmt.Errorf("invalid M29 report")
		}
		return "m29_options_chain", report.Analysis.AsOf, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var report scanSpreadReport
	if err := decoder.Decode(&report); err != nil || !validateM30ObservationReport(report) {
		return "", time.Time{}, fmt.Errorf("invalid M30 report")
	}
	var chain scanSpreadChainReport
	if err := json.Unmarshal(report.ChainReport, &chain); err != nil {
		return "", time.Time{}, fmt.Errorf("invalid M30 chain report")
	}
	return "m30_scan_spreads", chain.Analysis.AsOf, nil
}

func validateM30ObservationReport(report scanSpreadReport) bool {
	if report.DataBasis != "caller_supplied_unverified" ||
		report.Interpretation != "explicit_hypothetical_structure_analysis; no candidate ranking or recommendation" ||
		len(report.ChainReport) == 0 || len(report.Input) == 0 ||
		!validScanSpreadDefinitionsJSON(report.Input) {
		return false
	}
	chainDecoder := json.NewDecoder(bytes.NewReader(report.ChainReport))
	chainDecoder.DisallowUnknownFields()
	var chain scanSpreadChainReport
	if err := chainDecoder.Decode(&chain); err != nil || !validateM29ChainReport(chain) {
		return false
	}
	var definitions scanSpreadsInput
	definitionsDecoder := json.NewDecoder(bytes.NewReader(report.Input))
	definitionsDecoder.DisallowUnknownFields()
	if err := definitionsDecoder.Decode(&definitions); err != nil || !validScanSpreadDefinitions(definitions) {
		return false
	}
	expected, err := analyzeScanSpreads(chain, report.ChainReport, definitions, report.Input)
	return err == nil && reflect.DeepEqual(expected, report)
}

func jsonEquivalent(left, right []byte) bool {
	return bytes.Equal(canonicalShadowCycleJSON(left), canonicalShadowCycleJSON(right))
}

func canonicalShadowCycleJSON(raw []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return canonical
}
