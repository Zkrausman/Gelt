package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

const paperRunnerAccountID = "11111111-2222-4333-8444-555555555555"
const paperRunnerOrderID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"

type runnerFakePaperClient struct {
	mu             sync.Mutex
	account        broker.PaperAccountSnapshot
	open           []broker.PaperOrderReceipt
	finalStatus    string
	ambiguous      bool
	cancelIssued   bool
	submitCalls    atomic.Int32
	reconcileCalls atomic.Int32
	observeCalls   atomic.Int32
	cancelCalls    atomic.Int32
	statusCalls    atomic.Int32
	listCalls      atomic.Int32
	positionReads  atomic.Int32
	positions      []broker.PaperPosition
	afterList      func(int32)
	lastError      string
}

func newRunnerFakePaperClient() *runnerFakePaperClient {
	return &runnerFakePaperClient{
		account:     broker.PaperAccountSnapshot{ID: paperRunnerAccountID, Status: "ACTIVE", Currency: "USD", Equity: "10000", OptionsApprovedLevel: 3},
		finalStatus: "filled",
	}
}

func (f *runnerFakePaperClient) ReadAccount(context.Context) (broker.PaperAccountSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.account, nil
}

func (f *runnerFakePaperClient) ListOpen(context.Context) ([]broker.PaperOrderReceipt, error) {
	call := f.listCalls.Add(1)
	f.mu.Lock()
	open := append([]broker.PaperOrderReceipt(nil), f.open...)
	hook := f.afterList
	f.mu.Unlock()
	if hook != nil {
		hook(call)
	}
	return open, nil
}

func (f *runnerFakePaperClient) ReadPositions(context.Context) ([]broker.PaperPosition, error) {
	f.positionReads.Add(1)
	return append([]broker.PaperPosition(nil), f.positions...), nil
}

func (f *runnerFakePaperClient) SubmitJournaled(_ context.Context, path string, request broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
	f.submitCalls.Add(1)
	intent := runnerRequestReceipt(request)
	if err := broker.SavePaperOrderReceipt(path, intent); err != nil {
		f.lastError = err.Error()
		return broker.PaperOrderReceipt{}, err
	}
	if f.ambiguous {
		return broker.PaperOrderReceipt{}, errors.New("mock timeout")
	}
	ack := runnerObservationReceipt(request, "new", 0)
	if err := broker.UpdatePaperOrderReceipt(path, intent, ack); err != nil {
		f.lastError = err.Error()
		return broker.PaperOrderReceipt{}, err
	}
	return ack, nil
}

func (f *runnerFakePaperClient) ReconcileJournaled(_ context.Context, path, clientOrderID string) (broker.PaperOrderReceipt, error) {
	f.reconcileCalls.Add(1)
	prior, err := broker.LoadPaperOrderReceipt(path)
	if err != nil || prior.Request == nil || prior.Request.ClientOrderID != clientOrderID {
		f.lastError = fmt.Sprintf("reconcile load/identity: %v", err)
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderJournal
	}
	if prior.Observation != nil {
		return prior, nil
	}
	next := runnerObservationReceipt(*prior.Request, f.finalStatus, prior.Request.Quantity)
	if f.finalStatus == "partially_filled" {
		next = runnerObservationReceipt(*prior.Request, f.finalStatus, 1)
	}
	if err := broker.UpdatePaperOrderReceipt(path, prior, next); err != nil {
		f.lastError = fmt.Sprintf("reconcile update: %v", err)
		return broker.PaperOrderReceipt{}, err
	}
	return next, nil
}

func (f *runnerFakePaperClient) ObserveJournaled(_ context.Context, path string) (broker.PaperOrderReceipt, error) {
	f.observeCalls.Add(1)
	prior, err := broker.LoadPaperOrderReceipt(path)
	if err != nil || prior.Request == nil && prior.Observation == nil {
		f.lastError = fmt.Sprintf("observe load: %v", err)
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderJournal
	}
	if prior.Request == nil {
		observed, err := f.GetStatus(context.Background(), prior.Observation.OrderID)
		if err != nil {
			return broker.PaperOrderReceipt{}, err
		}
		observed.CancelRequestAcknowledged = prior.CancelRequestAcknowledged
		if err := broker.UpdatePaperOrderReceipt(path, prior, observed); err != nil {
			return broker.PaperOrderReceipt{}, err
		}
		return observed, nil
	}
	if prior.Observation != nil && (prior.Observation.Status == f.finalStatus || prior.Observation.Status == "rejected") {
		return prior, nil
	}
	fills := prior.Request.Quantity
	switch f.finalStatus {
	case "partially_filled":
		fills = 1
	case "rejected":
		fills = 0
	}
	next := runnerObservationReceipt(*prior.Request, f.finalStatus, fills)
	if err := broker.UpdatePaperOrderReceipt(path, prior, next); err != nil {
		raw, _ := json.Marshal(next)
		_, _, roundTripErr := broker.RoundTripPaperOrderJournal(raw)
		f.lastError = fmt.Sprintf("observe update: %v roundtrip: %v data: %s", err, roundTripErr, raw)
		return broker.PaperOrderReceipt{}, err
	}
	return next, nil
}

func (f *runnerFakePaperClient) Cancel(_ context.Context, id string) (broker.PaperOrderReceipt, error) {
	f.cancelCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.open) == 0 || f.open[0].Observation == nil || f.open[0].Observation.OrderID != id {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderResponse
	}
	ack := runnerOpenOrderReceipt("pending_cancel", 0)
	ack.CancelRequestAcknowledged = true
	f.open = []broker.PaperOrderReceipt{ack}
	f.cancelIssued = true
	return ack, nil
}

