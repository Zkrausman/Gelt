package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gelt/internal/money"
	"gelt/pkg/broker"
	"gelt/pkg/config"
	"gelt/pkg/shadow"
)

type shadowRunnerPaperClient interface {
	ReadAccount(context.Context) (broker.PaperAccountSnapshot, error)
	ReadPositions(context.Context) ([]broker.PaperPosition, error)
	ListOpen(context.Context) ([]broker.PaperOrderReceipt, error)
	SubmitJournaled(context.Context, string, broker.PaperOrderRequest) (broker.PaperOrderReceipt, error)
	ReconcileJournaled(context.Context, string, string) (broker.PaperOrderReceipt, error)
	ObserveJournaled(context.Context, string) (broker.PaperOrderReceipt, error)
	CancelJournaled(context.Context, string) (broker.PaperOrderReceipt, error)
}

type shadowRunnerPaperClientFactory func(string, string, string) (shadowRunnerPaperClient, error)

type m13ShadowRunnerPaperClient struct {
	account   *broker.PaperAccountReader
	positions *broker.PaperPositionReader
	orders    *broker.PaperOrderAdapter
	key       string
	secret    string
}

func newM13ShadowRunnerPaperClient(rawBase, key, secret string) (shadowRunnerPaperClient, error) {
	base, err := config.NormalizePaperAlpacaBaseURL(rawBase)
	if err != nil || key == "" || secret == "" {
		return nil, broker.ErrPaperOrderConfig
	}
	account, err := broker.NewPaperAccountReader(base)
	if err != nil {
		return nil, broker.ErrPaperOrderConfig
	}
	positions, err := broker.NewPaperPositionReader(base)
	if err != nil {
		return nil, broker.ErrPaperOrderConfig
	}
	orders, err := broker.NewPaperOrderAdapter(base, key, secret)
	if err != nil {
		return nil, broker.ErrPaperOrderConfig
	}
	return &m13ShadowRunnerPaperClient{account: account, positions: positions, orders: orders, key: key, secret: secret}, nil
}

func (c *m13ShadowRunnerPaperClient) ReadAccount(ctx context.Context) (broker.PaperAccountSnapshot, error) {
	return c.account.ReadAccount(ctx, c.key, c.secret)
}

func (c *m13ShadowRunnerPaperClient) ReadPositions(ctx context.Context) ([]broker.PaperPosition, error) {
	return c.positions.ListPositions(ctx, c.key, c.secret)
}

func (c *m13ShadowRunnerPaperClient) ListOpen(ctx context.Context) ([]broker.PaperOrderReceipt, error) {
	return c.orders.ListOpen(ctx)
}

func (c *m13ShadowRunnerPaperClient) SubmitJournaled(ctx context.Context, path string, request broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
	return c.orders.SubmitJournaled(ctx, path, request)
}

func (c *m13ShadowRunnerPaperClient) ReconcileJournaled(ctx context.Context, path, clientOrderID string) (broker.PaperOrderReceipt, error) {
	return c.orders.ReconcileJournaled(ctx, path, clientOrderID)
}

func (c *m13ShadowRunnerPaperClient) ObserveJournaled(ctx context.Context, path string) (broker.PaperOrderReceipt, error) {
	return c.orders.ObserveJournaled(ctx, path)
}

func (c *m13ShadowRunnerPaperClient) CancelJournaled(ctx context.Context, path string) (broker.PaperOrderReceipt, error) {
	return c.orders.CancelJournaled(ctx, path)
}

func defaultPaperRunnerStore() (*shadow.Store, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil, shadow.ErrPaperRunnerControl
	}
	return shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), ""), nil
}

func paperOrderJournalPathForStore(clientOrderID string, store *shadow.Store) (string, error) {
	path, err := store.PaperOrderJournalPath(clientOrderID)
	if err != nil {
		return "", broker.ErrPaperOrderJournal
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", broker.ErrPaperOrderJournal
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return "", broker.ErrPaperOrderJournal
	}
	return path, nil
}

func paperSessionDate(at time.Time) (string, error) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil || at.IsZero() {
		return "", shadow.ErrPaperRunnerControl
	}
	return at.In(location).Format("2006-01-02"), nil
}

func paperRunnerOperatorKillSwitchLatched(control shadow.ExactPaperRunnerControl) bool {
	if control.OperatorKillSwitchLatched != nil {
		return *control.OperatorKillSwitchLatched
	}
	return control.LockoutReason == "operator_kill_switch"
}

func paperAccountEquity(snapshot broker.PaperAccountSnapshot) (money.Decimal, error) {
	if snapshot.Status != "ACTIVE" || snapshot.Currency != "USD" || snapshot.AccountBlocked || snapshot.TradingBlocked || snapshot.OptionsApprovedLevel < 3 {
		return money.Decimal{}, broker.ErrPaperAccountResponse
	}
	equity, err := money.Parse(snapshot.Equity)
	if err != nil || !equity.Valid() || equity.Sign() <= 0 {
		return money.Decimal{}, broker.ErrPaperAccountResponse
	}
	return equity, nil
}

