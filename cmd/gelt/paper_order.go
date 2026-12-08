package main

import (
	"context"
	"encoding/json"
	"io"
	"os"

	"gelt/pkg/broker"
)

const paperOrderHelp = `Usage: gelt paper-order [--dry-run] REQUEST.json
       gelt paper-order --submit-paper --confirm-paper REQUEST.json JOURNAL.json

REQUEST.json: client_order_id, quantity, limit_price, legs (symbol, side,
ratio, position_intent). Day limit orders only; one to four option legs.
Dry-run validates and displays intent without reading credentials or contacting
a provider. Explicit submission requires both flags in the shown order and a
new journal path in an existing operator-controlled directory. On ambiguity,
reconcile the same client order ID; do not submit a new ID.
`

type paperOrderSubmit func(context.Context, string, string, string, string, broker.PaperOrderRequest) (broker.PaperOrderReceipt, error)

func submitPaperOrder(ctx context.Context, base, key, secret, path string, r broker.PaperOrderRequest) (broker.PaperOrderReceipt, error) {
	a, err := broker.NewPaperOrderAdapter(base, key, secret)
	if err != nil {
		return broker.PaperOrderReceipt{}, err
	}
	return a.SubmitJournaled(ctx, path, r)
}

func runPaperOrder(args []string, out, diagnostic io.Writer) int {
	return runPaperOrderCommand(context.Background(), args, out, diagnostic, os.Getenv, submitPaperOrder)
}

func runPaperOrderCommand(ctx context.Context, args []string, out, diagnostic io.Writer, getenv func(string) string, submit paperOrderSubmit) int {
	fail := func(code string) int {
		if diagnostic != nil {
			_, _ = io.WriteString(diagnostic, "paper-order: "+code+"\n")
		}
		return 1
	}
	if out == nil {
		return fail("output_error")
	}
	var input, journal string
	enabled := false
	switch {
	case len(args) == 1:
		input = args[0]
	case len(args) == 2 && args[0] == "--dry-run":
		input = args[1]
	case len(args) == 4 && args[0] == "--submit-paper" && args[1] == "--confirm-paper":
		input, journal, enabled = args[2], args[3], true
	default:
		return fail("invalid_arguments")
	}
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
	var result any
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