func (f *runnerFakePaperClient) CancelJournaled(ctx context.Context, path string) (broker.PaperOrderReceipt, error) {
	prior, err := broker.LoadPaperOrderReceipt(path)
	if err != nil || prior.Observation == nil {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderJournal
	}
	ack, err := f.Cancel(ctx, prior.Observation.OrderID)
	if err != nil {
		return broker.PaperOrderReceipt{}, err
	}
	ack.Request = prior.Request
	if err := broker.UpdatePaperOrderReceipt(path, prior, ack); err != nil {
		return broker.PaperOrderReceipt{}, err
	}
	return ack, nil
}

func (f *runnerFakePaperClient) GetStatus(_ context.Context, id string) (broker.PaperOrderReceipt, error) {
	f.statusCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != paperRunnerOrderID {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderResponse
	}
	if !f.cancelIssued {
		if len(f.open) == 0 {
			return broker.PaperOrderReceipt{}, broker.ErrPaperOrderResponse
		}
		return f.open[0], nil
	}
	f.open, f.cancelIssued = nil, false
	return runnerOpenOrderReceipt("canceled", 0), nil
}

func runnerRequestReceipt(request broker.PaperOrderRequest) broker.PaperOrderReceipt {
	return broker.PaperOrderReceipt{Source: "ALPACA-PAPER-OBSERVATION", State: "REQUEST_RECORDED", RequestedQuantity: request.Quantity, Request: &request}
}

func runnerObservationReceipt(request broker.PaperOrderRequest, status string, filled int64) broker.PaperOrderReceipt {
	var average *money.Decimal
	if filled > 0 {
		value := request.LimitPrice
		average = &value
	}
	obs := broker.PaperOrderObservation{
		OrderID: paperRunnerOrderID, ClientOrderID: request.ClientOrderID, Status: status,
		Quantity: request.Quantity, FilledQuantity: filled, LimitPrice: request.LimitPrice,
		FilledAveragePrice: average, Legs: append([]broker.PaperOrderLeg(nil), request.Legs...),
	}
	p := broker.PaperOrderReceipt{
		Source: "ALPACA-PAPER-OBSERVATION", State: "ACKNOWLEDGMENT_RECORDED",
		RequestedQuantity: request.Quantity, AcknowledgmentRecorded: true,
		RecordedFillQuantity: filled, Request: &request, Observation: &obs,
	}
	if filled > 0 && filled < request.Quantity {
		p.State = "PARTIAL_FILL_RECORDED"
	}
	if filled == request.Quantity {
		p.State = "FULL_FILL_RECORDED"
	}
	return p
}

func runnerOpenOrderReceipt(status string, filled int64) broker.PaperOrderReceipt {
	request := broker.PaperOrderRequest{ClientOrderID: "existing-paper-order", Quantity: 1, LimitPrice: money.Int(1),
		Legs: []broker.PaperOrderLeg{{Symbol: "MOCK270115C00100000", Side: "buy", Ratio: 1, PositionIntent: "buy_to_open"}}}
	receipt := runnerObservationReceipt(request, status, filled)
	receipt.Request = nil
	return receipt
}

type runnerPagePaperClient struct {
	*runnerFakePaperClient
	mu                  sync.Mutex
	page                []broker.PaperOrderReceipt
	canceled            map[string]bool
	cancelFailClientIDs map[string]bool
	statusFailClientIDs map[string]bool
	pageCancels         atomic.Int32
	pageStatusGet       atomic.Int32
}

func (f *runnerPagePaperClient) ListOpen(context.Context) ([]broker.PaperOrderReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	open := make([]broker.PaperOrderReceipt, 0, len(f.page))
	for _, order := range f.page {
		if !f.canceled[order.Observation.OrderID] {
			open = append(open, order)
		}
	}
	return open, nil
}

func (f *runnerPagePaperClient) CancelJournaled(_ context.Context, path string) (broker.PaperOrderReceipt, error) {
	f.pageCancels.Add(1)
	prior, err := broker.LoadPaperOrderReceipt(path)
	if err != nil || prior.Observation == nil {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderJournal
	}
	if f.cancelFailClientIDs[prior.Observation.ClientOrderID] {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderUnavailable
	}
	observation := *prior.Observation
	observation.Status = "pending_cancel"
	ack := runnerExternalOrderReceipt(observation, true)
	if err := broker.UpdatePaperOrderReceipt(path, prior, ack); err != nil {
		return broker.PaperOrderReceipt{}, err
	}
	return ack, nil
}

func (f *runnerPagePaperClient) ObserveJournaled(_ context.Context, path string) (broker.PaperOrderReceipt, error) {
	f.pageStatusGet.Add(1)
	prior, err := broker.LoadPaperOrderReceipt(path)
	if err != nil || prior.Observation == nil {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderJournal
	}
	if f.statusFailClientIDs[prior.Observation.ClientOrderID] {
		return broker.PaperOrderReceipt{}, broker.ErrPaperOrderUnavailable
	}
	observation := *prior.Observation
	observation.Status = "canceled"
	next := runnerExternalOrderReceipt(observation, prior.CancelRequestAcknowledged)
	if err := broker.UpdatePaperOrderReceipt(path, prior, next); err != nil {
		return broker.PaperOrderReceipt{}, err
	}
	f.mu.Lock()
	f.canceled[observation.OrderID] = true
	f.mu.Unlock()
	return next, nil
}