func buildPaperOrderRequest(result scanSpreadResult, quantity int64, limitPrice money.Decimal, report []byte) (broker.PaperOrderRequest, money.Decimal, error) {
	var zero broker.PaperOrderRequest
	if result.Status != "analyzed" || result.ExpirationPayoff == nil || result.ExpirationPayoff.MaxLossPnl.Unbounded ||
		result.runnerRisk.loss.Sign() <= 0 || quantity <= 0 || quantity > 1000 {
		return zero, money.Decimal{}, broker.ErrPaperOrderConfig
	}

	request := broker.PaperOrderRequest{Quantity: quantity, LimitPrice: limitPrice, Legs: make([]broker.PaperOrderLeg, 0, len(result.Legs))}
	for _, leg := range result.Legs {
		if leg.Quantity == 0 || leg.Quantity < -8 || leg.Quantity > 8 || leg.Multiplier != 100 || leg.Midpoint == nil ||
			!finiteScanSpreadValue(*leg.Midpoint) || *leg.Midpoint <= 0 {
			return zero, money.Decimal{}, broker.ErrPaperOrderConfig
		}
		ratio := leg.Quantity
		side, intent := "buy", "buy_to_open"
		if ratio < 0 {
			ratio = -ratio
			side, intent = "sell", "sell_to_open"
		}
		request.Legs = append(request.Legs, broker.PaperOrderLeg{Symbol: leg.Symbol, Side: side, Ratio: ratio, PositionIntent: intent})
	}
	if len(request.Legs) == 0 {
		return zero, money.Decimal{}, broker.ErrPaperOrderConfig
	}
	hash := sha256.Sum256(canonicalShadowCycleJSON(report))
	idData, err := json.Marshal(struct {
		ReportHash string        `json:"report_hash"`
		Structure  string        `json:"structure"`
		Quantity   int64         `json:"quantity"`
		LimitPrice money.Decimal `json:"limit_price"`
	}{ReportHash: hex.EncodeToString(hash[:]), Structure: result.ID, Quantity: quantity, LimitPrice: limitPrice})
	if err != nil {
		return zero, money.Decimal{}, broker.ErrPaperOrderConfig
	}
	idHash := sha256.Sum256(idData)
	request.ClientOrderID = "m18_" + hex.EncodeToString(idHash[:22])
	if broker.ValidatePaperOrderRequest(request) != nil {
		return zero, money.Decimal{}, broker.ErrPaperOrderConfig
	}
	maxLossUSD := result.runnerRisk.loss.Add(limitPrice.Mul(money.Int(100))).Sub(result.runnerRisk.netPremium).Mul(money.Int(quantity))
	if !maxLossUSD.Valid() || maxLossUSD.Sign() <= 0 {
		return zero, money.Decimal{}, broker.ErrPaperOrderConfig
	}
	return request, maxLossUSD, nil
}

func paperRunnerClientFromEnvironment(getenv func(string) string, factory shadowRunnerPaperClientFactory) (shadowRunnerPaperClient, error) {
	if getenv == nil || factory == nil {
		return nil, broker.ErrPaperOrderConfig
	}
	base, key, secret := getenv("APCA_API_BASE_URL"), getenv("APCA_API_KEY_ID"), getenv("APCA_API_SECRET_KEY")
	if _, err := config.NormalizePaperAlpacaBaseURL(base); err != nil {
		return nil, broker.ErrPaperOrderConfig
	}
	return factory(base, key, secret)
}

func paperRunnerStoreFromFactory(factory func() (*shadow.Store, error)) (*shadow.Store, error) {
	if factory == nil {
		return nil, shadow.ErrPaperRunnerControl
	}
	store, err := factory()
	if err != nil || store == nil {
		return nil, shadow.ErrPaperRunnerControl
	}
	return store, nil
}

func emitShadowRunnerReceipt(out, diagnostic interface {
	Write([]byte) (int, error)
}, receipt shadowRunnerReceipt) int {
	if out == nil {
		return 1
	}
	body, err := json.Marshal(receipt)
	if err != nil {
		return 1
	}
	body = append(body, '\n')
	if n, err := out.Write(body); err != nil || n != len(body) {
		if diagnostic != nil {
			_, _ = diagnostic.Write([]byte("shadow-runner: output_error\n"))
		}
		return 1
	}
	return 0
}

