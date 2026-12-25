//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"

	"gelt/pkg/shadow"
)

// These are hypothetical bounds supplied by a replay, never proof of an
// external limit. Other includes all exposure outside the local ledger.
// A known bound must include enforcement lag and exclude competing writers.
type cryptoCoverage struct {
	asOf                 time.Time
	scope, month         string
	complete, lagCovered bool
	limit, other, next   int64 // gross micro-USD
}

func (c cryptoCoverage) fits(now time.Time, maxAge time.Duration, spent int64) bool {
	return c.complete && c.lagCovered && freshCryptoInput(c.asOf, now, maxAge) &&
		c.month == now.UTC().Format("2006-01") && c.month == c.asOf.UTC().Format("2006-01") &&
		c.next > 0 && c.next <= cryptoHeadroom(c.limit, c.other, spent)
}

// Both limits apply to gross amounts. Subtract only after checking bounds.
// Zero headroom stops this replay. Observer v1 never infers aggregate room.
func cryptoHeadroom(limit, other, local int64) int64 {
	if limit <= 0 || limit > 100_000_000 || other < 0 || other > limit ||
		local < 0 || local > aiGrossMonthlyLimitMicroUSD {
		return 0
	}
	return min(aiGrossMonthlyLimitMicroUSD-local, limit-other-local)
}

// Only the disposable replay initializer uses this schema. Normal budget
// migration and restart never create or reset a decision checkpoint.
const cryptoCheckpointSchema = `
	CREATE TABLE offline_crypto_checkpoint (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		account TEXT NOT NULL,
		slot_end INTEGER NOT NULL CHECK (slot_end >= 0 AND slot_end % 300 = 0),
		btc_close TEXT NOT NULL, eth_close TEXT NOT NULL,
		CHECK ((slot_end = 0 AND btc_close = '' AND eth_close = '') OR
			(slot_end > 0 AND btc_close <> '' AND eth_close <> ''))
	) STRICT;
	INSERT INTO offline_crypto_checkpoint VALUES (1, ?, 0, '', '');`

// record runs inside the paper lock. Recovery may only finish an existing
// receipt. It cannot grant a fresh permit, clear a halt or replay a decision.
func (r cryptoRunner) record(ctx context.Context, cycle cryptoCycle, control shadow.PaperRunnerControlState, collected time.Time, d cryptoDecision) error {
	s := r.budget
	var account string
	if err := s.db.QueryRowContext(ctx, "SELECT account FROM offline_crypto_checkpoint WHERE singleton=1").Scan(&account); err != nil ||
		account != control.AccountID {
		return errCryptoControl
	}
	if cycle.coverage.scope != account || cycle.coverage.asOf.After(collected) {
		return errCryptoBudget
	}
	return s.withSettledCryptoBudget(ctx, collected, func(tx *sql.Tx, spent int64) error {
		// Recheck after waiting for both locks. Even an individually fresh
		// pair of reads must still be the last completed slot at admission.
		at := r.now().UTC()
		if at.Before(collected) || !at.Truncate(cryptoStep).Equal(d.SlotEnd) ||
			!freshCryptoInput(d.SlotEnd, at, cycle.maxAge) ||
			!freshCryptoInput(cycle.accountAt, at, cycle.maxAge) ||
			!freshCryptoInput(control.UpdatedAt, at, cycle.maxAge) {
			return errCryptoInput
		}
		if !cycle.coverage.fits(at, cycle.maxAge, spent) {
			return errCryptoBudget
		}

		// Both closes and the monotone cursor move in one SQLite commit.
		// No model or order request exists between admission and publication.
		result, err := tx.ExecContext(ctx, `UPDATE offline_crypto_checkpoint
		SET slot_end=?, btc_close=?, eth_close=?
		WHERE singleton=1 AND account=? AND slot_end < ?`,
			d.SlotEnd.Unix(), d.BTC.String(), d.ETH.String(), account, d.SlotEnd.Unix())
		if err != nil {
			return errCryptoControl
		}
		if requireOneAIReservation(result) != nil {
			return errCryptoRepeat
		}
		return nil
	})
}

// The caller holds the process lock. Reconcile only a provable existing
// receipt, then serialize the complete liability check and slot admission.
func (s *BudgetStore) withSettledCryptoBudget(ctx context.Context, collected time.Time, admit func(*sql.Tx, int64) error) error {
	if err := s.recoverCryptoReceipt(ctx, collected); err != nil {
		return errCryptoBudget
	}

	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.paused {
		return errCryptoBudget
	}
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return errCryptoBudget
	}
	defer func() { _ = tx.Rollback() }()
	month := collected.Format("2006-01")
	if guard.checkAdmission(ctx, tx) != nil || verifyAIMonth(ctx, tx, month) != nil {
		return errCryptoBudget
	}
	spent, err := settledCryptoBudget(ctx, tx, collected)
	if err != nil {
		return errCryptoBudget
	}

	if err := admit(tx, spent); err != nil {
		return err
	}
	if tx.Commit() != nil {
		return errCryptoControl
	}
	return nil
}