func runnerExternalOrderReceipt(observation broker.PaperOrderObservation, cancelAcknowledged bool) broker.PaperOrderReceipt {
	receipt := broker.PaperOrderReceipt{
		Source: "ALPACA-PAPER-OBSERVATION", State: "ACKNOWLEDGMENT_RECORDED",
		RequestedQuantity: observation.Quantity, AcknowledgmentRecorded: true,
		RecordedFillQuantity: observation.FilledQuantity, Observation: &observation,
		CancelRequestAcknowledged: cancelAcknowledged,
	}
	if observation.FilledQuantity > 0 && observation.FilledQuantity < observation.Quantity {
		receipt.State = "PARTIAL_FILL_RECORDED"
	} else if observation.FilledQuantity == observation.Quantity {
		receipt.State = "FULL_FILL_RECORDED"
	}
	return receipt
}

func paperRunnerCommandFixture(t *testing.T, now time.Time, state shadowRunnerRiskStateInput, home string) []string {
	t.Helper()
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	definitions, err := json.Marshal(scanSpreadDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	args := writeShadowRunnerInputs(t, t.TempDir(), scanSpreadChainFixture(t, "", ""), definitions, state)
	return append(args, "--paper", "--confirm-paper", "--structure=vertical", "--quantity=1", "--limit-price=1.00")
}

func runnerControlStore(t *testing.T, home string, at time.Time, mutate func(*shadow.PaperRunnerControlState)) *shadow.Store {
	t.Helper()
	path := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	store := shadow.NewStore(path, "")
	state := shadow.PaperRunnerControlState{
		SchemaVersion: shadow.PaperRunnerControlSchemaVersion, Initialized: true,
		AccountID: paperRunnerAccountID, UpdatedAt: at.Add(-30 * time.Second).UTC(),
		SessionDate: "2026-12-07", DayStartEquityUSD: 10000, HighWaterEquityUSD: 10000,
	}
	if mutate != nil {
		mutate(&state)
	}
	if err := store.SavePaperRunnerControl(state); err != nil {
		t.Fatal(err)
	}
	return store
}

func runPaperRunnerFixture(t *testing.T, args []string, now time.Time, home string, client shadowRunnerPaperClient, base string) (int, shadowRunnerReceipt, string) {
	return runPaperRunnerFixtureWithClock(t, args, func() time.Time { return now }, home, client, base)
}

func runPaperRunnerFixtureWithClock(t *testing.T, args []string, now func() time.Time, home string, client shadowRunnerPaperClient, base string) (int, shadowRunnerReceipt, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	factoryCalls := 0
	factory := func(gotBase, key, secret string) (shadowRunnerPaperClient, error) {
		factoryCalls++
		if gotBase != base || key != "synthetic-key" || secret != "synthetic-secret" {
			return nil, broker.ErrPaperOrderConfig
		}
		return client, nil
	}
	getenv := func(name string) string {
		switch name {
		case "APCA_API_BASE_URL":
			return base
		case "APCA_API_KEY_ID":
			return "synthetic-key"
		case "APCA_API_SECRET_KEY":
			return "synthetic-secret"
		default:
			return ""
		}
	}
	storeFactory := func() (*shadow.Store, error) {
		return shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), ""), nil
	}
	code := runShadowRunnerAtWithDependencies(args, &out, &diagnostic, now, getenv, factory, storeFactory)
	var receipt shadowRunnerReceipt
	if out.Len() != 0 {
		if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
			t.Fatalf("decode receipt: %v: %s", err, out.String())
		}
	}
	if factoryCalls > 1 {
		t.Fatalf("paper client factory called %d times", factoryCalls)
	}
	return code, receipt, diagnostic.String()
}

func TestShadowRunnerPaperLifecycleFillPartialRejectionAndAmbiguousTimeout(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	for _, test := range []struct {
		name, finalStatus string
		ambiguous         bool
		wantFilled        int64
		wantReconciles    int32
	}{
		{"normal fill", "filled", false, 1, 0},
		{"partial fill", "partially_filled", false, 1, 0},
		{"rejection", "rejected", false, 0, 0},
		{"HTTP or network timeout reconciles", "filled", true, 1, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			state := validShadowRunnerState(now)
			if test.name == "daily loss breaker" {
				state.EquityUSD = money.Int(9700)
			}
			args := paperRunnerCommandFixture(t, now, state, home)
			if test.name == "partial fill" {
				for i := range args {
					if args[i] == "--quantity=1" {
						args[i] = "--quantity=2"
					}
				}
			}
			store := runnerControlStore(t, home, now, nil)
			_ = store
			client := newRunnerFakePaperClient()
			client.finalStatus, client.ambiguous = test.finalStatus, test.ambiguous
			code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
			if code != 0 || diagnostic != "" || !receipt.PaperEndpointVerified || !receipt.OrderSubmitted || receipt.PaperOrder == nil {
				t.Fatalf("code=%d diagnostic=%q receipt=%+v", code, diagnostic, receipt)
			}
			if receipt.PaperOrder.Observation == nil || receipt.PaperOrder.Observation.Status != test.finalStatus || receipt.PaperOrder.RecordedFillQuantity != test.wantFilled || client.submitCalls.Load() != 1 || client.reconcileCalls.Load() != test.wantReconciles {
				var status string
				if receipt.PaperOrder.Observation != nil {
					status = receipt.PaperOrder.Observation.Status
				}
				t.Fatalf("unexpected lifecycle: state=%s status=%s fill=%d observes=%d lastError=%s receipt=%+v submits=%d reconciles=%d", receipt.OrderSubmissionState, status, receipt.PaperOrder.RecordedFillQuantity, client.observeCalls.Load(), client.lastError, receipt.PaperOrder, client.submitCalls.Load(), client.reconcileCalls.Load())
			}
			control, err := store.LoadPaperRunnerControl()
			if err != nil || control.ReconciliationPending {
				t.Fatalf("unresolved control state: %+v err=%v", control, err)
			}
		})
	}
}