func runShadowRunnerPaperControl(selection shadowRunnerSelection, riskInput shadowRunnerRiskStateInput, at time.Time, getenv func(string) string, clientFactory shadowRunnerPaperClientFactory, storeFactory func() (*shadow.Store, error), stdout, stderr interface {
	Write([]byte) (int, error)
}) int {
	client, err := paperRunnerClientFromEnvironment(getenv, clientFactory)
	if err != nil {
		return runnerFailure(stderr, "paper_configuration_rejected")
	}
	store, err := paperRunnerStoreFromFactory(storeFactory)
	if err != nil {
		return runnerFailure(stderr, "paper_state_unavailable")
	}
	var receipt shadowRunnerReceipt
	err = store.WithPaperRunnerLock(func() error {
		ctx := context.Background()
		nowUTC := at.UTC()
		control, controlErr := store.LoadExactPaperRunnerControl()
		if controlErr != nil && controlErr != shadow.ErrPaperRunnerControlMissing {
			return controlErr
		}
		if selection.killSwitch {
			if err := store.LatchPaperRunnerLockout(nowUTC, "operator_kill_switch"); err != nil {
				return err
			}
		}
		account, err := client.ReadAccount(ctx)
		if err != nil {
			return broker.ErrPaperAccountUnavailable
		}
		var equity money.Decimal
		if !selection.killSwitch {
			equity, err = paperAccountEquity(account)
			if err != nil {
				return err
			}
		}
		open, err := client.ListOpen(ctx)
		if err != nil {
			return err
		}
		if !selection.killSwitch {
			if _, err = paperOpenOrderCount(open); err != nil {
				return err
			}
		}
		if controlErr == nil && control.Initialized && control.AccountID != account.ID {
			return shadow.ErrPaperRunnerControl
		}
		if selection.initializePaperState {
			if riskInput.ObservedAt.After(nowUTC) || nowUTC.Sub(riskInput.ObservedAt) > time.Duration(riskInput.Limits.MaxStateAgeSeconds)*time.Second || !runnerPaperRiskSnapshotHealthy(riskInput, equity) {
				return shadow.ErrPaperRunnerControl
			}
			if controlErr != nil && controlErr != shadow.ErrPaperRunnerControlMissing {
				return controlErr
			}
			if controlErr == nil && control.Initialized {
				return shadow.ErrPaperRunnerControlConflict
			}
			if len(open) != 0 {
				return shadow.ErrPaperRunnerControl
			}
			session, err := paperSessionDate(nowUTC)
			if err != nil {
				return err
			}
			control.SchemaVersion = shadow.PaperRunnerControlSchemaVersion
			control.Initialized, control.AccountID = true, account.ID
			if control.OperatorKillSwitchLatched == nil {
				latched := control.LockoutLatched
				control.OperatorKillSwitchLatched = &latched
			}
			control.UpdatedAt, control.SessionDate = nowUTC, session
			control.DayStartEquityUSD, control.HighWaterEquityUSD = equity, equity
			if err := store.SaveExactPaperRunnerControl(control); err != nil {
				return err
			}
			if riskInput.LockedOut {
				if err := store.LatchPaperRunnerLockout(nowUTC, "risk_state_lockout"); err != nil {
					return err
				}
				control.LockoutLatched = true
				if !control.BreakerTripped && !paperRunnerOperatorKillSwitchLatched(control) {
					control.LockoutReason = "risk_state_lockout"
				}
			}
			receipt = shadowRunnerReceipt{Mode: "paper", DataBasis: "alpaca_paper_account_and_supplied_market_inputs", EvaluatedAt: nowUTC,
				OrderSubmitted: false, Interpretation: "paper_account_baseline_initialized; no_order_submitted", RiskStatus: "within_limits",
				BreakerStatus: statusWord(control.BreakerTripped), LockoutStatus: statusWord(control.LockoutLatched), PaperEndpointVerified: true}
			return nil
		}
		if selection.killSwitch || selection.clearKillSwitch || selection.resetPaperBreaker {
			if selection.killSwitch {
				if err := cancelAllOpenPaperOrders(ctx, client, open, store); err != nil {
					return err
				}
				receipt = shadowRunnerReceipt{Mode: "paper", DataBasis: "alpaca_paper_account", EvaluatedAt: nowUTC,
					OrderSubmitted: false, Interpretation: "kill_switch_latched_and_open_orders_cancelled", RiskStatus: "limit_exceeded",
					BreakerStatus: statusWord(control.BreakerTripped), LockoutStatus: "halted", PaperEndpointVerified: true}
				return nil
			}
			if selection.resetPaperBreaker {
				if controlErr != nil || !control.Initialized || !control.BreakerTripped || control.ReconciliationPending || len(open) != 0 {
					return shadow.ErrPaperRunnerControl
				}
				currentSession, err := paperSessionDate(nowUTC)
				if err != nil || currentSession <= control.SessionDate {
					return shadow.ErrPaperRunnerControl
				}
				control.SessionDate, control.DayStartEquityUSD, control.HighWaterEquityUSD = currentSession, equity, equity
				operatorKillSwitchLatched := control.OperatorKillSwitchLatched == nil
				if control.OperatorKillSwitchLatched != nil {
					operatorKillSwitchLatched = *control.OperatorKillSwitchLatched
				}
				control.OperatorKillSwitchLatched = &operatorKillSwitchLatched
				control.BreakerTripped = false
				if operatorKillSwitchLatched {
					control.LockoutLatched, control.LockoutReason = true, "operator_kill_switch"
				} else {
					control.LockoutLatched, control.LockoutReason = false, ""
				}
				control.UpdatedAt = nowUTC
				if err := store.SaveExactPaperRunnerControl(control); err != nil {
					return err
				}
				receipt = shadowRunnerReceipt{Mode: "paper", DataBasis: "alpaca_paper_account", EvaluatedAt: nowUTC,
					OrderSubmitted: false, Interpretation: "breaker_rebaselined_after_new_session_with_no_open_orders", RiskStatus: "within_limits",
					BreakerStatus: "clear", LockoutStatus: statusWord(control.LockoutLatched), PaperEndpointVerified: true}
				return nil
			}
			if len(open) != 0 {
				return shadow.ErrPaperRunnerControl
			}
			if err := store.ClearPaperRunnerLockout(nowUTC, true); err != nil {
				return err
			}
			receipt = shadowRunnerReceipt{Mode: "paper", DataBasis: "alpaca_paper_account", EvaluatedAt: nowUTC,
				OrderSubmitted: false, Interpretation: "operator_kill_switch_cleared_with_no_open_orders", RiskStatus: "within_limits",
				BreakerStatus: "clear", LockoutStatus: "clear", PaperEndpointVerified: true}
			return nil
		}
		return shadow.ErrPaperRunnerControl
	})
	if err != nil {
		return runnerFailure(stderr, "paper_control_operation_failed")
	}
	return emitShadowRunnerReceipt(stdout, stderr, receipt)
}

