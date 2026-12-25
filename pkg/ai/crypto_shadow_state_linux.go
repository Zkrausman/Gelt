//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"gelt/pkg/shadow"
)

const (
	shadowDB      = "stage2.sqlite"
	shadowControl = "paper.paper-runner-control.json"
	shadowLock    = "paper.paper-runner.lock.lock"
	shadowSchema  = `CREATE TABLE crypto_stage2 (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		approval BLOB NOT NULL CHECK (length(approval) = 32),
		file_id TEXT NOT NULL,
		account_pending INTEGER NOT NULL CHECK (account_pending IN (0,1)),
		settled_floor INTEGER NOT NULL CHECK (settled_floor >= 0),
		reservations INTEGER NOT NULL CHECK (reservations >= 0),
		last_slot INTEGER NOT NULL CHECK (last_slot >= 0 AND last_slot % 300 = 0),
		observations INTEGER NOT NULL CHECK (observations >= 0),
		last_hash BLOB,
		CHECK ((last_slot = 0 AND observations = 0 AND last_hash IS NULL) OR
			(last_slot > 0 AND observations > 0 AND last_hash IS NOT NULL AND length(last_hash) = 32))
	) STRICT;
	CREATE TABLE crypto_observations (
		slot_end INTEGER PRIMARY KEY CHECK (slot_end > 0 AND slot_end % 300 = 0),
		receipt TEXT NOT NULL
	) STRICT;`
	// Even a separate budget writer pointed at this database must not
	// acquire a hold or dispatch permit. Retain the monotone counters as
	// independent evidence of earlier contamination, including lost rows.
	shadowNoReserve = `CREATE TRIGGER observer_no_reserve BEFORE INSERT ON ai_budget_reservations BEGIN
			SELECT RAISE(ABORT, 'observer only');
		END`
	shadowReservation = `CREATE TRIGGER shadow_reservation AFTER INSERT ON ai_budget_reservations BEGIN
			UPDATE crypto_stage2 SET reservations=reservations+1 WHERE singleton=1;
		END`
	// A decrease cannot erase a previous spend increase.
	shadowSettlement = `CREATE TRIGGER shadow_settlement AFTER UPDATE OF spent_microusd ON ai_monthly_budget
		WHEN NEW.spent_microusd > OLD.spent_microusd BEGIN
			UPDATE crypto_stage2 SET settled_floor=settled_floor+(NEW.spent_microusd-OLD.spent_microusd)
			WHERE singleton=1;
		END`
)

func shadowFileID(path string) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	st := fi.Sys().(*syscall.Stat_t)
	if fi.Mode() != 0600 || int(st.Uid) != os.Geteuid() || st.Nlink != 1 {
		return "", errCryptoControl
	}
	return fmt.Sprintf("%d/%d", st.Dev, st.Ino), nil
}

func (c cryptoShadowCommand) dsn() string {
	u := url.URL{Scheme: "file", Path: filepath.Join(c.root, shadowDB)}
	q := url.Values{"mode": {"rw"}, "_pragma": {"busy_timeout(5000)", "synchronous(FULL)", "trusted_schema(OFF)"}}
	u.RawQuery = q.Encode()
	return u.String()
}