func TestShadowRunnerPaperBreakerAndLockoutBlockSubmission(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	for _, test := range []struct {
		name   string
		equity string
		locked bool
	}{
		{"daily loss breaker", "9700", false},
		{"persisted kill-switch lockout", "10000", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			state := validShadowRunnerState(now)
			if test.name == "daily loss breaker" {
				state.EquityUSD = money.Int(9700)
			}
			args := paperRunnerCommandFixture(t, now, state, home)
			store := runnerControlStore(t, home, now, func(control *shadow.PaperRunnerControlState) {
				control.LockoutLatched = test.locked
				if test.locked {
					control.LockoutReason = "operator_kill_switch"
				}
			})
			client := newRunnerFakePaperClient()
			client.account.Equity = test.equity
			if test.name == "daily loss breaker" {
				client.open = []broker.PaperOrderReceipt{runnerOpenOrderReceipt("new", 0)}
			}
			code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
			if code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 || !receipt.RoundTripVerified {
				t.Fatalf("unsafe or missing result: code=%d stderr=%q receipt=%+v submits=%d", code, diagnostic, receipt, client.submitCalls.Load())
			}
			control, err := store.LoadPaperRunnerControl()
			if err != nil {
				t.Fatal(err)
			}
			if test.name == "daily loss breaker" && (!control.BreakerTripped || !control.LockoutLatched || control.LockoutReason != "breaker_tripped") {
				t.Fatalf("breaker did not persist: %+v", control)
			}
			if test.name == "daily loss breaker" && (client.cancelCalls.Load() != 1 || client.statusCalls.Load() == 0) {
				t.Fatalf("breaker did not cancel and poll the existing order: cancel=%d status=%d", client.cancelCalls.Load(), client.statusCalls.Load())
			}
			if test.name == "daily loss breaker" {
				orderPath, err := store.PaperOrderJournalPath("existing-paper-order")
				if err != nil {
					t.Fatal(err)
				}
				orderReceipt, err := broker.LoadPaperOrderReceipt(orderPath)
				if err != nil || orderReceipt.Observation == nil || orderReceipt.Observation.Status != "canceled" || !orderReceipt.CancelRequestAcknowledged {
					t.Fatalf("breaker cancellation was not journaled: %+v err=%v", orderReceipt, err)
				}
			}
		})
	}
}

func TestShadowRunnerPaperPretradeQuoteOrderAndPositionCaps(t *testing.T) {
	baseNow := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	for _, test := range []struct {
		name       string
		now        time.Time
		mutateRisk func(*shadowRunnerRiskStateInput)
		mutateMock func(*runnerFakePaperClient)
		crossed    bool
	}{
		{"stale quote snapshot", baseNow.Add(30 * time.Minute), nil, nil, false},
		{"crossed selected quote", baseNow, nil, nil, true},
		{"open order cap from paper API", baseNow, nil, func(client *runnerFakePaperClient) {
			client.open = make([]broker.PaperOrderReceipt, 10)
			for i := range client.open {
				client.open[i] = runnerOpenOrderReceipt("new", 0)
			}
		}, false},
		{"existing position cap", baseNow, func(state *shadowRunnerRiskStateInput) { state.ExistingPositionRiskUSD = money.Int(9999) }, nil, false},
		{"risk snapshot equity mismatch", baseNow, func(state *shadowRunnerRiskStateInput) { state.EquityUSD = money.Int(9900) }, nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			state := validShadowRunnerState(test.now)
			if test.mutateRisk != nil {
				test.mutateRisk(&state)
			}
			args := paperRunnerCommandFixture(t, test.now, state, home)
			if test.crossed {
				if err := os.WriteFile(args[3], scanSpreadChainFixture(t, "MOCK270115C00100000", ""), 0600); err != nil {
					t.Fatal(err)
				}
			}
			store := runnerControlStore(t, home, test.now, nil)
			client := newRunnerFakePaperClient()
			if test.mutateMock != nil {
				test.mutateMock(client)
			}
			code, receipt, diagnostic := runPaperRunnerFixture(t, args, test.now, home, client, "https://paper-api.alpaca.markets")
			if code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 || !receipt.RoundTripVerified || len(receipt.Candidates) == 0 || receipt.Candidates[0].ChecksPassed {
				t.Fatalf("pretrade gate failed open: code=%d stderr=%q receipt=%+v submits=%d", code, diagnostic, receipt, client.submitCalls.Load())
			}
			if _, err := store.LoadShadowObservations(); err != nil {
				t.Fatalf("blocked evaluation was not journaled: %v", err)
			}
		})
	}
}