func runShadowRunnerPaper(selection shadowRunnerSelection, riskInput shadowRunnerRiskStateInput, riskRaw []byte, limits shadow.PaperRunnerRiskLimits, report scanSpreadReport, reportRaw []byte, at time.Time, now func() time.Time, getenv func(string) string, clientFactory shadowRunnerPaperClientFactory, storeFactory func() (*shadow.Store, error), stdout, stderr interface {
	Write([]byte) (int, error)
}) int {
	client, err := paperRunnerClientFromEnvironment(getenv, clientFactory)
	if err != nil {
		return runnerFailure(stderr, "paper_configuration_rejected")
	}
	store, err := paperRunnerStoreFromFactory(storeFactory)
	if err != nil {
		return runnerFailure(stderr, "paper_state_unavailable")
	}
	var receipt shadowRunnerReceipt
	err = store.WithPaperRunnerLock(func() error {
		ctx := context.Background()
		control, err := store.LoadExactPaperRunnerControl()
		if err != nil {
			return shadow.ErrPaperRunnerControl
		}
		account, err := client.ReadAccount(ctx)
		if err != nil {
			return err
		}
		if account.ID != control.AccountID {
			_ = store.LatchPaperRunnerLockout(at, "reconciliation_unhealthy")
			return shadow.ErrPaperRunnerControl
		}
		if riskInput.LockedOut && !control.LockoutLatched {
			if err := store.LatchPaperRunnerLockout(at, "risk_state_lockout"); err != nil {
				return err
			}
			control.LockoutLatched = true
			if !control.BreakerTripped && !paperRunnerOperatorKillSwitchLatched(control) {
				control.LockoutReason = "risk_state_lockout"
			}
		}
		if control.ReconciliationPending {
			path, err := paperOrderJournalPathForStore(control.PendingClientOrderID, store)
			if err != nil {
				return err
			}
			if _, err := client.ReconcileJournaled(ctx, path, control.PendingClientOrderID); err != nil {
				_ = store.LatchPaperRunnerLockout(at, "reconciliation_unhealthy")
				return err
			}
			control.ReconciliationPending, control.PendingClientOrderID = false, ""
			control.UpdatedAt = at.UTC()
			if err := store.SaveExactPaperRunnerControl(control); err != nil {
				return err
			}
		}
		if !paperRunnerControlFresh(control, control.AccountID, at, limits.MaxStateAge) {
			return shadow.ErrPaperRunnerControl
		}
		equity, err := paperAccountEquity(account)
		if err != nil {
			return err
		}
		open, err := client.ListOpen(ctx)
		if err != nil {
			return err
		}
		openCount, err := paperOpenOrderCount(open)
		if err != nil {
			return err
		}
		positions, err := client.ReadPositions(ctx)
		if err != nil {
			return err
		}
		evaluationAt := at
		if now != nil {
			evaluationAt = now().UTC()
		}
		if evaluationAt.IsZero() {
			return shadow.ErrPaperRunnerControl
		}
		session, err := paperSessionDate(evaluationAt)
		if err != nil {
			return err
		}
		if control.OperatorKillSwitchLatched == nil {
			if control.LockoutReason == "operator_kill_switch" {
				latched := true
				control.OperatorKillSwitchLatched = &latched
			} else if !control.LockoutLatched && !control.BreakerTripped {
				latched := false
				control.OperatorKillSwitchLatched = &latched
			}
		}
		// Keep the prior date as the reset boundary while the breaker is latched;
		// a blocked evaluation must not consume the recovery session.
		if session != control.SessionDate && !control.BreakerTripped {
			control.SessionDate, control.DayStartEquityUSD = session, equity
		}
		if equity.Cmp(control.HighWaterEquityUSD) > 0 {
			control.HighWaterEquityUSD = equity
		}
		control.UpdatedAt = evaluationAt
		if err := store.SaveExactPaperRunnerControl(control); err != nil {
			return err
		}
		riskSnapshotHealthy := runnerPaperRiskSnapshotHealthy(riskInput, equity)
		lockout := control.LockoutLatched || control.BreakerTripped || riskInput.LockedOut
		gateState := shadow.PaperRunnerRiskState{
			ObservedAt: riskInput.ObservedAt, Healthy: riskSnapshotHealthy, EquityUSD: equity,
			DayStartEquityUSD: control.DayStartEquityUSD, HighWaterEquityUSD: control.HighWaterEquityUSD,
			OpenOptionOrders: openCount, ExistingPositionRiskUSD: riskInput.ExistingPositionRiskUSD, LockedOut: lockout,
		}
		selectedFound, selectedAllowed := false, false
		gateReceipts := make([]shadowRunnerCandidateReceipt, 0, len(report.Structures))
		var request broker.PaperOrderRequest
		var requestedRisk money.Decimal
		var selectedGate shadow.PaperRunnerGate
		for _, result := range report.Structures {
			candidate, reasons := shadowRunnerCandidateFrom(result)
			if len(positions) != 0 {
				reasons = appendReason(reasons, "existing_positions_unpriced")
			}
			if len(open) != 0 {
				reasons = appendReason(reasons, "existing_open_orders_unpriced")
			}
			if len(open) >= 50 {
				reasons = appendReason(reasons, "open_order_page_incomplete")
			}
			if result.ID == selection.structureID {
				selectedFound = true
				request, requestedRisk, err = buildPaperOrderRequest(result, selection.quantity, selection.limitPrice, reportRaw)
				if err == nil {
					candidate.MaximumLossUSD = requestedRisk
				} else {
					candidate.StructureValid = false
					reasons = appendReason(reasons, "paper_order_request_invalid")
				}
			}
			gate := shadow.EvaluatePaperRunnerGate(evaluationAt, gateState, limits, candidate)
			if len(reasons) != 0 {
				gate.Allowed = false
				gate.RiskStatus = "limit_exceeded"
				gate.Reasons = append(gate.Reasons, reasons...)
			}
			if result.ID == selection.structureID {
				selectedGate, selectedAllowed = gate, gate.Allowed
			}
			gateReceipts = append(gateReceipts, shadowRunnerCandidateReceipt{
				ID: result.ID, StructureStatus: result.Status, ChecksPassed: gate.Allowed,
				RiskStatus: gate.RiskStatus, CircuitBreakerStatus: gate.CircuitBreakerStatus,
				LockoutStatus: gate.LockoutStatus, MaximumLossUSD: candidateRiskPointer(candidate),
				DailyLossUSD: gate.DailyLossUSD, DrawdownPercent: gate.DrawdownPercent,
				ProjectedPositionRiskUSD: gate.ProjectedPositionRiskUSD, Reasons: append([]string(nil), gate.Reasons...),
			})
		}
		if !selectedFound {
			return shadow.ErrPaperRunnerControl
		}
		if !quoteSnapshotCurrent(report.Chain.AsOf, evaluationAt, limits.MaxQuoteAge) {
			selectedAllowed = false
			selectedGate.Allowed = false
			selectedGate.RiskStatus = "limit_exceeded"
			selectedGate.Reasons = appendReason(selectedGate.Reasons, "chain_snapshot_stale_or_future")
			for i := range gateReceipts {
				gateReceipts[i].ChecksPassed = false
				gateReceipts[i].RiskStatus = "limit_exceeded"
				gateReceipts[i].Reasons = appendReason(gateReceipts[i].Reasons, "chain_snapshot_stale_or_future")
			}
		}
		breakerTripped := !selectedAllowed && (containsRunnerReason(selectedGate.Reasons, "daily_loss_breaker_tripped") || containsRunnerReason(selectedGate.Reasons, "drawdown_breaker_tripped"))
		if breakerTripped {
			control.BreakerTripped = true
			control.LockoutLatched, control.LockoutReason = true, "breaker_tripped"
			control.UpdatedAt = evaluationAt
			if err := store.SaveExactPaperRunnerControl(control); err != nil {
				return err
			}
			selectedGate.LockoutStatus = "halted"
			for i := range gateReceipts {
				if gateReceipts[i].ID == selection.structureID {
					gateReceipts[i].LockoutStatus = "halted"
				}
			}
		}
		idempotency, err := shadowRunnerIdempotencyKey(reportRaw, riskRaw, gateReceipts)
		if err != nil {
			return err
		}
		observation, err := appendShadowRunnerObservationWithStore(store, reportRaw, idempotency, selectedGate.RiskStatus, selectedGate.CircuitBreakerStatus, evaluationAt)
		if err != nil {
			return err
		}
		receipt = shadowRunnerReceipt{
			DataBasis: "alpaca_paper_account_and_caller_supplied_market_inputs", Mode: "paper", EvaluatedAt: evaluationAt,
			OrderSubmitted: false, Interpretation: "paper_order_lifecycle; bounded risk gates apply",
			RiskStatus: selectedGate.RiskStatus, BreakerStatus: selectedGate.CircuitBreakerStatus,
			LockoutStatus: selectedGate.LockoutStatus, Candidates: gateReceipts,
			ObservationID: observation.ID, AlreadyPresent: observation.AlreadyPresent, RoundTripVerified: true,
			PaperEndpointVerified: true, OrderSubmissionState: "blocked_by_pretrade_gate",
		}
		if breakerTripped {
			if err := cancelAllOpenPaperOrders(ctx, client, open, store); err != nil {
				return err
			}
		}
		if !selectedAllowed || control.LockoutLatched || control.BreakerTripped {
			return nil
		}
		orderPath, err := paperOrderJournalPathForStore(request.ClientOrderID, store)
		if err != nil {
			return err
		}
		if _, statErr := os.Lstat(orderPath); statErr == nil {
			prior, err := broker.LoadPaperOrderReceipt(orderPath)
			if err != nil || prior.Request == nil || prior.Request.ClientOrderID != request.ClientOrderID {
				return broker.ErrPaperOrderJournal
			}
			var observed broker.PaperOrderReceipt
			if prior.Observation == nil {
				observed, err = client.ReconcileJournaled(ctx, orderPath, request.ClientOrderID)
			} else {
				observed, err = client.ObserveJournaled(ctx, orderPath)
			}
			if err != nil {
				return err
			}
			receipt.OrderSubmissionState, receipt.OrderClientOrderID, receipt.PaperOrder = "reconciled_existing_order", request.ClientOrderID, &observed
			receipt.OrderSubmitted = observed.AcknowledgmentRecorded
			return nil
		} else if !os.IsNotExist(statErr) {
			return broker.ErrPaperOrderJournal
		}
		finalAccount, err := client.ReadAccount(ctx)
		if err != nil {
			return err
		}
		accountReadAt := paperRunnerClockNow(now, evaluationAt)
		finalEquity, err := paperAccountEquity(finalAccount)
		if err != nil {
			return err
		}
		finalPositions, err := client.ReadPositions(ctx)
		if err != nil {
			return err
		}
		positionsReadAt := paperRunnerClockNow(now, evaluationAt)
		finalOpen, err := client.ListOpen(ctx)
		if err != nil {
			return err
		}
		openOrdersReadAt := paperRunnerClockNow(now, evaluationAt)
		finalAt := paperRunnerClockNow(now, evaluationAt)
		finalReasons := make([]string, 0, 4)
		// Even a sub-cent change can invalidate the evaluated loss boundary.
		if finalAccount.ID != control.AccountID || equity != finalEquity {
			finalReasons = appendReason(finalReasons, "final_preflight_account_changed")
		}
		if len(finalPositions) != 0 {
			finalReasons = appendReason(finalReasons, "final_preflight_positions_present")
		}
		if len(finalOpen) != 0 {
			finalReasons = appendReason(finalReasons, "final_preflight_open_orders")
		}
		if !riskInput.Healthy || riskInput.ObservedAt.After(finalAt) || finalAt.Sub(riskInput.ObservedAt) > limits.MaxStateAge ||
			!quoteSnapshotCurrent(report.Chain.AsOf, finalAt, limits.MaxQuoteAge) ||
			!paperRunnerControlFresh(control, control.AccountID, finalAt, limits.MaxStateAge) ||
			!paperSnapshotReadFresh(accountReadAt, finalAt, limits.MaxStateAge) ||
			!paperSnapshotReadFresh(positionsReadAt, finalAt, limits.MaxStateAge) ||
			!paperSnapshotReadFresh(openOrdersReadAt, finalAt, limits.MaxStateAge) {
			finalReasons = appendReason(finalReasons, "risk_state_stale_before_submit")
		}
		if len(finalReasons) != 0 {
			if err := blockPaperRunnerAtFinalPreflight(store, reportRaw, riskRaw, selection.structureID, gateReceipts, &selectedGate, &receipt, finalReasons, finalAt); err != nil {
				return err
			}
			return nil
		}
		control.ReconciliationPending, control.PendingClientOrderID = true, request.ClientOrderID
		control.UpdatedAt = finalAt
		if err := store.SaveExactPaperRunnerControl(control); err != nil {
			return err
		}
		submitAt := paperRunnerClockNow(now, finalAt)
		if riskInput.ObservedAt.After(submitAt) || submitAt.Sub(riskInput.ObservedAt) > limits.MaxStateAge ||
			!quoteSnapshotCurrent(report.Chain.AsOf, submitAt, limits.MaxQuoteAge) ||
			!paperRunnerControlFresh(control, control.AccountID, submitAt, limits.MaxStateAge) ||
			!paperSnapshotReadFresh(accountReadAt, submitAt, limits.MaxStateAge) ||
			!paperSnapshotReadFresh(positionsReadAt, submitAt, limits.MaxStateAge) ||
			!paperSnapshotReadFresh(openOrdersReadAt, submitAt, limits.MaxStateAge) {
			control.ReconciliationPending, control.PendingClientOrderID = false, ""
			control.UpdatedAt = submitAt
			if err := store.SaveExactPaperRunnerControl(control); err != nil {
				return err
			}
			if err := blockPaperRunnerAtFinalPreflight(store, reportRaw, riskRaw, selection.structureID, gateReceipts, &selectedGate, &receipt,
				[]string{"risk_state_stale_before_submit"}, submitAt); err != nil {
				return err
			}
			return nil
		}
		order, submitErr := client.SubmitJournaled(ctx, orderPath, request)
		if submitErr != nil {
			// A POST timeout is ambiguous. Reconcile only this client ID and never
			// send another POST from this path.
			order, err = client.ReconcileJournaled(ctx, orderPath, request.ClientOrderID)
			if err != nil {
				_ = store.LatchPaperRunnerLockout(submitAt, "reconciliation_unhealthy")
				return submitErr
			}
			receipt.OrderSubmissionState = "reconciled_after_ambiguous_submit"
		} else {
			receipt.OrderSubmissionState = "acknowledged"
		}
		receipt.OrderSubmitted, receipt.OrderClientOrderID, receipt.PaperOrder = order.AcknowledgmentRecorded, request.ClientOrderID, &order
		observed, observeErr := client.ObserveJournaled(ctx, orderPath)
		if observeErr == nil {
			receipt.PaperOrder = &observed
			control.ReconciliationPending, control.PendingClientOrderID = false, ""
			control.UpdatedAt = submitAt
			if err := store.SaveExactPaperRunnerControl(control); err != nil {
				return err
			}
			receipt.OrderSubmissionState = "status_observed"
		} else {
			receipt.OrderSubmissionState = "status_unavailable_reconciliation_pending"
			_ = store.LatchPaperRunnerLockout(submitAt, "reconciliation_unhealthy")
		}
		return nil
	})
	if err != nil {
		return runnerFailure(stderr, "paper_run_failed_closed")
	}
	return emitShadowRunnerReceipt(stdout, stderr, receipt)
}

