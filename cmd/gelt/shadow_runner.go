package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

const shadowRunnerStateMaxBytes = 16 << 10

const shadowRunnerHelp = `Usage: gelt shadow-runner [--dry-run] --spot PRICE --rate RATE --as-of RFC3339 CHAIN.json STRUCTURES.json RISK-STATE.json
       gelt shadow-runner --paper --confirm-paper --structure ID --quantity N --limit-price PRICE --spot PRICE --rate RATE --as-of RFC3339 CHAIN.json STRUCTURES.json RISK-STATE.json
       gelt shadow-runner --paper --confirm-paper --initialize-paper-state RISK-STATE.json
       gelt shadow-runner --paper --confirm-paper --kill-switch
       gelt shadow-runner --paper --confirm-paper --clear-kill-switch
       gelt shadow-runner --paper --confirm-paper --reset-paper-breaker

Runs supplied option quotes through the existing M29 enrichment and M30
structure checks, evaluates risk limits and breakers, and appends one immutable
observation. Default mode is dry-run and never reads credentials or submits an
order. Explicit paper mode requires both --paper and --confirm-paper, selects
one structure and a caller-supplied day-limit price. It submits a broker order
only after all gates pass and requires an initialized fresh paper-runner
control state, no open paper orders, and an empty Alpaca paper positions list.
Existing orders and account positions block new orders because M18 does not
estimate their combined exposure. The runner rereads account, positions, and
open orders immediately before submission and rechecks quote, risk, and
control-state age. Gelt paper-order lifecycle commands share the same local
paper-runner lock. Initialization reads the paper account and writes the initial
baseline without submitting an order. Paper mode requires the exact Alpaca
paper URL and private APCA credentials in the process environment. Risk state
must be fresh and healthy; stale/crossed quotes, breached limits, a breaker,
lockout, existing positions, or unresolved reconciliation blocks order
submission. Kill switch first latches a durable halt, then cancels and
reconciles all listed open option orders. Input limits: 4 MiB chain, 1 MiB
structures, 16 KiB risk state. gelt paper-order provides explicit reconcile,
status, and cancel operations.
--help and -h show this text.
`

type shadowRunnerSelection struct {
	mode                 string
	confirmPaper         bool
	initializePaperState bool
	killSwitch           bool
	clearKillSwitch      bool
	resetPaperBreaker    bool
	structureID          string
	quantity             int64
	limitPrice           float64
	spot, rate           float64
	asOf                 time.Time
	paths                [3]string
}

type shadowRunnerRiskStateInput struct {
	ObservedAt              time.Time               `json:"observed_at"`
	Healthy                 bool                    `json:"healthy"`
	EquityUSD               float64                 `json:"equity_usd"`
	DayStartEquityUSD       float64                 `json:"day_start_equity_usd"`
	HighWaterEquityUSD      float64                 `json:"high_water_equity_usd"`
	OpenOptionOrders        int                     `json:"open_option_orders"`
	ExistingPositionRiskUSD float64                 `json:"existing_position_risk_usd"`
	LockedOut               bool                    `json:"locked_out"`
	Limits                  shadowRunnerLimitsInput `json:"limits"`
}

type shadowRunnerLimitsInput struct {
	MaxOpenOrders      int     `json:"max_open_orders"`
	MaxDailyLossUSD    float64 `json:"max_daily_loss_usd"`
	MaxDrawdownPercent float64 `json:"max_drawdown_percent"`
	MaxPositionRiskUSD float64 `json:"max_position_risk_usd"`
	MaxQuoteAgeSeconds int64   `json:"max_quote_age_seconds"`
	MaxStateAgeSeconds int64   `json:"max_state_age_seconds"`
}

type shadowRunnerCandidateReceipt struct {
	ID                       string   `json:"id"`
	StructureStatus          string   `json:"structure_status"`
	ChecksPassed             bool     `json:"checks_passed"`
	RiskStatus               string   `json:"risk_status"`
	CircuitBreakerStatus     string   `json:"circuit_breaker_status"`
	LockoutStatus            string   `json:"lockout_status"`
	MaximumLossUSD           *float64 `json:"maximum_loss_usd,omitempty"`
	DailyLossUSD             float64  `json:"daily_loss_usd"`
	DrawdownPercent          float64  `json:"drawdown_percent"`
	ProjectedPositionRiskUSD float64  `json:"projected_position_risk_usd"`
	Reasons                  []string `json:"reasons"`
}