func TestShadowRunnerPaperKillSwitchCancelsOpenOrdersBeforeReturning(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	client := newRunnerFakePaperClient()
	client.open = []broker.PaperOrderReceipt{runnerOpenOrderReceipt("new", 0)}
	args := []string{"--paper", "--confirm-paper", "--kill-switch"}
	code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.LockoutStatus != "halted" || client.cancelCalls.Load() != 1 || client.statusCalls.Load() == 0 {
		t.Fatalf("kill switch did not cancel: code=%d stderr=%q receipt=%+v cancel=%d status=%d", code, diagnostic, receipt, client.cancelCalls.Load(), client.statusCalls.Load())
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	control, err := store.LoadPaperRunnerControl()
	if err != nil || !control.LockoutLatched || control.LockoutReason != "operator_kill_switch" {
		t.Fatalf("kill switch not durably latched: %+v err=%v", control, err)
	}
}

func TestShadowRunnerPaperKillSwitchPreservesBreakerAndCancels(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	client := newRunnerFakePaperClient()
	client.open = []broker.PaperOrderReceipt{runnerOpenOrderReceipt("new", 0)}
	store := runnerControlStore(t, home, now, func(control *shadow.PaperRunnerControlState) {
		control.BreakerTripped = true
		control.LockoutLatched = true
		control.LockoutReason = "breaker_tripped"
	})
	code, receipt, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--kill-switch"}, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.LockoutStatus != "halted" || receipt.BreakerStatus != "halted" || client.cancelCalls.Load() != 1 {
		t.Fatalf("kill switch failed with a latched breaker: code=%d stderr=%q receipt=%+v cancels=%d", code, diagnostic, receipt, client.cancelCalls.Load())
	}
	state, err := store.LoadPaperRunnerControl()
	if err != nil || !state.BreakerTripped || !state.LockoutLatched || state.LockoutReason != "breaker_tripped" {
		t.Fatalf("kill switch lost breaker state: %+v err=%v", state, err)
	}
}

func TestShadowRunnerPaperKillSwitchDrainsFullOpenOrderPage(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	client := &runnerPagePaperClient{runnerFakePaperClient: newRunnerFakePaperClient(), canceled: make(map[string]bool)}
	client.page = make([]broker.PaperOrderReceipt, 0, 50)
	for i := range 50 {
		request := broker.PaperOrderRequest{ClientOrderID: fmt.Sprintf("existing-page-%02d", i), Quantity: 1, LimitPrice: money.Int(1),
			Legs: []broker.PaperOrderLeg{{Symbol: "MOCK270115C00100000", Side: "buy", Ratio: 1, PositionIntent: "buy_to_open"}}}
		observation := runnerObservationReceipt(request, "new", 0).Observation
		observation.OrderID = fmt.Sprintf("aaaaaaaa-bbbb-4ccc-8ddd-%012x", i+1)
		observation.ClientOrderID = request.ClientOrderID
		client.page = append(client.page, runnerExternalOrderReceipt(*observation, false))
	}
	code, receipt, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--kill-switch"}, now, home, client, "https://paper-api.alpaca.markets")
	remaining, err := client.ListOpen(context.Background())
	if code != 0 || diagnostic != "" || receipt.LockoutStatus != "halted" || len(remaining) != 0 ||
		client.pageCancels.Load() != 50 || client.pageStatusGet.Load() != 50 {
		t.Fatalf("full page did not drain: code=%d stderr=%q remaining=%d cancels=%d status=%d err=%v receipt=%+v",
			code, diagnostic, len(remaining), client.pageCancels.Load(), client.pageStatusGet.Load(), err, receipt)
	}
}

func TestShadowRunnerPaperBreakerDrainsFullOpenOrderPage(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	state := validShadowRunnerState(now)
	state.EquityUSD = money.Int(9700)
	args := paperRunnerCommandFixture(t, now, state, home)
	store := runnerControlStore(t, home, now, nil)
	client := &runnerPagePaperClient{runnerFakePaperClient: newRunnerFakePaperClient(), canceled: make(map[string]bool)}
	client.account.Equity = "9700"
	client.page = make([]broker.PaperOrderReceipt, 0, 50)
	for i := range 50 {
		request := broker.PaperOrderRequest{ClientOrderID: fmt.Sprintf("breaker-page-%02d", i), Quantity: 1, LimitPrice: money.Int(1),
			Legs: []broker.PaperOrderLeg{{Symbol: "MOCK270115C00100000", Side: "buy", Ratio: 1, PositionIntent: "buy_to_open"}}}
		observation := runnerObservationReceipt(request, "new", 0).Observation
		observation.OrderID = fmt.Sprintf("bbbbbbbb-cccc-4ddd-8eee-%012x", i+1)
		observation.ClientOrderID = request.ClientOrderID
		client.page = append(client.page, runnerExternalOrderReceipt(*observation, false))
	}
	code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
	control, err := store.LoadPaperRunnerControl()
	if code != 0 || diagnostic != "" || receipt.OrderSubmitted || receipt.BreakerStatus != "halted" ||
		client.pageCancels.Load() != 50 || client.pageStatusGet.Load() != 50 || err != nil ||
		!control.BreakerTripped || !control.LockoutLatched || control.LockoutReason != "breaker_tripped" {
		t.Fatalf("full page bypassed breaker drain: code=%d stderr=%q receipt=%+v cancels=%d polls=%d control=%+v err=%v",
			code, diagnostic, receipt, client.pageCancels.Load(), client.pageStatusGet.Load(), control, err)
	}
}

