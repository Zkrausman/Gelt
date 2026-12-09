package main

import (
	"context"
	"encoding/json"
	"io"
	"os"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

const paperOrderHelp = `Usage: gelt paper-order [--dry-run] REQUEST.json
       gelt paper-order --submit-paper --confirm-paper REQUEST.json JOURNAL.json
       gelt paper-order --status-paper --confirm-paper JOURNAL.json
       gelt paper-order --reconcile-paper --confirm-paper JOURNAL.json
       gelt paper-order --cancel-paper --confirm-paper JOURNAL.json

REQUEST.json: client_order_id, quantity, limit_price, legs (symbol, side,
ratio, position_intent). Day limit orders only; one to four option legs.
Dry-run validates and displays intent without reading credentials or contacting
a provider. Explicit lifecycle operations require --confirm-paper, exact
https://paper-api.alpaca.markets configuration, and APCA credentials. Status
polls the journaled broker order, reconcile performs GetByClientOrderID only,
and cancel confirms terminal status after requesting cancellation. On
ambiguity, reconcile the same client order ID; do not submit a new ID.
`

type paperOrderSubmit func(context.Context, string, string, string, string, broker.PaperOrderRequest) (broker.PaperOrderReceipt, error)

type paperOrderLifecycle interface {
	SubmitJournaled(context.Context, string, broker.PaperOrderRequest) (broker.PaperOrderReceipt, error)
	ObserveJournaled(context.Context, string) (broker.PaperOrderReceipt, error)
	ReconcileJournaled(context.Context, string, string) (broker.PaperOrderReceipt, error)
	CancelJournaled(context.Context, string) (broker.PaperOrderReceipt, error)
}

type paperOrderLifecycleFactory func(string, string, string) (paperOrderLifecycle, error)

func newPaperOrderLifecycle(base, key, secret string) (paperOrderLifecycle, error) {
	return broker.NewPaperOrderAdapter(base, key, secret)
}

func paperOrderStatusOpen(status string) bool {
	switch status {
	case "new", "accepted", "pending_new", "partially_filled", "pending_cancel", "pending_replace", "accepted_for_bidding", "held", "stopped", "suspended", "calculated", "done_for_day":
		return true
	default:
		return false
	}
}

func paperOrderStatusTerminal(status string) bool {
	switch status {
	case "filled", "canceled", "expired", "rejected", "replaced":
		return true
	default:
		return false
	}
}

func submitPaperOrder(ctx context.Context, base, key, secret, path string, r broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
	a, err := broker.NewPaperOrderAdapter(base, key, secret)
	if err != nil {
		return broker.PaperOrderReceipt{}, err
	}
	return a.SubmitJournaled(ctx, path, r)
}

func runPaperOrder(args []string, out, diagnostic io.Writer) int {
	return runPaperOrderWithStateLock(args, defaultPaperRunnerStore, diagnostic, func() int {
		return runPaperOrderCommandWithLifecycle(context.Background(), args, out, diagnostic, os.Getenv, submitPaperOrder, newPaperOrderLifecycle)
	})
}

func paperOrderNeedsRunnerLock(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "--submit-paper", "--status-paper", "--reconcile-paper", "--cancel-paper":
		return true
	default:
		return false
	}
}

func runPaperOrderWithStateLock(args []string, storeFactory func() (*shadow.Store, error), diagnostic io.Writer, run func() int) int {
	if run == nil {
		return 1
	}
	if !paperOrderNeedsRunnerLock(args) {
		return run()
	}
	store, err := paperRunnerStoreFromFactory(storeFactory)
	if err != nil {
		if diagnostic != nil {
			_, _ = io.WriteString(diagnostic, "paper-order: paper_state_unavailable\n")
		}
		return 1
	}
	code := 1
	err = store.WithPaperRunnerLock(func() error {
		code = run()
		return nil
	})
	if err != nil {
		if diagnostic != nil {
			_, _ = io.WriteString(diagnostic, "paper-order: paper_state_unavailable\n")
		}
		return 1
	}
	return code
}