func runnerPaperRiskSnapshotHealthy(state shadowRunnerRiskStateInput, paperEquity money.Decimal) bool {
	if !state.Healthy || !state.EquityUSD.Valid() || state.EquityUSD.Sign() <= 0 ||
		!state.DayStartEquityUSD.Valid() || state.DayStartEquityUSD.Sign() <= 0 ||
		!state.HighWaterEquityUSD.Valid() || state.HighWaterEquityUSD.Cmp(state.EquityUSD) < 0 ||
		state.HighWaterEquityUSD.Cmp(state.DayStartEquityUSD) < 0 || !state.ExistingPositionRiskUSD.Valid() || state.ExistingPositionRiskUSD.Sign() < 0 {
		return false
	}
	return paperEquityMatches(paperEquity, state.EquityUSD)
}

func paperRunnerClockNow(now func() time.Time, fallback time.Time) time.Time {
	if now == nil {
		return fallback.UTC()
	}
	return now().UTC()
}

func paperSnapshotReadFresh(observedAt, now time.Time, maxAge time.Duration) bool {
	return !observedAt.IsZero() && !observedAt.After(now) && now.Sub(observedAt) <= maxAge
}

func paperEquityMatches(before, after money.Decimal) bool {
	if !before.Valid() || !after.Valid() {
		return false
	}
	tolerance := before.Quo(money.Int(1000000))
	cent := money.Int(1).Quo(money.Int(100))
	if tolerance.Cmp(cent) < 0 {
		tolerance = cent
	}
	return before.Sub(after).Abs().Cmp(tolerance) <= 0
}