func TestCancelOpenPaperOrdersAttemptsRemainingPageAfterErrors(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	client := &runnerPagePaperClient{
		runnerFakePaperClient: newRunnerFakePaperClient(),
		canceled:              make(map[string]bool),
		cancelFailClientIDs:   map[string]bool{"cancel-fails": true},
		statusFailClientIDs:   map[string]bool{"status-fails": true},
	}
	open := make([]broker.PaperOrderReceipt, 0, 3)
	for i, clientOrderID := range []string{"cancel-fails", "status-fails", "succeeds"} {
		request := broker.PaperOrderRequest{ClientOrderID: clientOrderID, Quantity: 1, LimitPrice: money.Int(1),
			Legs: []broker.PaperOrderLeg{{Symbol: "MOCK270115C00100000", Side: "buy", Ratio: 1, PositionIntent: "buy_to_open"}}}
		observation := runnerObservationReceipt(request, "new", 0).Observation
		observation.OrderID = fmt.Sprintf("cccccccc-dddd-4eee-8fff-%012x", i+1)
		observation.ClientOrderID = clientOrderID
		open = append(open, runnerExternalOrderReceipt(*observation, false))
	}
	results, err := cancelOpenPaperOrders(context.Background(), client, open, store)
	if err == nil || len(results) != len(open) || client.pageCancels.Load() != 3 || client.pageStatusGet.Load() != 2 {
		t.Fatalf("cancellation did not continue across the page: results=%d err=%v cancels=%d polls=%d",
			len(results), err, client.pageCancels.Load(), client.pageStatusGet.Load())
	}
	if results[0].Observation == nil || results[0].Observation.Status != "new" ||
		results[1].Observation == nil || results[1].Observation.Status != "pending_cancel" ||
		results[2].Observation == nil || results[2].Observation.Status != "canceled" {
		t.Fatalf("mixed cancellation results lost their observed states: %+v", results)
	}
}

func TestShadowRunnerPaperReadsBrokerPositionsBeforeApplyingPositionCap(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	state := validShadowRunnerState(now)
	state.ExistingPositionRiskUSD = money.Int(0) // The caller snapshot understates the account.
	args := paperRunnerCommandFixture(t, now, state, home)
	runnerControlStore(t, home, now, nil)
	client := newRunnerFakePaperClient()
	client.positions = []broker.PaperPosition{{Symbol: "MOCK270115C00100000", AssetClass: "us_option", Quantity: -1, Side: "short"}}
	code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
	if client.positionReads.Load() == 0 || code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 {
		t.Fatalf("position cap trusted caller understatement: reads=%d code=%d stderr=%q receipt=%+v submits=%d", client.positionReads.Load(), code, diagnostic, receipt, client.submitCalls.Load())
	}
}

func TestShadowRunnerPaperBlocksAdditionalOrderWithUnpricedOpenOrderExposure(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	state := validShadowRunnerState(now)
	state.Limits.MaxOpenOrders = 10
	state.ExistingPositionRiskUSD = money.Int(0)
	args := paperRunnerCommandFixture(t, now, state, home)
	runnerControlStore(t, home, now, nil)
	client := newRunnerFakePaperClient()
	client.open = []broker.PaperOrderReceipt{runnerOpenOrderReceipt("new", 0)}
	code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 ||
		len(receipt.Candidates) == 0 || !containsRunnerReason(receipt.Candidates[0].Reasons, "existing_open_orders_unpriced") {
		t.Fatalf("new order ignored existing open-order exposure: code=%d stderr=%q receipt=%+v submits=%d", code, diagnostic, receipt, client.submitCalls.Load())
	}
}

