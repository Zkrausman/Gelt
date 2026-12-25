//go:build legacy_parked

package aismoke

import (
	"context"
	"errors"
	"time"
)

var ErrReconciliationPending = errors.New("synthetic usage reconciliation remains pending")

type ExchangeFunc func(context.Context) ([]byte, error)

type Disposition string

const (
	DispositionPending Disposition = "pending"
	DispositionSettled Disposition = "settled"
)

type Outcome struct {
	Disposition      Disposition
	DispatchCount    int
	UsageKnown       bool
	ProposalReturned bool
}

func Run(ctx context.Context, store *Store, reservationID string, reserveMicroUSD int64, at time.Time, exchange ExchangeFunc) (Outcome, error) {
	if exchange == nil {
		return Outcome{}, errors.New("synthetic exchange is required")
	}
	if err := store.Reserve(ctx, reservationID, reserveMicroUSD, at); err != nil {
		return Outcome{}, err
	}
	outcome := Outcome{Disposition: DispositionPending, DispatchCount: 1}
	body, exchangeErr := exchange(ctx)
	if exchangeErr != nil {
		return outcome, ErrReconciliationPending
	}
	evidence, parseErr := ParseResponsesResponse(body)
	if parseErr != nil {
		return outcome, ErrReconciliationPending
	}
	outcome.UsageKnown = evidence.UsageKnown
	if evidence.Status != "completed" || evidence.IncompleteDetailsPresent || !evidence.UsageKnown || evidence.ReportedCostMicroUSD > reserveMicroUSD {
		return outcome, nil
	}
	if err := store.Settle(ctx, reservationID, evidence.ReportedCostMicroUSD); err != nil {
		return outcome, ErrReconciliationPending
	}
	outcome.Disposition = DispositionSettled
	return outcome, nil
}