type shadowRunnerReceipt struct {
	DataBasis             string                         `json:"data_basis"`
	Mode                  string                         `json:"mode"`
	EvaluatedAt           time.Time                      `json:"evaluated_at"`
	OrderSubmitted        bool                           `json:"order_submitted"`
	Interpretation        string                         `json:"interpretation"`
	RiskStatus            string                         `json:"risk_status"`
	BreakerStatus         string                         `json:"circuit_breaker_status"`
	LockoutStatus         string                         `json:"lockout_status"`
	Candidates            []shadowRunnerCandidateReceipt `json:"candidates"`
	ObservationID         string                         `json:"observation_id"`
	AlreadyPresent        bool                           `json:"already_present"`
	RoundTripVerified     bool                           `json:"round_trip_verified"`
	PaperEndpointVerified bool                           `json:"paper_endpoint_verified,omitempty"`
	OrderSubmissionState  string                         `json:"order_submission_state,omitempty"`
	OrderClientOrderID    string                         `json:"order_client_order_id,omitempty"`
	PaperOrder            *broker.PaperOrderReceipt      `json:"paper_order,omitempty"`
}

func parseShadowRunnerArgs(args []string) (shadowRunnerSelection, error) {
	selection := shadowRunnerSelection{}
	values := map[string]string{}
	seen := map[string]bool{}
	positionals := make([]string, 0, 3)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if arg == "--dry-run" {
			if seen["dry-run"] || selection.mode != "" {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			seen["dry-run"] = true
			selection.mode = "dry-run"
			continue
		}
		if arg == "--paper" {
			if seen["paper"] || selection.mode != "" {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			seen["paper"] = true
			selection.mode = "paper"
			continue
		}
		if arg == "--confirm-paper" {
			if seen["confirm-paper"] {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			seen["confirm-paper"] = true
			selection.confirmPaper = true
			continue
		}
		if arg == "--initialize-paper-state" {
			if seen["initialize-paper-state"] {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			seen["initialize-paper-state"] = true
			selection.initializePaperState = true
			continue
		}
		if arg == "--kill-switch" || arg == "--clear-kill-switch" || arg == "--reset-paper-breaker" {
			if seen[arg] || selection.mode != "paper" {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			seen[arg] = true
			switch arg {
			case "--kill-switch":
				selection.killSwitch = true
			case "--clear-kill-switch":
				selection.clearKillSwitch = true
			default:
				selection.resetPaperBreaker = true
			}
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			if strings.HasPrefix(arg, "-") {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			positionals = append(positionals, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if seen[name] || (name != "spot" && name != "rate" && name != "as-of" && name != "structure" && name != "quantity" && name != "limit-price") {
			return shadowRunnerSelection{}, fmt.Errorf("arguments")
		}
		seen[name] = true
		if !hasValue {
			if i+1 >= len(args) || args[i+1] == "--" || strings.HasPrefix(args[i+1], "--") {
				return shadowRunnerSelection{}, fmt.Errorf("arguments")
			}
			i++
			value = args[i]
		}
		if value == "" {
			return shadowRunnerSelection{}, fmt.Errorf("arguments")
		}
		values[name] = value
	}
	if selection.mode == "" {
		selection.mode = "dry-run"
	}
	if selection.mode == "paper" && !selection.confirmPaper || selection.mode == "dry-run" && selection.confirmPaper {
		return shadowRunnerSelection{}, fmt.Errorf("arguments")
	}
	controlMode := selection.initializePaperState || selection.killSwitch || selection.clearKillSwitch || selection.resetPaperBreaker
	if controlMode {
		if selection.mode != "paper" || !selection.confirmPaper || (selection.initializePaperState && (selection.killSwitch || selection.clearKillSwitch)) ||
			(selection.killSwitch && selection.clearKillSwitch) || (selection.resetPaperBreaker && (selection.killSwitch || selection.clearKillSwitch || selection.initializePaperState)) || len(positionals) != boolCount(selection.initializePaperState) || values["spot"] != "" || values["rate"] != "" || values["as-of"] != "" ||
			values["structure"] != "" || values["quantity"] != "" || values["limit-price"] != "" {
			return shadowRunnerSelection{}, fmt.Errorf("arguments")
		}
		if selection.initializePaperState {
			selection.paths[2] = positionals[0]
		}
		return selection, nil
	}
	if len(positionals) != 3 || values["spot"] == "" || values["rate"] == "" || values["as-of"] == "" {
		return shadowRunnerSelection{}, fmt.Errorf("arguments")
	}
	if selection.mode == "dry-run" && (values["structure"] != "" || values["quantity"] != "" || values["limit-price"] != "") {
		return shadowRunnerSelection{}, fmt.Errorf("arguments")
	}
	if selection.mode == "paper" {
		if values["structure"] == "" || values["quantity"] == "" || values["limit-price"] == "" {
			return shadowRunnerSelection{}, fmt.Errorf("arguments")
		}
		quantity, err := strconv.ParseInt(values["quantity"], 10, 64)
		limitPrice, limitErr := parseFiniteDecimal(values["limit-price"])
		if err != nil || quantity <= 0 || quantity > 1000 || limitErr != nil {
			return shadowRunnerSelection{}, fmt.Errorf("arguments")
		}
		selection.structureID, selection.quantity, selection.limitPrice = values["structure"], quantity, limitPrice
	}
	spot, errSpot := parseFiniteDecimal(values["spot"])
	rate, errRate := parseFiniteDecimal(values["rate"])
	asOf, errTime := time.Parse(time.RFC3339Nano, values["as-of"])
	if errSpot != nil || errRate != nil || errTime != nil || spot < .01 || spot > 1e6 || rate < -1 || rate > 1 || asOf.IsZero() {
		return shadowRunnerSelection{}, fmt.Errorf("arguments")
	}
	for i, path := range positionals {
		if path == "" {
			return shadowRunnerSelection{}, fmt.Errorf("arguments")
		}
		selection.paths[i] = path
	}
	if selection.paths[0] == selection.paths[1] || selection.paths[0] == selection.paths[2] || selection.paths[1] == selection.paths[2] {
		return shadowRunnerSelection{}, fmt.Errorf("arguments")
	}
	selection.spot, selection.rate, selection.asOf = spot, rate, asOf.UTC()
	return selection, nil
}

func parseFiniteDecimal(value string) (float64, error) {
	var number float64
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.UseNumber()
	var raw json.Number
	if err := decoder.Decode(&raw); err != nil {
		return 0, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return 0, fmt.Errorf("invalid number")
	}
	number, err := raw.Float64()
	if err != nil || !finiteScanSpreadValue(number) {
		return 0, fmt.Errorf("invalid number")
	}
	return number, nil
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

func runShadowRunner(args []string, stdout, stderr io.Writer) int {
	return runShadowRunnerAtWithDependencies(args, stdout, stderr, time.Now, os.Getenv, newM13ShadowRunnerPaperClient, defaultPaperRunnerStore)
}

func runShadowRunnerAt(args []string, stdout, stderr io.Writer, now func() time.Time) int {
	return runShadowRunnerAtWithDependencies(args, stdout, stderr, now, nil, nil, nil)
}

func runShadowRunnerAtWithDependencies(args []string, stdout, stderr io.Writer, now func() time.Time, getenv func(string) string, clientFactory shadowRunnerPaperClientFactory, storeFactory func() (*shadow.Store, error)) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "shadow-runner: "+code)
		}
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if stdout == nil {
			return fail("output_error")
		}
		if n, err := io.WriteString(stdout, shadowRunnerHelp); err != nil || n != len(shadowRunnerHelp) {
			return fail("output_error")
		}
		return 0
	}
	if stdout == nil || now == nil {
		return fail("output_error")
	}
	selection, err := parseShadowRunnerArgs(args)
	if err != nil {
		return fail("invalid_arguments")
	}
	if selection.killSwitch || selection.clearKillSwitch || selection.resetPaperBreaker {
		at := now().UTC()
		if at.IsZero() {
			return fail("clock_unavailable")
		}
		return runShadowRunnerPaperControl(selection, shadowRunnerRiskStateInput{}, at, getenv, clientFactory, storeFactory, stdout, stderr)
	}
	stateRaw, err := readScanSpreadsFile(selection.paths[2], shadowRunnerStateMaxBytes)
	if err != nil {
		return fail("invalid_risk_state")
	}
	state, err := decodeShadowRunnerRiskState(stateRaw)
	if err != nil {
		return fail("invalid_risk_state")
	}
	limits := shadow.PaperRunnerRiskLimits{
		MaxOpenOrders: state.Limits.MaxOpenOrders, MaxDailyLossUSD: state.Limits.MaxDailyLossUSD,
		MaxDrawdownPercent: state.Limits.MaxDrawdownPercent, MaxPositionRiskUSD: state.Limits.MaxPositionRiskUSD,
		MaxQuoteAge: time.Duration(state.Limits.MaxQuoteAgeSeconds) * time.Second,
		MaxStateAge: time.Duration(state.Limits.MaxStateAgeSeconds) * time.Second,
	}
	if !shadowRunnerLimitsValid(limits) {
		return fail("invalid_risk_limits")
	}
	if selection.initializePaperState {
		if now == nil {
			return fail("clock_unavailable")
		}
		at := now().UTC()
		return runShadowRunnerPaperControl(selection, state, at, getenv, clientFactory, storeFactory, stdout, stderr)
	}
	chainRaw, err := readScanSpreadsFile(selection.paths[0], optionsChainEnrichMaxInputBytes)
	if err != nil || !validChainEnrichJSON(chainRaw) {
		return fail("invalid_chain_input")
	}
	definitionsRaw, err := readScanSpreadsFile(selection.paths[1], scanSpreadsDefinitionsMaxSize)
	if err != nil || !validScanSpreadDefinitionsJSON(definitionsRaw) {
		return fail("invalid_structures")
	}
	selectionArgs := chainEnrichArgs{
		path: selection.paths[0], spot: selection.spot, rate: selection.rate,
		asOf: selection.asOf.Format(time.RFC3339Nano), maxAge: limits.MaxQuoteAge,
	}
	options, err := enrichOptionChain(chainRaw, selectionArgs)
	if err != nil {
		return fail("enrichment_unavailable")
	}
	chainReport := chainEnrichReport{
		Input: append(json.RawMessage(nil), chainRaw...),
		Analysis: chainEnrichAnalysis{
			DataBasis: "caller_supplied_unverified", Model: "European Black-Scholes; descriptive only",
			AsOf: selection.asOf, Spot: selection.spot, Rate: selection.rate, DividendYield: 0,
			MaxQuoteAge: limits.MaxQuoteAge.String(), ExpirationRule: "16:00 America/New_York on OCC expiration date",
			Options: options,
		},
	}
	chainBytes, err := json.Marshal(chainReport)
	if err != nil {
		return fail("enrichment_unavailable")
	}
	var definitions scanSpreadsInput
	decoder := json.NewDecoder(bytes.NewReader(definitionsRaw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&definitions); err != nil || !validScanSpreadDefinitions(definitions) {
		return fail("invalid_structures")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fail("invalid_structures")
	}
	spreadReport, err := analyzeScanSpreads(scanSpreadChainReport(chainReport), chainBytes, definitions, definitionsRaw)
	if err != nil {
		return fail("structure_check_unavailable")
	}
	reportRaw, err := json.Marshal(spreadReport)
	if err != nil || len(reportRaw) > scanSpreadsOutputMaxBytes {
		return fail("report_unavailable")
	}
	evaluatedAt := now().UTC()
	if evaluatedAt.IsZero() {
		return fail("clock_unavailable")
	}
	if selection.mode == "paper" {
		return runShadowRunnerPaper(selection, state, stateRaw, limits, spreadReport, reportRaw, evaluatedAt, now, getenv, clientFactory, storeFactory, stdout, stderr)
	}
	receipt := shadowRunnerReceipt{
		DataBasis: "caller_supplied_unverified", Mode: "dry-run", EvaluatedAt: evaluatedAt, OrderSubmitted: false,
		Interpretation: "bounded_analysis_and_risk_gate; no recommendation_or_order_submission",
		RiskStatus:     "within_limits", BreakerStatus: "clear", LockoutStatus: "clear",
		Candidates: make([]shadowRunnerCandidateReceipt, 0, len(spreadReport.Structures)),
	}
	for _, result := range spreadReport.Structures {
		candidate, reasons := shadowRunnerCandidateFrom(result)
		gate := shadow.EvaluatePaperRunnerGate(evaluatedAt, shadow.PaperRunnerRiskState{
			ObservedAt: state.ObservedAt, Healthy: state.Healthy, EquityUSD: state.EquityUSD,
			DayStartEquityUSD: state.DayStartEquityUSD, HighWaterEquityUSD: state.HighWaterEquityUSD,
			OpenOptionOrders: state.OpenOptionOrders, ExistingPositionRiskUSD: state.ExistingPositionRiskUSD,
			LockedOut: state.LockedOut,
		}, limits, candidate)
		if len(reasons) > 0 {
			gate.Allowed = false
			gate.RiskStatus = "limit_exceeded"
			gate.Reasons = append(gate.Reasons, reasons...)
		}
		if gate.RiskStatus == "unavailable" {
			receipt.RiskStatus = "unavailable"
		} else if gate.RiskStatus == "limit_exceeded" && receipt.RiskStatus != "unavailable" {
			receipt.RiskStatus = "limit_exceeded"
		}
		if gate.CircuitBreakerStatus == "halted" {
			receipt.BreakerStatus = "halted"
		} else if gate.CircuitBreakerStatus == "unavailable" && receipt.BreakerStatus != "halted" {
			receipt.BreakerStatus = "unavailable"
		}
		if gate.LockoutStatus == "halted" {
			receipt.LockoutStatus = "halted"
		} else if gate.LockoutStatus == "unavailable" && receipt.LockoutStatus != "halted" {
			receipt.LockoutStatus = "unavailable"
		}
		receipt.Candidates = append(receipt.Candidates, shadowRunnerCandidateReceipt{
			ID: result.ID, StructureStatus: result.Status, ChecksPassed: gate.Allowed,
			RiskStatus: gate.RiskStatus, CircuitBreakerStatus: gate.CircuitBreakerStatus,
			LockoutStatus: gate.LockoutStatus, MaximumLossUSD: candidateRiskPointer(candidate),
			DailyLossUSD: gate.DailyLossUSD, DrawdownPercent: gate.DrawdownPercent,
			ProjectedPositionRiskUSD: gate.ProjectedPositionRiskUSD, Reasons: append([]string{}, gate.Reasons...),
		})
	}
	if !quoteSnapshotCurrent(spreadReport.Chain.AsOf, evaluatedAt, limits.MaxQuoteAge) {
		for i := range receipt.Candidates {
			receipt.Candidates[i].ChecksPassed = false
			receipt.Candidates[i].RiskStatus = "limit_exceeded"
			receipt.Candidates[i].Reasons = append(receipt.Candidates[i].Reasons, "chain_snapshot_stale_or_future")
		}
		receipt.RiskStatus = "limit_exceeded"
	}
	idempotencyKey, err := shadowRunnerIdempotencyKey(reportRaw, stateRaw, receipt.Candidates)
	if err != nil {
		return fail("journal_unavailable")
	}
	observation, err := appendShadowRunnerObservation(reportRaw, idempotencyKey, receipt.RiskStatus, receipt.BreakerStatus, evaluatedAt)
	if err != nil {
		return fail("journal_unavailable")
	}
	receipt.ObservationID, receipt.AlreadyPresent, receipt.RoundTripVerified = observation.ID, observation.AlreadyPresent, true
	body, err := json.Marshal(receipt)
	if err != nil {
		return fail("receipt_error")
	}
	body = append(body, '\n')
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}

func decodeShadowRunnerRiskState(data []byte) (shadowRunnerRiskStateInput, error) {
	var zero shadowRunnerRiskStateInput
	if len(data) == 0 || len(data) > shadowRunnerStateMaxBytes || !utf8ValidRunner(data) {
		return zero, fmt.Errorf("invalid state")
	}
	schema := &riskReportJSONSchema{objectFields: map[string]*riskReportJSONSchema{
		"observed_at": nil, "healthy": nil, "equity_usd": nil, "day_start_equity_usd": nil,
		"high_water_equity_usd": nil, "open_option_orders": nil, "existing_position_risk_usd": nil,
		"locked_out": nil, "limits": {objectFields: map[string]*riskReportJSONSchema{
			"max_open_orders": nil, "max_daily_loss_usd": nil, "max_drawdown_percent": nil,
			"max_position_risk_usd": nil, "max_quote_age_seconds": nil, "max_state_age_seconds": nil,
		}},
	}}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if !consumeRiskReportJSONValue(decoder, schema) {
		return zero, fmt.Errorf("invalid state")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return zero, fmt.Errorf("invalid state")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || !hasRunnerFields(fields,
		"observed_at", "healthy", "equity_usd", "day_start_equity_usd", "high_water_equity_usd",
		"open_option_orders", "existing_position_risk_usd", "locked_out", "limits") {
		return zero, fmt.Errorf("invalid state")
	}
	var limits map[string]json.RawMessage
	if json.Unmarshal(fields["limits"], &limits) != nil || !hasRunnerFields(limits,
		"max_open_orders", "max_daily_loss_usd", "max_drawdown_percent", "max_position_risk_usd",
		"max_quote_age_seconds", "max_state_age_seconds") {
		return zero, fmt.Errorf("invalid state")
	}
	for _, number := range [][]byte{
		fields["equity_usd"], fields["day_start_equity_usd"], fields["high_water_equity_usd"],
		fields["open_option_orders"], fields["existing_position_risk_usd"],
		limits["max_open_orders"], limits["max_daily_loss_usd"], limits["max_drawdown_percent"],
		limits["max_position_risk_usd"], limits["max_quote_age_seconds"], limits["max_state_age_seconds"],
	} {
		if !validRunnerJSONNumber(number) {
			return zero, fmt.Errorf("invalid state")
		}
	}
	if !validRunnerJSONBool(fields["healthy"]) || !validRunnerJSONBool(fields["locked_out"]) {
		return zero, fmt.Errorf("invalid state")
	}
	decoder = json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state shadowRunnerRiskStateInput
	if decoder.Decode(&state) != nil || state.ObservedAt.IsZero() || state.Limits.MaxQuoteAgeSeconds < 0 ||
		state.Limits.MaxQuoteAgeSeconds > int64((24*time.Hour)/time.Second) || state.Limits.MaxStateAgeSeconds <= 0 ||
		state.Limits.MaxStateAgeSeconds > int64((24*time.Hour)/time.Second) {
		return zero, fmt.Errorf("invalid state")
	}
	return state, nil
}

func validRunnerJSONNumber(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return false
	}
	switch first := trimmed[0]; {
	case first >= '0' && first <= '9', first == '-':
	default:
		return false
	}
	var value json.Number
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return false
	}
	parsed, err := value.Float64()
	return err == nil && finiteScanSpreadValue(parsed)
}

func validRunnerJSONBool(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return bytes.Equal(trimmed, []byte("true")) || bytes.Equal(trimmed, []byte("false"))
}

func hasRunnerFields(fields map[string]json.RawMessage, names ...string) bool {
	for _, name := range names {
		if _, ok := fields[name]; !ok {
			return false
		}
	}
	return true
}

func utf8ValidRunner(data []byte) bool {
	return json.Valid(data) && utf8.Valid(data)
}

func shadowRunnerLimitsValid(limits shadow.PaperRunnerRiskLimits) bool {
	return limits.MaxOpenOrders > 0 && limits.MaxOpenOrders <= 50 && finiteScanSpreadValue(limits.MaxDailyLossUSD) &&
		limits.MaxDailyLossUSD > 0 && finiteScanSpreadValue(limits.MaxDrawdownPercent) && limits.MaxDrawdownPercent >= 0 && limits.MaxDrawdownPercent <= 100 &&
		finiteScanSpreadValue(limits.MaxPositionRiskUSD) && limits.MaxPositionRiskUSD > 0 && limits.MaxQuoteAge >= 0 &&
		limits.MaxQuoteAge <= 24*time.Hour && limits.MaxStateAge > 0 && limits.MaxStateAge <= 24*time.Hour
}

func shadowRunnerCandidateFrom(result scanSpreadResult) (shadow.PaperRunnerCandidate, []string) {
	candidate := shadow.PaperRunnerCandidate{StructureValid: result.Status == "analyzed"}
	reasons := []string{}
	if result.ExpirationPayoff == nil || result.ExpirationPayoff.MaxLossPnl.Unbounded || !finiteScanSpreadValue(result.ExpirationPayoff.MaxLossPnl.Value) || result.ExpirationPayoff.MaxLossPnl.Value == 0 {
		candidate.StructureValid = false
		reasons = append(reasons, "defined_maximum_loss_required")
	} else {
		candidate.MaximumLossUSD = math.Abs(result.ExpirationPayoff.MaxLossPnl.Value)
	}
	for _, leg := range result.Legs {
		if leg.QuoteAt == nil {
			candidate.StructureValid = false
			reasons = appendReason(reasons, "quote_timestamp_unavailable")
			continue
		}
		if candidate.QuoteAt.IsZero() || leg.QuoteAt.Before(candidate.QuoteAt) {
			candidate.QuoteAt = *leg.QuoteAt
		}
		for _, flag := range leg.Flags {
			if flag == "crossed_market" {
				candidate.QuoteCrossed = true
			}
			if flag == "stale_quote" || flag == "locked_market" || flag == "missing_quote" || flag == "missing_quote_timestamp" || flag == "illiquid" {
				candidate.StructureValid = false
				reasons = appendReason(reasons, "quote_quality_gate_failed")
			}
		}
	}
	return candidate, reasons
}

func candidateRiskPointer(candidate shadow.PaperRunnerCandidate) *float64 {
	if candidate.MaximumLossUSD <= 0 || !finiteScanSpreadValue(candidate.MaximumLossUSD) {
		return nil
	}
	value := candidate.MaximumLossUSD
	return &value
}

func quoteSnapshotCurrent(asOf, now time.Time, maxAge time.Duration) bool {
	return !asOf.IsZero() && !asOf.After(now) && now.Sub(asOf) <= maxAge
}

func shadowRunnerIdempotencyKey(report, riskState []byte, candidates []shadowRunnerCandidateReceipt) (string, error) {
	var zero string
	canonicalReport := canonicalShadowCycleJSON(report)
	canonicalState := canonicalShadowCycleJSON(riskState)
	candidateResults, err := json.Marshal(candidates)
	if err != nil {
		return zero, err
	}
	canonicalCandidates := canonicalShadowCycleJSON(candidateResults)
	if len(canonicalReport) == 0 || len(canonicalState) == 0 || len(canonicalCandidates) == 0 {
		return zero, shadow.ErrShadowObservationJournal
	}
	inputs, err := json.Marshal(struct {
		Report           json.RawMessage `json:"report"`
		RiskState        json.RawMessage `json:"risk_state"`
		CandidateResults json.RawMessage `json:"candidate_results"`
	}{Report: canonicalReport, RiskState: canonicalState, CandidateResults: canonicalCandidates})
	if err != nil {
		return zero, err
	}
	digest := sha256.Sum256(inputs)
	return hex.EncodeToString(digest[:]), nil
}

func appendShadowRunnerObservation(report []byte, idempotencyKey, riskStatus, breakerStatus string, observedAt time.Time) (shadowRunnerObservationReceipt, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return shadowRunnerObservationReceipt{}, fmt.Errorf("home unavailable")
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	return appendShadowRunnerObservationWithStore(store, report, idempotencyKey, riskStatus, breakerStatus, observedAt)
}

func appendShadowRunnerObservationWithStore(store *shadow.Store, report []byte, idempotencyKey, riskStatus, breakerStatus string, observedAt time.Time) (shadowRunnerObservationReceipt, error) {
	var zero shadowRunnerObservationReceipt
	if store == nil {
		return zero, shadow.ErrShadowObservationJournal
	}
	canonical := canonicalShadowCycleJSON(report)
	if len(canonical) == 0 {
		return zero, shadow.ErrShadowObservationJournal
	}
	digest := sha256.Sum256(canonical)
	hash := hex.EncodeToString(digest[:])
	observedAt = observedAt.UTC()
	if observedAt.IsZero() {
		return zero, fmt.Errorf("observation time unavailable")
	}
	id := shadow.ShadowObservationRunID(hash, idempotencyKey, riskStatus, breakerStatus)
	entry := shadow.ShadowObservation{
		SchemaVersion: shadow.ShadowObservationSchemaVersion, ID: id, ObservedAt: observedAt,
		SourceKind: "m30_scan_spreads", SourceSHA256: hash, IdempotencyKey: idempotencyKey,
		SourceReport: append(json.RawMessage(nil), report...),
		RiskStatus:   riskStatus, CircuitBreakerStatus: breakerStatus, DataBasis: "caller_supplied_unverified",
	}
	created, err := store.AppendShadowObservationRoundTrip(entry)
	if err != nil {
		return zero, err
	}
	return shadowRunnerObservationReceipt{ID: id, AlreadyPresent: !created}, nil
}

type shadowRunnerObservationReceipt struct {
	ID             string
	AlreadyPresent bool
}