func TestShadowRunnerPaperRechecksOpenOrdersImmediatelyBeforeSubmit(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	state := validShadowRunnerState(now)
	args := paperRunnerCommandFixture(t, now, state, home)
	runnerControlStore(t, home, now, nil)
	client := newRunnerFakePaperClient()
	client.afterList = func(call int32) {
		if call == 1 {
			client.mu.Lock()
			client.open = []broker.PaperOrderReceipt{runnerOpenOrderReceipt("new", 0)}
			client.mu.Unlock()
		}
	}
	code, receipt, diagnostic := runPaperRunnerFixture(t, args, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 ||
		len(receipt.Candidates) == 0 || !containsRunnerReason(receipt.Candidates[0].Reasons, "final_preflight_open_orders") {
		t.Fatalf("new open order raced the preflight: code=%d stderr=%q receipt=%+v submits=%d", code, diagnostic, receipt, client.submitCalls.Load())
	}
}

func TestShadowRunnerPaperRechecksRiskAndQuoteAgeBeforeSubmit(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	state := validShadowRunnerState(now)
	args := paperRunnerCommandFixture(t, now, state, home)
	runnerControlStore(t, home, now, nil)
	client := newRunnerFakePaperClient()
	var calls atomic.Int32
	clock := func() time.Time {
		if calls.Add(1) <= 2 {
			return now
		}
		return now.Add(time.Hour)
	}
	code, receipt, diagnostic := runPaperRunnerFixtureWithClock(t, args, clock, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 ||
		len(receipt.Candidates) == 0 || !containsRunnerReason(receipt.Candidates[0].Reasons, "risk_state_stale_before_submit") {
		t.Fatalf("paper inputs expired before submit without a recheck: code=%d stderr=%q receipt=%+v submits=%d clockCalls=%d",
			code, diagnostic, receipt, client.submitCalls.Load(), calls.Load())
	}
}

func TestShadowRunnerPaperRiskLockoutPersistsAcrossInputChanges(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	client := newRunnerFakePaperClient()
	locked := validShadowRunnerState(now)
	locked.LockedOut = true
	firstArgs := paperRunnerCommandFixture(t, now, locked, home)
	store := runnerControlStore(t, home, now, nil)
	code, first, diagnostic := runPaperRunnerFixture(t, firstArgs, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || first.OrderSubmitted || client.submitCalls.Load() != 0 {
		t.Fatalf("locked input did not halt: code=%d stderr=%q receipt=%+v submits=%d", code, diagnostic, first, client.submitCalls.Load())
	}
	control, err := store.LoadPaperRunnerControl()
	if err != nil || !control.LockoutLatched {
		t.Fatalf("risk lockout was not durably latched: %+v err=%v", control, err)
	}
	unlocked := validShadowRunnerState(now)
	secondArgs := paperRunnerCommandFixture(t, now, unlocked, home)
	code, second, diagnostic := runPaperRunnerFixture(t, secondArgs, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || second.OrderSubmitted || client.submitCalls.Load() != 0 {
		t.Fatalf("cleared caller flag bypassed durable risk lockout: code=%d stderr=%q receipt=%+v submits=%d", code, diagnostic, second, client.submitCalls.Load())
	}
}

func TestShadowRunnerPaperInitializePersistsRiskLockout(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	locked := validShadowRunnerState(now)
	locked.LockedOut = true
	initArgs := paperRunnerCommandFixture(t, now, locked, home)
	parsed, err := parseShadowRunnerArgs(initArgs)
	if err != nil {
		t.Fatal(err)
	}
	riskPath := parsed.paths[2]
	client := newRunnerFakePaperClient()
	code, receipt, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--initialize-paper-state", riskPath}, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.OrderSubmitted || client.submitCalls.Load() != 0 {
		t.Fatalf("initialization unexpectedly submitted an order: code=%d stderr=%q receipt=%+v", code, diagnostic, receipt)
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	control, err := store.LoadPaperRunnerControl()
	if err != nil || !control.LockoutLatched || control.LockoutReason != "risk_state_lockout" {
		t.Fatalf("initialization did not persist risk lockout: %+v err=%v", control, err)
	}
	clearInput := validShadowRunnerState(now)
	clearArgs := paperRunnerCommandFixture(t, now, clearInput, home)
	code, cleared, diagnostic := runPaperRunnerFixture(t, clearArgs, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || cleared.OrderSubmitted || client.submitCalls.Load() != 0 {
		t.Fatalf("later unlocked input bypassed initialization lockout: code=%d stderr=%q receipt=%+v", code, diagnostic, cleared)
	}
}

func TestShadowRunnerPaperInitializePreservesPriorKillSwitch(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	stateArgs := writeShadowRunnerInputs(t, t.TempDir(), scanSpreadChainFixture(t, "", ""), mustJSON(t, scanSpreadDefinitions()), validShadowRunnerState(now))
	statePath := stateArgs[len(stateArgs)-1]
	client := newRunnerFakePaperClient()
	code, halted, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--kill-switch"}, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || halted.LockoutStatus != "halted" {
		t.Fatalf("pre-initialization kill switch failed: code=%d stderr=%q receipt=%+v", code, diagnostic, halted)
	}
	code, initialized, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--initialize-paper-state", statePath}, now, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || initialized.LockoutStatus != "halted" || initialized.OrderSubmitted {
		t.Fatalf("baseline did not preserve operator lockout: code=%d stderr=%q receipt=%+v", code, diagnostic, initialized)
	}
	store := shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), "")
	control, err := store.LoadPaperRunnerControl()
	if err != nil || !control.Initialized || !control.LockoutLatched || control.LockoutReason != "operator_kill_switch" || control.DayStartEquityUSD != 10000 {
		t.Fatalf("baseline state lost lockout or equity: %+v err=%v", control, err)
	}
}

func TestShadowRunnerPaperBreakerResetRequiresNextSessionAndNoOrders(t *testing.T) {
	prior := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	next := prior.Add(24 * time.Hour)
	home := filepath.Join(t.TempDir(), "home")
	store := runnerControlStore(t, home, prior, func(control *shadow.PaperRunnerControlState) {
		control.BreakerTripped = true
		control.LockoutLatched = true
		control.LockoutReason = "breaker_tripped"
	})
	client := newRunnerFakePaperClient()
	args := []string{"--paper", "--confirm-paper", "--reset-paper-breaker"}
	code, _, diagnostic := runPaperRunnerFixture(t, args, prior.Add(time.Hour), home, client, "https://paper-api.alpaca.markets")
	if code == 0 || diagnostic == "" {
		t.Fatal("breaker reset was allowed in the same session")
	}
	code, receipt, diagnostic := runPaperRunnerFixture(t, args, next, home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || receipt.BreakerStatus != "clear" || receipt.LockoutStatus != "halted" || receipt.OrderSubmitted {
		t.Fatalf("next-session reset failed: code=%d stderr=%q receipt=%+v", code, diagnostic, receipt)
	}
	control, err := store.LoadPaperRunnerControl()
	if err != nil || control.BreakerTripped || control.OperatorKillSwitchLatched == nil || !*control.OperatorKillSwitchLatched ||
		!control.LockoutLatched || control.LockoutReason != "operator_kill_switch" || control.SessionDate != "2026-12-08" || control.DayStartEquityUSD != 10000 {
		t.Fatalf("breaker reset state invalid: %+v err=%v", control, err)
	}
	code, cleared, diagnostic := runPaperRunnerFixture(t, []string{"--paper", "--confirm-paper", "--clear-kill-switch"}, next.Add(time.Minute), home, client, "https://paper-api.alpaca.markets")
	if code != 0 || diagnostic != "" || cleared.LockoutStatus != "clear" || cleared.OrderSubmitted {
		t.Fatalf("legacy breaker lockout did not require and accept an explicit operator clear: code=%d diagnostic=%q receipt=%+v", code, diagnostic, cleared)
	}
}

func TestShadowRunnerPaperRejectsNonPaperEndpointBeforeFactory(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	args := paperRunnerCommandFixture(t, now, validShadowRunnerState(now), home)
	var out, diagnostic bytes.Buffer
	factoryCalls := 0
	code := runShadowRunnerAtWithDependencies(args, &out, &diagnostic, func() time.Time { return now }, func(name string) string {
		switch name {
		case "APCA_API_BASE_URL":
			return "https://api.alpaca.markets"
		case "APCA_API_KEY_ID":
			return "DO_NOT_ECHO_KEY"
		case "APCA_API_SECRET_KEY":
			return "DO_NOT_ECHO_SECRET"
		default:
			return ""
		}
	}, func(string, string, string) (shadowRunnerPaperClient, error) {
		factoryCalls++
		return newRunnerFakePaperClient(), nil
	}, func() (*shadow.Store, error) { return nil, fmt.Errorf("must not access state") })
	if code == 0 || factoryCalls != 0 || out.Len() != 0 || strings.Contains(diagnostic.String(), "DO_NOT_ECHO") {
		t.Fatalf("non-paper URL not rejected safely: code=%d calls=%d stdout=%q stderr=%q", code, factoryCalls, out.String(), diagnostic.String())
	}
}

func TestShadowRunnerPaperConcurrentInvocationsSubmitOnce(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 30, 0, time.UTC)
	home := filepath.Join(t.TempDir(), "home")
	args := paperRunnerCommandFixture(t, now, validShadowRunnerState(now), home)
	store := runnerControlStore(t, home, now, nil)
	client := newRunnerFakePaperClient()
	var wait sync.WaitGroup
	var failures atomic.Int32
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			var out, diagnostic bytes.Buffer
			factory := func(base, key, secret string) (shadowRunnerPaperClient, error) {
				return client, nil
			}
			getenv := func(name string) string {
				switch name {
				case "APCA_API_BASE_URL":
					return "https://paper-api.alpaca.markets"
				case "APCA_API_KEY_ID":
					return "synthetic-key"
				case "APCA_API_SECRET_KEY":
					return "synthetic-secret"
				default:
					return ""
				}
			}
			storeFactory := func() (*shadow.Store, error) {
				return shadow.NewStore(filepath.Join(home, ".gelt", "journals", "shadow_journal.json"), ""), nil
			}
			if code := runShadowRunnerAtWithDependencies(args, &out, &diagnostic, func() time.Time { return now }, getenv, factory, storeFactory); code != 0 || diagnostic.Len() != 0 {
				failures.Add(1)
			}
		}()
	}
	wait.Wait()
	if failures.Load() != 0 || client.submitCalls.Load() != 1 {
		t.Fatalf("concurrent runs failures=%d submits=%d", failures.Load(), client.submitCalls.Load())
	}
	if _, err := store.LoadPaperRunnerControl(); err != nil {
		t.Fatalf("control state disappeared: %v", err)
	}
}

