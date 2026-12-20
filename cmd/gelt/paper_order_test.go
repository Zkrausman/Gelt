package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

func TestPaperOrderCLIGate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(`{"client_order_id":"test-id","quantity":1,"limit_price":1.25,"legs":[{"symbol":"DEMO270115C00100000","side":"buy","ratio":1,"position_intent":"buy_to_open"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args          []string
		want          int
		expectedCalls int
	}{
		{[]string{path}, 0, 0},
		{[]string{"--dry-run", path}, 0, 0},
		{[]string{"--submit-paper", path}, 1, 0},
		{[]string{"--confirm-paper", path}, 1, 0},
		{[]string{"--submit-paper", "--confirm-paper", path}, 1, 0},
		{[]string{"--submit-paper", "--confirm-paper", path, "journal.json"}, 0, 1},
		{[]string{"--dry-run", "--submit-paper", "--confirm-paper", path, "journal.json"}, 1, 0},
	} {
		var out, diag bytes.Buffer
		calls, envReads := 0, 0
		code := runPaperOrderCommand(context.Background(), tc.args, &out, &diag, func(string) string { envReads++; return "fake" }, func(_ context.Context, _, _, _, j string, r broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
			calls++
			if j != "journal.json" || r.ClientOrderID != "test-id" {
				t.Error("wrong request")
			}
			return broker.PaperOrderReceipt{}, nil
		})
		if code != tc.want || calls != tc.expectedCalls || envReads != tc.expectedCalls*3 {
			t.Fatalf("%v: code=%d calls=%d env reads=%d", tc.args, code, calls, envReads)
		}
		if code == 0 && calls == 0 && !strings.Contains(out.String(), "DRY-RUN-NOT-SUBMITTED") {
			t.Fatal("dry-run not labeled")
		}
	}
	for _, args := range [][]string{{"help", "paper-order"}, {"paper-order", "--help"}} {
		var out, diag bytes.Buffer
		if ok, code := runOfflineHelp(args, &out, &diag); !ok || code != 0 || !strings.Contains(out.String(), "--confirm-paper") {
			t.Fatal("help missing")
		}
	}
}

type paperOrderLifecycleTestDouble struct {
	status, reconcile, cancel int
	receipt                   broker.PaperOrderReceipt
}

func (p *paperOrderLifecycleTestDouble) SubmitJournaled(context.Context, string, broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
	return p.receipt, nil
}
func (p *paperOrderLifecycleTestDouble) ObserveJournaled(context.Context, string) (broker.PaperOrderReceipt, error) {
	p.status++
	return p.receipt, nil
}
func (p *paperOrderLifecycleTestDouble) ReconcileJournaled(context.Context, string, string) (broker.PaperOrderReceipt, error) {
	p.reconcile++
	return p.receipt, nil
}
func (p *paperOrderLifecycleTestDouble) CancelJournaled(context.Context, string) (broker.PaperOrderReceipt, error) {
	p.cancel++
	return p.receipt, nil
}

func TestPaperOrderCLILifecycleCommandsUseExistingJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "order.json")
	request := broker.PaperOrderRequest{ClientOrderID: "lifecycle-id", Quantity: 1, LimitPrice: money.Int(1),
		Legs: []broker.PaperOrderLeg{{Symbol: "DEMO270115C00100000", Side: "buy", Ratio: 1, PositionIntent: "buy_to_open"}}}
	intent := broker.PaperOrderReceipt{Source: "ALPACA-PAPER-OBSERVATION", State: "REQUEST_RECORDED", RequestedQuantity: 1, Request: &request}
	if err := broker.SavePaperOrderReceipt(path, intent); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		operation string
		want      string
	}{
		{"--status-paper", "status"},
		{"--reconcile-paper", "reconcile"},
		{"--cancel-paper", "cancel"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			lifecycle := &paperOrderLifecycleTestDouble{receipt: intent}
			if tc.want == "cancel" {
				canceled := runnerObservationReceipt(request, "canceled", 0)
				canceled.CancelRequestAcknowledged = true
				lifecycle.receipt = canceled
			}
			reads := 0
			var out, diagnostic bytes.Buffer
			code := runPaperOrderCommandWithLifecycle(context.Background(), []string{tc.operation, "--confirm-paper", path}, &out, &diagnostic,
				func(name string) string {
					reads++
					switch name {
					case "APCA_API_BASE_URL":
						return "https://paper-api.alpaca.markets"
					case "APCA_API_KEY_ID":
						return "synthetic-key"
					default:
						return "synthetic-secret"
					}
				}, nil, func(base, key, secret string) (paperOrderLifecycle, error) {
					if base != "https://paper-api.alpaca.markets" || key != "synthetic-key" || secret != "synthetic-secret" {
						t.Fatal("wrong environment values passed to lifecycle factory")
					}
					return lifecycle, nil
				})
			if code != 0 || diagnostic.Len() != 0 || reads != 3 || out.Len() == 0 {
				t.Fatalf("code=%d stderr=%q reads=%d stdout=%q", code, diagnostic.String(), reads, out.String())
			}
			switch tc.want {
			case "status":
				if lifecycle.status != 1 || lifecycle.reconcile != 0 || lifecycle.cancel != 0 {
					t.Fatalf("wrong status dispatch: %+v", lifecycle)
				}
			case "reconcile":
				if lifecycle.status != 0 || lifecycle.reconcile != 1 || lifecycle.cancel != 0 {
					t.Fatalf("wrong reconcile dispatch: %+v", lifecycle)
				}
			case "cancel":
				if lifecycle.status != 0 || lifecycle.reconcile != 0 || lifecycle.cancel != 1 {
					t.Fatalf("wrong cancel dispatch: %+v", lifecycle)
				}
			}
		})
	}
}

func TestPaperOrderCLICancelFailsWhileOrderRemainsOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "order.json")
	request := broker.PaperOrderRequest{ClientOrderID: "cancel-pending-id", Quantity: 1, LimitPrice: money.Int(1),
		Legs: []broker.PaperOrderLeg{{Symbol: "DEMO270115C00100000", Side: "buy", Ratio: 1, PositionIntent: "buy_to_open"}}}
	intent := broker.PaperOrderReceipt{Source: "ALPACA-PAPER-OBSERVATION", State: "REQUEST_RECORDED", RequestedQuantity: 1, Request: &request}
	if err := broker.SavePaperOrderReceipt(path, intent); err != nil {
		t.Fatal(err)
	}
	pending := runnerObservationReceipt(request, "pending_cancel", 0)
	pending.CancelRequestAcknowledged = true
	lifecycle := &paperOrderLifecycleTestDouble{receipt: pending}
	var out, diagnostic bytes.Buffer
	code := runPaperOrderCommandWithLifecycle(context.Background(), []string{"--cancel-paper", "--confirm-paper", path}, &out, &diagnostic,
		func(name string) string {
			switch name {
			case "APCA_API_BASE_URL":
				return "https://paper-api.alpaca.markets"
			case "APCA_API_KEY_ID":
				return "synthetic-key"
			default:
				return "synthetic-secret"
			}
		}, nil, func(string, string, string) (paperOrderLifecycle, error) { return lifecycle, nil })
	if code == 0 || lifecycle.status != 3 || out.Len() != 0 || diagnostic.Len() == 0 {
		t.Fatalf("pending cancellation reported success: code=%d polls=%d stdout=%q stderr=%q", code, lifecycle.status, out.String(), diagnostic.String())
	}
}

func TestPaperOrderPaperLifecycleSharesRunnerLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journals", "shadow_journal.json")
	store := shadow.NewStore(path, "")
	locked := make(chan struct{})
	release := make(chan struct{})
	lockResult := make(chan error, 1)
	go func() {
		lockResult <- store.WithPaperRunnerLock(func() error {
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	var wait sync.WaitGroup
	wait.Add(1)
	completed := make(chan int, 1)
	go func() {
		defer wait.Done()
		completed <- runPaperOrderWithStateLock([]string{"--submit-paper", "--confirm-paper"}, func() (*shadow.Store, error) {
			return shadow.NewStore(path, ""), nil
		}, nil, func() int { return 0 })
	}()
	select {
	case <-completed:
		close(release)
		t.Fatal("paper-order lifecycle bypassed the shared runner lock")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if code := <-completed; code != 0 {
		t.Fatalf("locked lifecycle returned %d", code)
	}
	wait.Wait()
	if err := <-lockResult; err != nil {
		t.Fatal(err)
	}
}