// Bootstrap is a distinct, offline, one-time action. The synced campaign
// commitment is the final ready marker. Partial state cannot be initialized
// again or repaired on start. The supervisor never invokes this action.
func (c cryptoShadowCommand) prepare(ctx context.Context, r cryptoRunner) error {
	start := c.now().UTC()
	initial, err := c.approval(start)
	if err != nil {
		return err
	}
	if !shadowPrivateRoot(c.root) {
		return errCryptoControl
	}
	// Do not recreate a missing journal lock on a repeated preparation.
	if entries, err := os.ReadDir(c.root); err != nil || len(entries) != 0 {
		return errCryptoControl
	}
	return r.paper.WithPaperRunnerLock(func() error {
		at := c.now().UTC()
		a, err := c.approval(at)
		if err != nil || a != initial || ctx.Err() != nil || at.Before(start) {
			return errShadowApproval
		}
		entries, err := os.ReadDir(c.root)
		if err != nil || len(entries) != 1 || entries[0].Name() != shadowLock {
			return errCryptoControl
		}
		root, err := os.OpenRoot(filepath.Clean(c.root))
		if err != nil {
			return errCryptoControl
		}
		defer func() { _ = root.Close() }()
		f, err := root.OpenFile(shadowDB, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil || f.Close() != nil {
			return errCryptoControl
		}
		id, err := shadowFileID(filepath.Join(c.root, shadowDB))
		if err != nil {
			return errCryptoControl
		}
		s, err := NewBudgetStore(c.dsn())
		if err != nil {
			return errCryptoBudget
		}
		err = initShadowLedger(ctx, s, a, id)
		if closeErr := s.Close(); err != nil || closeErr != nil {
			return errCryptoBudget
		}
		dir, err := root.Open(".")
		if err != nil {
			return errCryptoControl
		}
		err = dir.Sync()
		if closeErr := dir.Close(); err != nil || closeErr != nil {
			return errCryptoControl
		}
		// A scope change during bootstrap leaves a quarantined ledger and
		// no ready control. Do not allow a second preparation to erase it.
		ready := c.now().UTC()
		current, err := c.approval(ready)
		if err != nil || current != a || ctx.Err() != nil || ready.Before(at) {
			return errShadowApproval
		}
		clear := false
		if err := r.paper.SavePaperRunnerControl(shadow.PaperRunnerControlState{
			SchemaVersion: shadow.PaperRunnerControlSchemaVersion, Initialized: true, AccountID: a.Account,
			UpdatedAt: ready, SessionDate: ready.Format(time.DateOnly), DayStartEquityUSD: a.equity(),
			HighWaterEquityUSD: a.equity(), OperatorKillSwitchLatched: &clear,
		}); err != nil {
			return err
		}
		seal, err := a.campaignSeal(c.root)
		if err != nil {
			return err
		}
		return createCampaignFile(c.root, campaignReady, seal)
	})
}

func initShadowLedger(ctx context.Context, s *BudgetStore, a observerApproval, id string) error {
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, ddl := range []string{shadowSchema, shadowReservation, shadowSettlement, shadowNoReserve} {
		if _, err = tx.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	schema, err := observerSchemaHash(ctx, tx)
	if err != nil || fmt.Sprintf("%x", schema) != observerSchemaSHA {
		return errCryptoControl
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ai_monthly_budget VALUES (?,0,0)", a.Month); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO crypto_stage2 VALUES (1,?,?,0,0,0,0,0,NULL)", a.digest(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// Never migrate or create on reopen. Check the campaign and file binding
// before attempting even a pending-marker write on a preexisting DB.
func (c cryptoShadowCommand) openLedger(ctx context.Context, a observerApproval) (*BudgetStore, error) {
	path := filepath.Join(c.root, shadowDB)
	id, err := shadowFileID(path)
	if err != nil {
		return nil, errCryptoControl
	}
	if _, err = shadowFileID(path + "-journal"); err != nil && !os.IsNotExist(err) {
		return nil, errCryptoControl
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err = os.Lstat(path + suffix); !os.IsNotExist(err) {
			return nil, errCryptoControl
		}
	}
	dsn := c.dsn()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errCryptoControl
	}
	db.SetMaxOpenConns(1)
	var one int
	err = db.QueryRowContext(ctx, `SELECT singleton FROM crypto_stage2
		WHERE singleton=1 AND approval=? AND file_id=?
		AND (SELECT sql FROM sqlite_schema WHERE type='trigger' AND name='shadow_reservation')=?
		AND (SELECT sql FROM sqlite_schema WHERE type='trigger' AND name='shadow_settlement')=?`,
		a.digest(), id, shadowReservation, shadowSettlement).Scan(&one)
	if err != nil || one != 1 {
		_ = db.Close()
		return nil, errCryptoControl
	}
	return &BudgetStore{db: db, aiBudgetAdmission: aiBudgetAdmissionGuardForDSN(dsn)}, nil
}

func (c cryptoShadowCommand) admit(ctx context.Context, r cryptoRunner, a observerApproval, d *shadowReceipt, publish bool) error {
	if !c.checkJournal(a) {
		return errCryptoControl
	}
	return r.paper.WithPaperRunnerLock(func() error {
		at := c.now().UTC()
		current, err := c.approval(at)
		if err != nil || current != a {
			return errShadowApproval
		}
		if _, err := shadowFileID(filepath.Join(c.root, shadowControl)); err != nil {
			return errCryptoControl
		}
		control, err := r.readyControl()
		if err != nil || control.AccountID != a.Account || control.UpdatedAt.After(at) ||
			control.UpdatedAt.Before(a.From) || control.SessionDate != control.UpdatedAt.Format(time.DateOnly) ||
			control.HighWaterEquityUSD != a.equity() || control.DayStartEquityUSD != a.equity() {
			return errCryptoControl
		}
		return c.withObserverLedger(ctx, a, func(tx *sql.Tx) error {
			repeat, err := checkShadowSlot(ctx, tx, a, d.SlotEnd, at)
			if err != nil {
				return err
			}
			if at.Before(d.Started) || !freshCryptoInput(d.SlotEnd, at, shadowMaxAge) {
				return errCryptoInput
			}
			if publish && !repeat {
				// The durable baseline may predate this slot. Refresh it only
				// on a new matching flat account read, preserving every latch.
				if d.Collected.Before(control.UpdatedAt) || d.Collected.After(at) {
					return errCryptoInput
				}
				control.UpdatedAt = d.Collected
				control.SessionDate = d.Collected.Format(time.DateOnly)
				if err := r.paper.SavePaperRunnerControl(control); err != nil {
					return errCryptoControl
				}
			}
			approved, err := c.approval(c.now().UTC())
			if err != nil || approved != a {
				return errShadowApproval
			}
			now := c.now().UTC()
			if ctx.Err() != nil || now.Before(at) || !a.inWindow(now) ||
				!freshCryptoInput(d.Started, now, shadowReadDeadline) ||
				!freshCryptoInput(d.SlotEnd, now, shadowMaxAge) {
				return errCryptoInput
			}
			if repeat {
				return errCryptoRepeat
			}
			if !publish {
				// Before the first GET, persist that a crash could hide a
				// contradiction. Only this reader can resolve the check.
				result, err := tx.ExecContext(ctx, `UPDATE crypto_stage2 SET account_pending=1
					WHERE singleton=1 AND account_pending=0`)
				if err != nil || requireOneAIReservation(result) != nil {
					return errCryptoControl
				}
				return nil
			}
			d.Admitted = now
			d.KnownLocal, d.Incremental, d.External = a.Prior, a.Incremental, a.External
			return appendShadowReceipt(ctx, tx, *d)
		})
	})
}

// Keep account_pending on every contradiction. Never give damaged
// control a fresh timestamp. A valid midnight lockout must carry the
// matching UTC session so the owner can still add the operator latch.
func (c cryptoShadowCommand) haltContradiction(r cryptoRunner, a observerApproval) error {
	if !c.checkJournal(a) {
		return errCryptoControl
	}
	return r.paper.WithPaperRunnerLock(func() error {
		if !c.checkJournal(a) {
			return errCryptoControl
		}
		control, err := r.readyControl()
		at := c.now().UTC()
		if err != nil || !a.inWindow(at) || !a.campaignControl(control, at) {
			return errCryptoControl
		}
		control.LockoutLatched = true
		control.LockoutReason = "reconciliation_unhealthy"
		control.UpdatedAt = at
		control.SessionDate = at.Format(time.DateOnly)
		return r.paper.SavePaperRunnerControl(control)
	})
}

// The broker reports known contradictions before any later error. Ordinary
// unavailability withholds this observation but permits a future check.
// An interruption before resolution or a contradiction leaves a durable block.
func (c cryptoShadowCommand) finishAccountCheck(ctx context.Context, r cryptoRunner, a observerApproval) error {
	if !c.checkJournal(a) {
		return errCryptoControl
	}
	return r.paper.WithPaperRunnerLock(func() error {
		return c.withObserverLedger(ctx, a, func(tx *sql.Tx) error {
			approved, err := c.approval(c.now().UTC())
			if err != nil || approved != a {
				return errShadowApproval
			}
			control, err := r.readyControl()
			at := c.now().UTC()
			if err != nil || !a.inWindow(at) || !a.campaignControl(control, at) {
				return errCryptoControl
			}
			result, err := tx.ExecContext(ctx, `UPDATE crypto_stage2 SET account_pending=0
				WHERE singleton=1 AND approval=? AND account_pending=1`, a.digest())
			if err != nil || requireOneAIReservation(result) != nil {
				return errCryptoControl
			}
			return nil
		})
	})
}

func checkShadowSlot(ctx context.Context, tx *sql.Tx, a observerApproval, slot, at time.Time) (bool, error) {
	var last int64
	var binding []byte
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT last_slot,last_hash,coalesce(o.receipt,'')
		FROM crypto_stage2 s LEFT JOIN crypto_observations o ON o.slot_end=s.last_slot
		WHERE singleton=1 AND account_pending=0 AND approval=? AND observations=(SELECT count(*) FROM crypto_observations)
		AND last_slot=(SELECT coalesce(max(slot_end),0) FROM crypto_observations)`, a.digest()).Scan(&last, &binding, &raw); err != nil {
		return false, errCryptoControl
	}
	if !a.inWindow(slot) {
		return false, errCryptoInput
	}
	// A count and a cursor alone cannot prove the last paired receipt
	// survived. Check the bytes bound by the original admission commit.
	if last != 0 {
		var receipt shadowReceipt
		hash := sha256.Sum256([]byte(raw))
		if !bytes.Equal(hash[:], binding) || json.Unmarshal([]byte(raw), &receipt) != nil ||
			receipt.Revision != a.Revision || !receipt.SlotEnd.Equal(time.Unix(last, 0)) ||
			receipt.BTC == "" || receipt.ETH == "" || !a.inWindow(receipt.Admitted) ||
			receipt.Admitted.After(at) || !freshCryptoInput(receipt.SlotEnd, receipt.Admitted, shadowMaxAge) {
			return false, errCryptoControl
		}
		canonical, err := json.Marshal(receipt)
		if err != nil || string(canonical) != raw || !a.inWindow(receipt.SlotEnd) ||
			receipt.KnownLocal != a.Prior || receipt.Incremental != 0 || receipt.External != "unknown" {
			return false, errCryptoBudget
		}
	}
	if last > slot.Unix() {
		return false, errCryptoControl
	}
	return last == slot.Unix(), nil
}

func appendShadowReceipt(ctx context.Context, tx *sql.Tx, d shadowReceipt) error {
	data, err := json.Marshal(d)
	if err != nil {
		return errCryptoInput
	}
	slot := d.SlotEnd.Unix()
	hash := sha256.Sum256(data)
	result, err := tx.ExecContext(ctx, `UPDATE crypto_stage2 SET last_slot=?, observations=observations+1, last_hash=?
		WHERE singleton=1 AND last_slot < ?`, slot, hash[:], slot)
	if err != nil || requireOneAIReservation(result) != nil {
		return errCryptoControl
	}
	result, err = tx.ExecContext(ctx, "INSERT INTO crypto_observations VALUES (?,?)", slot, string(data))
	if err != nil || requireOneAIReservation(result) != nil {
		return errCryptoControl
	}
	return nil
}