func blockPaperRunnerAtFinalPreflight(store *shadow.Store, reportRaw, riskRaw []byte, structureID string,
	candidates []shadowRunnerCandidateReceipt, selectedGate *shadow.PaperRunnerGate, receipt *shadowRunnerReceipt,
	reasons []string, at time.Time) error {
	if selectedGate == nil || receipt == nil || len(reasons) == 0 {
		return shadow.ErrPaperRunnerControl
	}
	status := "limit_exceeded"
	for _, reason := range reasons {
		if reason == "risk_state_stale_before_submit" {
			status = "unavailable"
			selectedGate.CircuitBreakerStatus = "unavailable"
			break
		}
	}
	selectedGate.Allowed = false
	selectedGate.RiskStatus = status
	for _, reason := range reasons {
		selectedGate.Reasons = appendReason(selectedGate.Reasons, reason)
	}
	for i := range candidates {
		if candidates[i].ID == structureID {
			candidates[i].ChecksPassed = false
			candidates[i].RiskStatus = status
			candidates[i].CircuitBreakerStatus = selectedGate.CircuitBreakerStatus
			candidates[i].Reasons = append([]string(nil), selectedGate.Reasons...)
		}
	}
	*receipt = shadowRunnerReceipt{
		DataBasis: receipt.DataBasis, Mode: receipt.Mode, EvaluatedAt: at,
		OrderSubmitted: false, Interpretation: receipt.Interpretation,
		RiskStatus: status, BreakerStatus: selectedGate.CircuitBreakerStatus,
		LockoutStatus: selectedGate.LockoutStatus, Candidates: candidates,
		RoundTripVerified: true, PaperEndpointVerified: receipt.PaperEndpointVerified,
		OrderSubmissionState: "blocked_final_preflight",
	}
	idempotency, err := shadowRunnerIdempotencyKey(reportRaw, riskRaw, candidates)
	if err != nil {
		return err
	}
	observation, err := appendShadowRunnerObservationWithStore(store, reportRaw, idempotency, status, selectedGate.CircuitBreakerStatus, at)
	if err != nil {
		return err
	}
	receipt.ObservationID, receipt.AlreadyPresent, receipt.RoundTripVerified = observation.ID, observation.AlreadyPresent, true
	return nil
}

