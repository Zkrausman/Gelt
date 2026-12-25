//go:build legacy_parked

package aistage1

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"time"
)

// Result counts calls to RoundTrip. BackstopVerified describes the approved
// window at this attempt's admission. Recovery and denial never attest it.
type Result struct {
	*OfflineCheck
	Status           string `json:"status"`
	BackstopVerified bool   `json:"provider_hard_cap_verified"`
	Attempts         int    `json:"transport_attempts"`
	LedgerID         string `json:"ledger_id,omitempty"`
}

// Run is the only provider entry point. Production supplies every dependency.
// No runtime switch can configure the authority, credential source, ledger,
// request, price card, host, peer or transport.
func Run(ctx context.Context) (Result, error) {
	if preparationOnly {
		return Result{Status: "disabled"}, ErrDisabled
	}
	a := reviewedApproval()
	if a.verify(smokeRequest()) != nil || a.parent != reviewedParent() || !a.parent.selected() {
		return Result{Status: "disabled"}, ErrDisabled
	}
	return run(ctx, a, time.Now, func() string { return os.Getenv("OPENAI_API_KEY") }, directTransport)
}

func run(ctx context.Context, a approval, now func() time.Time, credential func() string, transport func() http.RoundTripper) (Result, error) {
	body := smokeRequest()
	if err := a.verify(body); err != nil {
		return Result{Status: "disabled"}, err
	}
	result := Result{Status: "denied"}
	if ctx == nil || ctx.Err() != nil {
		return result, errDenied
	}
	l, err := openLedger(ctx, a)
	if err != nil {
		return result, errDenied
	}
	defer func() { _ = l.db.Close() }()
	// Read and settle matching durable evidence before touching the key.
	if err := l.reconcile(ctx, campaignID); !errors.Is(err, sql.ErrNoRows) {
		return settlement(result, err)
	}
	if !a.current(now()) {
		return result, errDenied
	}
	requestCtx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	req, err := prepareRequest(requestCtx, a, body, credential())
	if err != nil {
		return result, errDenied
	}
	defer func() { _ = req.Body.Close() }()
	rt := transport()
	if rt == nil {
		return result, errDenied
	}
	// The full campaign is a conservative hold, even when the priced
	// maximum for this exact request is lower.
	grant, err := l.reserve(requestCtx, campaignID, campaignLimit, now())
	if err != nil {
		return result, errDenied
	}
	if err := l.consume(requestCtx, grant, now); err != nil || !a.current(now()) || requestCtx.Err() != nil {
		return settlement(result, errPending)
	}
	result.BackstopVerified = a.hardCapVerified
	result.Attempts = 1
	raw, exchangeErr := exchange(rt, req)
	// Persist independently of request cancellation, with a bounded
	// timeout. A failed write cannot release or reissue the consumed permit.
	persist, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	evidence, valid := parseReceipt(raw)
	if exchangeErr != nil || !valid {
		return uncertain(persist, l, grant, result, evidence)
	}
	if err := l.record(persist, grant, evidence); err != nil {
		return uncertain(persist, l, grant, result, evidence)
	}
	return settlement(result, l.reconcile(persist, campaignID))
}

func uncertain(ctx context.Context, l *ledger, o owner, result Result, evidence receipt) (Result, error) {
	if err := l.unknown(ctx, o, evidence); err != nil {
		result.Status = "hold_unconfirmed_outcome"
		return result, errPending
	}
	if evidence.unquantified != "" {
		return settlement(result, errUnquantified)
	}
	if evidence.overrun(l.approval) {
		return settlement(result, errOverrun)
	}
	return settlement(result, errPending)
}

func settlement(result Result, err error) (Result, error) {
	switch {
	case err == nil:
		result.Status = "reconciled"
		return result, nil
	case errors.Is(err, errOverrun):
		result.Status = "overrun_paused"
		return result, errOverrun
	case errors.Is(err, errUnquantified):
		result.Status = "unquantified_paused"
		return result, errUnquantified
	default:
		result.Status = "pending"
		return result, errPending
	}
}
