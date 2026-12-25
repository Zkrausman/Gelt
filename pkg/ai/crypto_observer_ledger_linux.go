//go:build legacy_parked

package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"path/filepath"
	"time"
)

// Complete ordered main schema from the pinned SQLite driver. An intentional
// schema change requires a new review, including the reservation veto.
const observerSchemaSHA = "1aea2f7cef0361e136a0958be18195e29696c3cc2e1c40a554ee20fb212f8d40"

// Pin this independently of the database. An extra trigger could mutate
// budget state as a side effect of an otherwise harmless cursor write.
func observerSchemaHash(ctx context.Context, tx *sql.Tx) ([]byte, error) {
	rows, err := tx.QueryContext(ctx, `SELECT type,name,tbl_name,coalesce(sql,'')
		FROM sqlite_schema ORDER BY type,name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	h := sha256.New()
	for rows.Next() {
		var kind, name, table, ddl string
		if err := rows.Scan(&kind, &name, &table, &ddl); err != nil {
			return nil, err
		}
		_, _ = fmt.Fprintf(h, "%q %q %q %q\n", kind, name, table, ddl)
	}
	return h.Sum(nil), rows.Err()
}

// The caller holds the paper lock. Never use the replay's recovery
// transaction here. A fully recorded receipt is just as disqualifying as
// an ambiguous hold. Take the SQLite writer lock before sampling state.
func (c cryptoShadowCommand) withObserverLedger(ctx context.Context, a observerApproval, apply func(*sql.Tx) error) (result error) {
	s, err := c.openLedger(ctx, a)
	if err != nil {
		return err
	}
	defer func() {
		if s.Close() != nil {
			result = errCryptoControl
		}
	}()
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.paused {
		return errCryptoBudget
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return errCryptoControl
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "UPDATE crypto_stage2 SET account_pending=account_pending WHERE 0"); err != nil {
		return errCryptoControl
	}
	schema, err := observerSchemaHash(ctx, tx)
	if err != nil || fmt.Sprintf("%x", schema) != observerSchemaSHA {
		return errCryptoControl
	}
	id, err := shadowFileID(filepath.Join(c.root, shadowDB))
	if err != nil {
		return errCryptoControl
	}
	var valid bool
	if err := tx.QueryRowContext(ctx, `SELECT file_id=? AND approval=?
		FROM crypto_stage2 WHERE singleton=1`, id, a.digest()).Scan(&valid); err != nil || !valid {
		return errCryptoControl
	}
	if !a.localClear() || guard.checkAdmission(ctx, tx) != nil {
		return errCryptoBudget
	}
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM ai_monthly_budget)=1 AND
		EXISTS (SELECT 1 FROM ai_monthly_budget WHERE month=? AND typeof(month)='text'
			AND typeof(reserved_microusd)='integer' AND reserved_microusd=0
			AND typeof(spent_microusd)='integer' AND spent_microusd=0) AND
		(SELECT count(*) FROM ai_budget_admission_state)=1 AND
		EXISTS (SELECT 1 FROM ai_budget_admission_state WHERE singleton=1 AND typeof(paused)='integer' AND paused=0) AND
		NOT EXISTS (SELECT 1 FROM ai_budget_reservations) AND
		NOT EXISTS (SELECT 1 FROM ai_budget_dispatches) AND
		NOT EXISTS (SELECT 1 FROM ai_usage_receipts) AND
		NOT EXISTS (SELECT 1 FROM ai_budget_unquantified_latches) AND
		NOT EXISTS (SELECT 1 FROM ai_budget_overrun_latches) AND
		EXISTS (SELECT 1 FROM crypto_stage2 WHERE singleton=1 AND settled_floor=0 AND reservations=0)`, a.Month).Scan(&valid); err != nil || !valid {
		return errCryptoBudget
	}
	if err := apply(tx); err != nil {
		return err
	}
	if tx.Commit() != nil {
		return errCryptoControl
	}
	return nil
}

// Do not hold either lock across a GET. A pause or contamination discovered
// between requests must prevent the next one, including another page.
func (c cryptoShadowCommand) checkRead(ctx context.Context, r cryptoRunner, a observerApproval, start, slot time.Time) (time.Time, error) {
	var checked time.Time
	if !c.checkJournal(a) {
		return checked, errCryptoControl
	}
	err := r.paper.WithPaperRunnerLock(func() error {
		return c.withObserverLedger(ctx, a, func(_ *sql.Tx) error {
			// A writer may have delayed us past revocation, a release change
			// or the freshness cutoff. Sample after both locks and hash checks.
			control, err := r.readyControl()
			if err != nil || control.AccountID != a.Account || control.HighWaterEquityUSD != a.equity() || control.DayStartEquityUSD != a.equity() {
				return errCryptoControl
			}
			approved, err := c.approval(c.now())
			if err != nil || approved != a {
				return errShadowApproval
			}
			checked = c.now()
			if !a.inWindow(checked) {
				return errShadowApproval
			}
			if !a.campaignControl(control, checked) {
				return errCryptoControl
			}
			if ctx.Err() != nil || !freshCryptoInput(start, checked, shadowReadDeadline) || !freshCryptoInput(slot, checked, shadowMaxAge) {
				return errCryptoInput
			}
			return nil
		})
	})
	return checked, err
}