func TestBuildPaperOrderRiskScalesByQuantityAndLimitSlippage(t *testing.T) {
	result := scanSpreadResult{
		ID: "sample", Status: "analyzed", runnerRisk: runnerPayoff{loss: money.Int(400), netPremium: money.Int(100)}, Legs: []scanSpreadLegResult{
			{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100, Midpoint: float64Pointer(2)},
			{Symbol: "MOCK270115C00105000", Quantity: -1, Multiplier: 100, Midpoint: float64Pointer(1)},
		},
		ExpirationPayoff: &scanSpreadPayoff{MaxLossPnl: scanSpreadPayoffLimit{Value: -400}},
	}
	_, riskUSD, err := buildPaperOrderRequest(result, 2, money.MustParse("1.50"), []byte(`{"sample":true}`))
	if err != nil || riskUSD != money.Int(900) {
		t.Fatalf("risk was not scaled with limit slippage: risk=%v err=%v", riskUSD, err)
	}
}

func float64Pointer(value float64) *float64 { return &value }

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRunnerUsesRawQuoteDigits(t *testing.T) {
	raw := []byte(`{"snapshots":{"MOCK270115C00100000":{"latestQuote":{"bp":0.9,"ap":1.10000000000000000002}}}}`)
	results := []scanSpreadResult{{Status: "analyzed", ExpirationPayoff: &scanSpreadPayoff{}, Legs: []scanSpreadLegResult{{Symbol: "MOCK270115C00100000", Quantity: 1, Multiplier: 100}}}}
	if err := attachRunnerPayoffs(raw, results); err != nil {
		t.Fatal(err)
	}
	if results[0].runnerRisk.loss.String() != "100.000000000000000001" {
		t.Fatal(results[0].runnerRisk.loss)
	}
}