func statusWord(halted bool) string {
	if halted {
		return "halted"
	}
	return "clear"
}

func containsRunnerReason(reasons []string, target string) bool {
	for _, reason := range reasons {
		if reason == target {
			return true
		}
	}
	return false
}

func runnerFailure(w interface{ Write([]byte) (int, error) }, code string) int {
	if w != nil {
		_, _ = w.Write([]byte("shadow-runner: " + code + "\n"))
	}
	return 1
}

func paperRunnerControlFresh(control shadow.ExactPaperRunnerControl, accountID string, now time.Time, maxAge time.Duration) bool {
	if !control.Initialized || control.AccountID != accountID || control.UpdatedAt.After(now) || now.Sub(control.UpdatedAt) > maxAge {
		return false
	}
	return true
}

func paperOpenOrderCount(open []broker.PaperOrderReceipt) (int, error) {
	if len(open) > 50 {
		return 0, fmt.Errorf("open order page incomplete")
	}
	return len(open), nil
}

func cancelOpenPaperOrders(ctx context.Context, client shadowRunnerPaperClient, open []broker.PaperOrderReceipt, store *shadow.Store) ([]broker.PaperOrderReceipt, error) {
	results := make([]broker.PaperOrderReceipt, 0, len(open))
	var failures []error
	for _, order := range open {
		if order.Observation == nil || store == nil {
			failures = append(failures, broker.ErrPaperOrderResponse)
			results = append(results, order)
			continue
		}
		result := order
		if !paperOrderStatusOpen(order.Observation.Status) {
			results = append(results, result)
			continue
		}
		path, err := paperOrderJournalPathForStore(order.Observation.ClientOrderID, store)
		if err != nil {
			failures = append(failures, err)
			results = append(results, order)
			continue
		}
		if _, statErr := os.Lstat(path); os.IsNotExist(statErr) {
			if err := broker.SavePaperOrderReceipt(path, order); err != nil {
				failures = append(failures, err)
				results = append(results, order)
				continue
			}
		} else if statErr != nil {
			failures = append(failures, broker.ErrPaperOrderJournal)
			results = append(results, order)
			continue
		} else {
			prior, err := broker.LoadPaperOrderReceipt(path)
			if err != nil || prior.Observation == nil || prior.Observation.OrderID != order.Observation.OrderID || prior.Observation.ClientOrderID != order.Observation.ClientOrderID {
				failures = append(failures, broker.ErrPaperOrderJournal)
				results = append(results, order)
				continue
			}
		}
		result, err = client.CancelJournaled(ctx, path)
		if err != nil {
			failures = append(failures, err)
			results = append(results, order)
			continue
		}
		for range 3 {
			if result.Observation == nil || !paperOrderStatusOpen(result.Observation.Status) {
				break
			}
			observed, err := client.ObserveJournaled(ctx, path)
			if err != nil || observed.Observation == nil {
				failures = append(failures, broker.ErrPaperOrderUnavailable)
				break
			}
			result = observed
			if !paperOrderStatusOpen(observed.Observation.Status) {
				break
			}
		}
		results = append(results, result)
	}
	return results, errors.Join(failures...)
}

const paperRunnerMaxKillSwitchPages = 100

// cancelAllOpenPaperOrders drains one bounded provider page at a time. Unlike
// new-order preflight, a full page is work to cancel, not a reason to stop.
func cancelAllOpenPaperOrders(ctx context.Context, client shadowRunnerPaperClient, open []broker.PaperOrderReceipt, store *shadow.Store) error {
	for page := 0; page < paperRunnerMaxKillSwitchPages; page++ {
		if len(open) == 0 {
			return nil
		}
		if len(open) > 50 {
			return shadow.ErrPaperRunnerControl
		}
		canceled, err := cancelOpenPaperOrders(ctx, client, open, store)
		if err != nil {
			return err
		}
		for _, order := range canceled {
			if order.Observation == nil || paperOrderStatusOpen(order.Observation.Status) {
				return shadow.ErrPaperRunnerControl
			}
		}
		open, err = client.ListOpen(ctx)
		if err != nil {
			return err
		}
	}
	if len(open) == 0 {
		return nil
	}
	return shadow.ErrPaperRunnerControl
}
