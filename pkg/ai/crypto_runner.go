//go:build legacy_parked

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/config"
	"gelt/pkg/shadow"
)

const cryptoStep = 5 * time.Minute

var (
	errCryptoMode    = errors.New("offline crypto: paper mode required")
	errCryptoControl = errors.New("offline crypto: paper state unavailable or halted")
	errCryptoInput   = errors.New("offline crypto: incomplete or stale observation")
	errCryptoBudget  = errors.New("offline crypto: budget not established")
	errCryptoRepeat  = errors.New("offline crypto: slot already decided or superseded")
	cryptoEquity     = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

// Like mockTransport, this is package-owned. Neither a broker client nor
// the public market reader can be plugged into the replay path.
type cryptoReplay interface {
	mockCryptoReady() bool
	ReadAccount(context.Context) (broker.PaperAccountSnapshot, error)
	ReadCryptoBars(context.Context, string, int) (broker.CryptoWindow, error)
}

type cryptoRunner struct {
	paper  *shadow.Store
	budget *BudgetStore
	now    func() time.Time
}

type cryptoCycle struct {
	mode, base string
	replay     cryptoReplay
	accountAt  time.Time
	flat       bool
	reconciled bool
	maxAge     time.Duration
	coverage   cryptoCoverage
}

// A single synthetic observe-only decision covers both pairs. SlotEnd is
// its identity in this replay, independent of arrival times and revisions.
type cryptoDecision struct {
	Basis    string
	SlotEnd  time.Time
	BTC, ETH json.Number
}

// run deliberately has no scheduler, order interface, model or credentials.
// Only return a decision once the paired checkpoint has committed.
func (r cryptoRunner) run(ctx context.Context, cycle cryptoCycle) (cryptoDecision, error) {
	var zero cryptoDecision
	if _, err := config.NormalizePaperAlpacaBaseURL(cycle.base); err != nil || cycle.mode != "paper" {
		return zero, errCryptoMode
	}
	if ctx == nil || ctx.Err() != nil || r.now == nil || r.paper == nil || cycle.replay == nil ||
		!cycle.replay.mockCryptoReady() || cycle.maxAge <= 0 || cycle.maxAge > cryptoStep {
		return zero, errCryptoInput
	}
	if r.budget == nil || r.budget.db == nil || r.budget.aiBudgetAdmission == nil {
		return zero, errCryptoBudget
	}

	// Do not hold the operator lock over input collection. A stop that
	// completes during either read must win against this in-flight cycle.
	start := r.now().UTC()
	if start.IsZero() || !cycle.flat || !cycle.reconciled {
		return zero, errCryptoInput
	}
	initial, err := r.readyControl()
	if err != nil {
		return zero, err
	}
	account, err := cycle.replay.ReadAccount(ctx)
	if err != nil || !validCryptoAccount(account) {
		return zero, errCryptoInput
	}
	if account.ID != initial.AccountID {
		return zero, errCryptoControl
	}
	end := start.Truncate(cryptoStep)
	btc, err := cycle.observe(ctx, "BTC/USD", end)
	if err != nil {
		return zero, err
	}
	eth, err := cycle.observe(ctx, "ETH/USD", end)
	if err != nil {
		return zero, err
	}

	collected := r.now().UTC()
	if collected.Before(start) || btc.AsOf.After(collected) || eth.AsOf.After(collected) ||
		!freshCryptoInput(cycle.accountAt, collected, cycle.maxAge) || !end.Equal(collected.Truncate(cryptoStep)) {
		return zero, errCryptoInput
	}
	decision := cryptoDecision{Basis: "synthetic_observation", SlotEnd: end, BTC: btc.Bars[0].Close, ETH: eth.Bars[0].Close}
	err = r.paper.WithPaperRunnerLock(func() error {
		control, err := r.readyControl()
		if err != nil || control.AccountID != account.ID || !control.UpdatedAt.Equal(initial.UpdatedAt) {
			return errCryptoControl
		}
		return r.record(ctx, cycle, control, collected, decision)
	})
	if err != nil {
		return zero, err
	}
	return decision, nil
}

func validCryptoAccount(account broker.PaperAccountSnapshot) bool {
	if account.Status != "ACTIVE" || account.Currency != "USD" ||
		account.TradingBlocked || account.AccountBlocked || account.ID == "" || account.ID == "00000000-0000-0000-0000-000000000000" ||
		len(account.Equity) > 48 || !cryptoEquity.MatchString(account.Equity) || !strings.ContainsAny(account.Equity, "123456789") {
		return false
	}
	return true
}

func (r cryptoRunner) readyControl() (shadow.PaperRunnerControlState, error) {
	control, err := r.paper.LoadCryptoReplayControl()
	if err != nil || !control.Initialized || control.OperatorKillSwitchLatched == nil ||
		*control.OperatorKillSwitchLatched || control.LockoutLatched || control.BreakerTripped || control.ReconciliationPending {
		return shadow.PaperRunnerControlState{}, errCryptoControl
	}
	return control, nil
}

func freshCryptoInput(at, now time.Time, maxAge time.Duration) bool {
	return !at.IsZero() && !at.After(now) && now.Sub(at) <= maxAge
}

func (cycle cryptoCycle) observe(ctx context.Context, pair string, end time.Time) (shadow.MarketObservation, error) {
	return readCryptoBar(ctx, cycle.replay.ReadCryptoBars, pair, end, cycle.maxAge)
}

type cryptoBarReader func(context.Context, string, int) (broker.CryptoWindow, error)

func readCryptoBar(ctx context.Context, read cryptoBarReader, pair string, end time.Time, maxAge time.Duration) (shadow.MarketObservation, error) {
	window, err := read(ctx, pair, 1)
	if err != nil || len(window.Bars) != 1 || len(window.Receipts) != 1 {
		return shadow.MarketObservation{}, errCryptoInput
	}
	observation, err := shadow.ObserveCryptoBars(pair, 1, maxAge, window)
	if err != nil || observation.Status != "observed" || !observation.LastEnd.Equal(end) {
		return shadow.MarketObservation{}, errCryptoInput
	}
	return observation, nil
}

// A stop is independent of input availability, budget health and the
// breaker. Recovery has no clear operation.
func (r cryptoRunner) stop() error {
	return r.latch("operator_kill_switch")
}

func (r cryptoRunner) latch(reason string) error {
	if r.paper == nil || r.now == nil {
		return errCryptoControl
	}
	return r.paper.WithPaperRunnerLock(func() error {
		if _, err := r.paper.LoadCryptoReplayControl(); err != nil && !errors.Is(err, shadow.ErrPaperRunnerControlMissing) {
			return errCryptoControl
		}
		return r.paper.LatchPaperRunnerLockout(r.now().UTC(), reason)
	})
}