// Select only the existing consumed ID, as in recoverAIDispatch, but
// quarantine impossible timestamps before settlement. The same FLEET-466
// transaction rechecks the amount, binding and totals against that ID.
func (s *BudgetStore) recoverCryptoReceipt(ctx context.Context, at time.Time) error {
	var id, month, created, recorded string
	var actual int64
	err := s.db.QueryRowContext(ctx, `SELECT r.id, r.month, r.created_at, u.recorded_at, r.actual_microusd
		FROM ai_budget_dispatches d JOIN ai_budget_reservations r ON r.id=d.reservation_id
		JOIN ai_usage_receipts u ON u.reservation_id=r.id
		WHERE d.phase='consumed' AND d.receipt_hash IS NOT NULL
		AND r.status='reserved' AND r.reconciled_at IS NULL AND typeof(r.month)='text'
		AND r.actual_microusd <= r.reserved_microusd`).Scan(
		&id, &month, &created, &recorded, &actual)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !cryptoReceiptTimes(at, month, created, recorded) {
		return errCryptoBudget
	}
	return s.reconcileAIUsage(ctx, id, actual, at)
}

func cryptoReceiptTimes(at time.Time, month string, stamps ...string) bool {
	if month != at.UTC().Format("2006-01") {
		return false
	}
	var previous time.Time
	for _, stamp := range stamps {
		t, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || t.UTC().Format(time.RFC3339Nano) != stamp ||
			t.Before(previous) || t.After(at) || t.UTC().Format("2006-01") != month {
			return false
		}
		previous = t
	}
	return true
}

// This offline runner is stricter than adapter retry admission. Even a
// classified timeout or an accounting hold leaves the replay undecided.
func settledCryptoBudget(ctx context.Context, tx *sql.Tx, collected time.Time) (int64, error) {
	month := collected.Format("2006-01")
	var spent int64
	err := tx.QueryRowContext(ctx, `SELECT spent_microusd FROM ai_monthly_budget
		WHERE month=? AND reserved_microusd=0 AND (SELECT count(*) FROM ai_monthly_budget)=1`, month).Scan(&spent)
	if err != nil {
		return 0, err
	}
	// A total alone is insufficient. This single-month replay
	// requires a complete reservation, dispatch and receipt for every row.
	// Full joins keep orphaned evidence visible (NULL fails the typed scan).
	rows, err := tx.QueryContext(ctx, `SELECT r.id, CASE WHEN typeof(r.month)='text' THEN r.month END,
		r.reserved_microusd, r.actual_microusd,
		r.status, r.created_at, r.reconciled_at, d.phase, d.owner_hash, d.receipt_hash, u.recorded_at, u.snapshot_version,
		u.model, u.effort, u.latency_ms, u.input_tokens, u.output_tokens, u.cached_input_tokens,
		u.reasoning_tokens, u.billed_input_tokens, u.billed_output_tokens, u.estimated_microusd
		FROM ai_budget_reservations r FULL JOIN ai_budget_dispatches d ON d.reservation_id=r.id
		FULL JOIN ai_usage_receipts u ON u.reservation_id=r.id`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	// Account for each verified amount independently of SQLite's month
	// comparison. The original reservation table is not STRICT.
	remaining := spent
	for rows.Next() {
		var receipt aiUsageReceipt
		var billedMonth, status, phase, created, recorded, reconciled string
		var reserved, actual int64
		var owner, binding []byte
		err := rows.Scan(&receipt.ReservationID, &billedMonth, &reserved, &actual, &status, &created, &reconciled, &phase,
			&owner, &binding, &recorded, &receipt.SnapshotVersion, &receipt.Model, &receipt.Effort,
			&receipt.LatencyMillis, &receipt.InputTokens, &receipt.OutputTokens, &receipt.CachedInputTokens,
			&receipt.ReasoningTokens, &receipt.BilledInputTokens, &receipt.BilledOutputTokens, &receipt.EstimatedMicroUSD)
		if err != nil || status != "reconciled" || phase != "settled" ||
			reserved <= 0 || actual < 0 || actual > reserved || actual > remaining ||
			!cryptoReceiptTimes(collected, billedMonth, created, recorded, reconciled) ||
			!bytes.Equal(binding, aiReceiptHash(owner, month, reserved, actual, receipt, recorded)) {
			return 0, errCryptoBudget
		}
		remaining -= actual
	}
	if rows.Err() != nil || remaining != 0 {
		return 0, errCryptoBudget
	}
	return spent, nil
}