func runPaperOrderCommand(ctx context.Context, args []string, out, diagnostic io.Writer, getenv func(string) string, submit paperOrderSubmit) int {
	return runPaperOrderCommandWithLifecycle(ctx, args, out, diagnostic, getenv, submit, nil)
}

func runPaperOrderCommandWithLifecycle(ctx context.Context, args []string, out, diagnostic io.Writer, getenv func(string) string, submit paperOrderSubmit, lifecycleFactory paperOrderLifecycleFactory) int {
	fail := func(code string) int {
		if diagnostic != nil {
			_, _ = io.WriteString(diagnostic, "paper-order: "+code+"\n")
		}
		return 1
	}
	if out == nil {
		return fail("output_error")
	}
	var input, journal, operation string
	enabled := false
	switch {
	case len(args) == 1:
		input = args[0]
	case len(args) == 2 && args[0] == "--dry-run":
		input = args[1]
	case len(args) == 4 && args[0] == "--submit-paper" && args[1] == "--confirm-paper":
		input, journal, enabled = args[2], args[3], true
	case len(args) == 3 && args[1] == "--confirm-paper" && (args[0] == "--status-paper" || args[0] == "--reconcile-paper" || args[0] == "--cancel-paper"):
		journal, operation, enabled = args[2], args[0], true
	default:
		return fail("invalid_arguments")
	}
	var result any
	var raw []byte
	var err error
	if operation != "" {
		if lifecycleFactory == nil {
			return fail("lifecycle_unavailable")
		}
		lifecycle, err := lifecycleFactory(getenv("APCA_API_BASE_URL"), getenv("APCA_API_KEY_ID"), getenv("APCA_API_SECRET_KEY"))
		if err != nil {
			return fail("paper_configuration_rejected")
		}
		var p broker.PaperOrderReceipt
		switch operation {
		case "--status-paper":
			p, err = lifecycle.ObserveJournaled(ctx, journal)
		case "--reconcile-paper":
			prior, loadErr := broker.LoadPaperOrderReceipt(journal)
			if loadErr != nil || prior.Request == nil {
				return fail("journal_unavailable")
			}
			p, err = lifecycle.ReconcileJournaled(ctx, journal, prior.Request.ClientOrderID)
		case "--cancel-paper":
			p, err = lifecycle.CancelJournaled(ctx, journal)
			for range 3 {
				if err != nil || p.Observation == nil || !paperOrderStatusOpen(p.Observation.Status) {
					break
				}
				p, err = lifecycle.ObserveJournaled(ctx, journal)
			}
			if err == nil && (p.Observation == nil || !paperOrderStatusTerminal(p.Observation.Status)) {
				return fail("cancel_unconfirmed")
			}
		}
		if err != nil {
			return fail("lifecycle_or_reconciliation_failed")
		}
		result = p
	} else {
		f, err := openOfflineCSV(input)
		if err != nil {
			return fail("input_file")
		}
		raw, err := io.ReadAll(io.LimitReader(f, 8193))
		closeErr := f.Close()
		if err != nil || closeErr != nil || len(raw) > 8192 {
			return fail("input_file")
		}
		r, err := broker.DecodePaperOrderRequest(raw)
		if err != nil {
			return fail("invalid_request")
		}
		if enabled {
			p, err := submit(ctx, getenv("APCA_API_BASE_URL"), getenv("APCA_API_KEY_ID"), getenv("APCA_API_SECRET_KEY"), journal, r)
			if err != nil {
				return fail("submission_or_journal_failed_reconcile_client_id")
			}
			result = p
		} else {
			result = struct {
				Source  string                   `json:"source"`
				Request broker.PaperOrderRequest `json:"request"`
			}{"DRY-RUN-NOT-SUBMITTED", r}
		}
	}
	raw, err = json.Marshal(result)
	if err != nil {
		return fail("output_error")
	}
	raw = append(raw, '\n')
	if n, err := out.Write(raw); err != nil || n != len(raw) {
		return fail("output_error")
	}
	return 0
}
