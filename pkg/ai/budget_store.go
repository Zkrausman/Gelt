//go:build legacy_parked

package ai

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const aiGrossMonthlyLimitMicroUSD int64 = 90_000_000

const aiBudgetFallbackPersistenceTimeout = 2 * time.Second

const (
	aiUnquantifiedReasonCost       = "reported_cost_uncomputable"
	aiUnquantifiedReasonUsageCount = "usage_count_out_of_range"
)

var (
	errAIBudgetExceeded           = errors.New("AI gross budget admission denied")
	errAIBudgetPaused             = fmt.Errorf("%w (dispatch paused)", errAIBudgetExceeded)
	errAIUsageOverrun             = errors.New("actual AI gross usage exceeded its reservation")
	errAIUsageEvidenceUnavailable = errors.New("AI usage reconciliation requires a persisted known-usage receipt")
	errAIReservation              = errors.New("invalid AI budget reservation state")
)

type aiBudgetAdmissionGuard struct {
	mu     sync.Mutex
	paused bool
}

var aiBudgetAdmissionGuards sync.Map

func aiBudgetAdmissionGuardForDSN(dsn string) *aiBudgetAdmissionGuard {
	key := aiBudgetDatabaseKey(dsn)
	if key == "" {
		return &aiBudgetAdmissionGuard{}
	}
	guard := &aiBudgetAdmissionGuard{}
	actual, _ := aiBudgetAdmissionGuards.LoadOrStore(key, guard)
	return actual.(*aiBudgetAdmissionGuard)
}

func aiBudgetDatabaseKey(dsn string) string {
	if dsn == "" || dsn == ":memory:" {
		return ""
	}
	path := dsn
	if strings.HasPrefix(path, "file:") {
		path = strings.TrimPrefix(path, "file:")
		query := ""
		if index := strings.IndexByte(path, '?'); index >= 0 {
			query = path[index+1:]
			path = path[:index]
		}
		if strings.EqualFold(path, ":memory:") || path == "" {
			if strings.Contains(strings.ToLower(query), "mode=memory") || path == ":memory:" {
				return "sqlite-memory:" + dsn
			}
			return ""
		}
		if strings.Contains(strings.ToLower(query), "mode=memory") {
			return "sqlite-memory:" + dsn
		}
		if decoded, err := url.PathUnescape(path); err == nil {
			path = decoded
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	}
	return filepath.Clean(absolute)
}

// aiUsageReceipt contains token accounting only; prompt and response content
// are deliberately not persisted.
type aiUsageReceipt struct {
	ReservationID      string
	SnapshotVersion    string
	Model              string
	Effort             string
	LatencyMillis      int64
	InputTokens        int64
	OutputTokens       int64
	CachedInputTokens  int64
	ReasoningTokens    int64
	BilledInputTokens  int64
	BilledOutputTokens int64
	EstimatedMicroUSD  int64
}

// BudgetStore owns the single SQLite connection for the offline/mock AI budget
// ledger. Mutation methods are unexported and live beside the adapter package.
type BudgetStore struct {
	db                *sql.DB
	aiBudgetAdmission *aiBudgetAdmissionGuard
}

// NewBudgetStore opens the persistent offline/mock AI budget ledger.
func NewBudgetStore(dsn string) (*BudgetStore, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open AI budget database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping AI budget database: %w", err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure AI budget database: %w", err)
	}
	budget := &BudgetStore{db: db, aiBudgetAdmission: aiBudgetAdmissionGuardForDSN(dsn)}
	if err := budget.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate AI budget database: %w", err)
	}
	return budget, nil
}

// Close releases the budget store's SQLite connection.
func (s *BudgetStore) Close() error { return s.db.Close() }

func (s *BudgetStore) migrate() error {
	query := `
	CREATE TABLE IF NOT EXISTS ai_monthly_budget (
		month TEXT PRIMARY KEY,
		reserved_microusd INTEGER NOT NULL CHECK (reserved_microusd >= 0),
		spent_microusd INTEGER NOT NULL CHECK (spent_microusd >= 0)
	);
	CREATE TABLE IF NOT EXISTS ai_budget_reservations (
		id TEXT PRIMARY KEY,
		month TEXT NOT NULL,
		reserved_microusd INTEGER NOT NULL CHECK (reserved_microusd > 0),
		status TEXT NOT NULL CHECK (status IN ('reserved', 'unknown', 'reconciled')),
		actual_microusd INTEGER,
		created_at TEXT NOT NULL,
		reconciled_at TEXT
	);
	CREATE TABLE IF NOT EXISTS ai_budget_overrun_latches (
		reservation_id TEXT PRIMARY KEY,
		reserved_microusd INTEGER NOT NULL CHECK (reserved_microusd > 0),
		actual_microusd INTEGER NOT NULL CHECK (actual_microusd > reserved_microusd)
	);
	CREATE TABLE IF NOT EXISTS ai_budget_dispatches (
		reservation_id TEXT PRIMARY KEY REFERENCES ai_budget_reservations(id),
		phase TEXT NOT NULL CHECK (phase IN ('hold', 'ready', 'consumed', 'retryable', 'settled')),
		owner_hash BLOB UNIQUE CHECK (length(owner_hash) = 32),
		receipt_hash BLOB CHECK (length(receipt_hash) = 32),
		CHECK (phase = 'settled' OR (phase = 'hold') = (owner_hash IS NULL))
	) STRICT;
	CREATE UNIQUE INDEX IF NOT EXISTS ai_budget_one_dispatch
		ON ai_budget_dispatches((1)) WHERE phase IN ('ready', 'consumed');
	CREATE TABLE IF NOT EXISTS ai_budget_unquantified_latches (
		reservation_id TEXT PRIMARY KEY,
		month TEXT NOT NULL,
		reserved_microusd INTEGER NOT NULL CHECK (reserved_microusd > 0),
		reason TEXT NOT NULL CHECK (reason IN ('reported_cost_uncomputable', 'usage_count_out_of_range'))
	);
	CREATE TABLE IF NOT EXISTS ai_usage_receipts (
		reservation_id TEXT PRIMARY KEY,
		snapshot_version TEXT NOT NULL,
		model TEXT NOT NULL,
		effort TEXT NOT NULL,
		latency_ms INTEGER NOT NULL CHECK (latency_ms >= 0),
		input_tokens INTEGER NOT NULL CHECK (input_tokens >= 0),
		output_tokens INTEGER NOT NULL CHECK (output_tokens >= 0),
		cached_input_tokens INTEGER NOT NULL CHECK (cached_input_tokens >= 0),
		reasoning_tokens INTEGER NOT NULL CHECK (reasoning_tokens >= 0),
		billed_input_tokens INTEGER NOT NULL CHECK (billed_input_tokens >= 0),
		billed_output_tokens INTEGER NOT NULL CHECK (billed_output_tokens >= 0),
		estimated_microusd INTEGER NOT NULL CHECK (estimated_microusd >= 0),
		recorded_at TEXT NOT NULL,
		FOREIGN KEY(reservation_id) REFERENCES ai_budget_reservations(id)
	);
	CREATE TABLE IF NOT EXISTS ai_budget_admission_state (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		paused INTEGER NOT NULL CHECK (paused IN (0, 1))
	);
	INSERT OR IGNORE INTO ai_budget_admission_state(singleton, paused)
	SELECT 1, 0 WHERE NOT EXISTS (SELECT 1 FROM ai_monthly_budget)
		AND NOT EXISTS (SELECT 1 FROM ai_budget_reservations);
	UPDATE ai_budget_admission_state
	SET paused = 1
	WHERE singleton = 1 AND (
		EXISTS (
			SELECT 1 FROM ai_budget_reservations
			WHERE status = 'reconciled' AND actual_microusd > reserved_microusd
		)
		OR EXISTS (SELECT 1 FROM ai_budget_overrun_latches)
		OR EXISTS (SELECT 1 FROM ai_budget_unquantified_latches)
	);`
	_, err := s.db.Exec(query)
	return err
}

// Only the admitting caller has the random nonce. A reopened handle can
// reconcile recorded evidence but cannot reconstruct a dispatch permit.
type aiDispatchPermit struct {
	scope                   grossScope
	id, month, nonce        string
	snapshot, model, effort string
	reserved                int64
}

func (p aiDispatchPermit) hash() []byte {
	sum := sha256.Sum256(fmt.Appendf(nil, "ai-dispatch/v1 %q %q %q %q %q %q %d",
		p.id, p.month, p.nonce, p.snapshot, p.model, p.effort, p.reserved))
	if p.scope.complete {
		sum = sha256.Sum256(fmt.Appendf(sum[:], " scope/v1 %q %q %d %d", p.scope.identity, p.scope.month, p.scope.priorLocal, p.scope.outside))
	}
	return sum[:]
}

func (s *BudgetStore) reserveAIDispatch(ctx context.Context, id string, amount int64, now time.Time, snapshot Snapshot) (aiDispatchPermit, error) {
	return s.reserveScopedDispatch(ctx, id, amount, now, snapshot, grossScope{legacy: true})
}

func (s *BudgetStore) reserveScopedDispatch(ctx context.Context, id string, amount int64, now time.Time, snapshot Snapshot, scope grossScope) (aiDispatchPermit, error) {
	p := aiDispatchPermit{scope: scope, id: id, month: now.UTC().Format("2006-01"), nonce: rand.Text(), reserved: amount,
		snapshot: snapshot.Version, model: snapshot.PinnedModel, effort: snapshot.PinnedEffort}
	return p, s.reserveAIBudget(ctx, id, amount, now, p.hash(), scope)
}

// An accounting-only hold never grants permission to call a transport.
func (s *BudgetStore) reserveAIUsage(ctx context.Context, id string, amountMicroUSD int64, now time.Time) error {
	return s.reserveAIBudget(ctx, id, amountMicroUSD, now, nil, grossScope{legacy: true})
}

// SQLite starts deferred transactions by default. Take the writer lock before
// any observation used to authorize a transition, without touching a row or
// changing connection settings. A late observer must read the winner's commit.
func (s *BudgetStore) beginBudgetWrite(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_budget_dispatches SET phase = phase WHERE 0`); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("lock AI budget ledger: %w", err)
	}
	return tx, nil
}

func (s *BudgetStore) reserveAIBudget(ctx context.Context, id string, amountMicroUSD int64, now time.Time, owner []byte, scope grossScope) error {
	if id == "" || now.IsZero() || amountMicroUSD <= 0 || amountMicroUSD > aiGrossMonthlyLimitMicroUSD {
		return errAIBudgetExceeded
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.paused {
		return errAIBudgetPaused
	}
	month := now.UTC().Format("2006-01")
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return fmt.Errorf("begin AI budget reservation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Legacy reserved rows cannot rule out dispatch. Legacy unknown rows
	// can also be the last successful write after an unrecorded overrun.
	// Only explicit accounting holds and classified retries are unambiguous.
	var blocked bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM ai_budget_dispatches WHERE phase IN ('ready','consumed')
		UNION ALL
		SELECT 1 FROM ai_budget_reservations r LEFT JOIN ai_budget_dispatches d ON d.reservation_id = r.id
		WHERE (r.status = 'reserved' AND (r.month < ? OR d.phase IS NOT 'hold'))
			OR (r.status = 'unknown' AND COALESCE(d.phase, '') NOT IN ('hold', 'retryable'))
	)`, month).Scan(&blocked); err != nil {
		return fmt.Errorf("check outstanding AI dispatches: %w", err)
	}
	if blocked {
		return errAIBudgetPaused
	}
	if err := guard.checkAdmission(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO ai_monthly_budget(month, reserved_microusd, spent_microusd) VALUES (?, 0, 0)`, month); err != nil {
		return fmt.Errorf("initialize AI monthly budget: %w", err)
	}
	if err := verifyAIMonth(ctx, tx, month); err != nil {
		return err
	}
	if err := checkGrossScope(ctx, tx, scope, month, amountMicroUSD, false); err != nil {
		return err
	}
	// Subtraction bounds avoid overflow in an aggregate sum and reject negative
	// ledger components before the reservation amount is added.
	result, err := tx.ExecContext(ctx, `UPDATE ai_monthly_budget
		SET reserved_microusd = reserved_microusd + ?
		WHERE month = ?
			AND spent_microusd >= 0
			AND reserved_microusd >= 0
			AND spent_microusd <= ?
			AND reserved_microusd <= ? - spent_microusd
			AND ? <= ? - spent_microusd - reserved_microusd`, amountMicroUSD, month, aiGrossMonthlyLimitMicroUSD, aiGrossMonthlyLimitMicroUSD, amountMicroUSD, aiGrossMonthlyLimitMicroUSD)
	if err != nil {
		return fmt.Errorf("reserve AI monthly budget: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read AI budget reservation result: %w", err)
	}
	if rows != 1 {
		return errAIBudgetExceeded
	}
	result, err = tx.ExecContext(ctx, `INSERT INTO ai_budget_reservations(id, month, reserved_microusd, status, actual_microusd, created_at) VALUES (?, ?, ?, 'reserved', NULL, ?)`, id, month, amountMicroUSD, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("write AI reservation receipt: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	phase := "hold"
	if owner != nil {
		phase = "ready"
	}
	result, err = tx.ExecContext(ctx, `INSERT INTO ai_budget_dispatches(reservation_id, phase, owner_hash) VALUES (?, ?, ?)`, id, phase, owner)
	if err != nil {
		return fmt.Errorf("write AI dispatch fence: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit AI reservation: %w", err)
	}
	return nil
}

// Called with the process guard and SQLite writer lock held. A competing
// dispatch is transient and must never latch an independent operator pause.
func (guard *aiBudgetAdmissionGuard) checkAdmission(ctx context.Context, tx *sql.Tx) error {
	var paused bool
	if err := tx.QueryRowContext(ctx, `SELECT paused <> 0 OR EXISTS (
		SELECT 1 FROM ai_budget_overrun_latches
		UNION ALL SELECT 1 FROM ai_budget_unquantified_latches
		UNION ALL SELECT 1 FROM ai_budget_reservations WHERE actual_microusd > reserved_microusd
	) FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
		return fmt.Errorf("read AI budget admission state: %w", errors.Join(errAIBudgetPaused, err))
	}
	if paused {
		guard.paused = true
		return errAIBudgetPaused
	}
	return nil
}

// A missing or inconsistent monthly aggregate must not create fresh headroom.
func verifyAIMonth(ctx context.Context, tx *sql.Tx, month string) error {
	var matches bool
	err := tx.QueryRowContext(ctx, `SELECT b.reserved_microusd = a.held AND b.spent_microusd = a.spent
		FROM ai_monthly_budget b CROSS JOIN (
			SELECT COALESCE(SUM(CASE WHEN status <> 'reconciled' THEN reserved_microusd END), 0) held,
				COALESCE(SUM(CASE WHEN status = 'reconciled' THEN actual_microusd END), 0) spent
			FROM ai_budget_reservations WHERE month = ?
		) a WHERE b.month = ?`, month, month).Scan(&matches)
	if err != nil || !matches {
		return fmt.Errorf("inconsistent AI monthly budget: %w", errors.Join(errAIBudgetPaused, err))
	}
	return nil
}

func (s *BudgetStore) consumeAIDispatch(ctx context.Context, p aiDispatchPermit, now func() time.Time) error {
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.paused {
		return errAIBudgetPaused
	}
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := guard.checkAdmission(ctx, tx); err != nil {
		return err
	}
	if err := verifyAIMonth(ctx, tx, p.month); err != nil {
		return err
	}
	if err := checkGrossScope(ctx, tx, p.scope, p.month, 0, true); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_budget_dispatches SET phase = 'consumed'
		WHERE reservation_id = ? AND phase = 'ready' AND owner_hash = ? AND receipt_hash IS NULL
		AND NOT EXISTS (SELECT 1 FROM ai_usage_receipts WHERE reservation_id = ?)
		AND EXISTS (
			SELECT 1 FROM ai_budget_reservations r JOIN ai_monthly_budget b ON b.month = r.month
			WHERE r.id = ? AND r.month = ? AND r.reserved_microusd = ? AND r.status = 'reserved'
				AND r.actual_microusd IS NULL AND b.reserved_microusd >= r.reserved_microusd
				AND b.spent_microusd <= ? - b.reserved_microusd
		)`, p.id, p.hash(), p.id, p.id, p.month, p.reserved, aiGrossMonthlyLimitMicroUSD)
	if err != nil {
		return fmt.Errorf("consume AI dispatch permit: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	if at := now(); at.IsZero() || at.UTC().Format("2006-01") != p.month {
		return errAIBudgetPaused
	}
	return tx.Commit()
}

// recordKnownAIUsageOverrun latches local admission closed before trying to
// persist a known liability. If the reservation row cannot store the overrun,
// a separate durable latch blocks later processes from opening admission.
func (s *BudgetStore) recordKnownAIUsageOverrun(ctx context.Context, id string, reservedMicroUSD, actualMicroUSD int64) error {
	if id == "" || reservedMicroUSD <= 0 || actualMicroUSD <= reservedMicroUSD {
		return errAIReservation
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.paused = true
	if err := s.recordKnownAIUsageOverrunLocked(ctx, id, reservedMicroUSD, actualMicroUSD); err != nil {
		latchErr := s.persistKnownAIUsageOverrunLatch(ctx, id, reservedMicroUSD, actualMicroUSD)
		if latchErr == nil {
			return fmt.Errorf("could not write the reservation overrun marker; durable global overrun latch persisted: %w", err)
		}
		return fmt.Errorf("could not persist known AI overrun liability; recovery of the amount after a process restart cannot be guaranteed: %w", errors.Join(err, latchErr))
	}
	return nil
}

func (s *BudgetStore) recordKnownAIUsageOverrunLocked(ctx context.Context, id string, reservedMicroUSD, actualMicroUSD int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown', actual_microusd = ? WHERE id = ? AND reserved_microusd = ? AND status IN ('reserved', 'unknown') AND (actual_microusd IS NULL OR actual_microusd = ?)`, actualMicroUSD, id, reservedMicroUSD, actualMicroUSD)
	if err != nil {
		return fmt.Errorf("persist known AI overrun liability: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read known AI overrun liability result: %w", err)
	}
	if rows == 1 {
		return nil
	}
	var status string
	var reserved int64
	var previous sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, id).Scan(&status, &reserved, &previous); err != nil {
		return fmt.Errorf("verify known AI overrun liability: %w", err)
	}
	if status == "reconciled" && reserved == reservedMicroUSD && previous.Valid && previous.Int64 == actualMicroUSD {
		return nil
	}
	return errAIReservation
}

func (s *BudgetStore) persistKnownAIUsageOverrunLatch(ctx context.Context, id string, reservedMicroUSD, actualMicroUSD int64) error {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO ai_budget_overrun_latches(reservation_id, reserved_microusd, actual_microusd)
		SELECT ?, ?, ?
		WHERE EXISTS (
			SELECT 1 FROM ai_budget_reservations
			WHERE id = ? AND reserved_microusd = ?
				AND status IN ('reserved', 'unknown')
				AND (actual_microusd IS NULL OR actual_microusd = ?)
		)
		ON CONFLICT(reservation_id) DO NOTHING
	`, id, reservedMicroUSD, actualMicroUSD, id, reservedMicroUSD, actualMicroUSD)
	if err != nil {
		return fmt.Errorf("persist durable AI overrun latch: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read durable AI overrun latch result: %w", err)
	}
	if rows == 1 {
		return nil
	}
	var existingReserved, existingActual int64
	if err := s.db.QueryRowContext(ctx, `SELECT reserved_microusd, actual_microusd FROM ai_budget_overrun_latches WHERE reservation_id = ?`, id).Scan(&existingReserved, &existingActual); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errAIReservation
		}
		return fmt.Errorf("verify durable AI overrun latch: %w", err)
	}
	if existingReserved != reservedMicroUSD || existingActual != actualMicroUSD {
		return errAIReservation
	}
	return nil
}

// recordUnquantifiedAIUsage preserves a valid reported usage outcome whose
// amount cannot fit the accounting representation. The reservation remains
// unknown and held; no estimated amount is written as actual spend.
func (s *BudgetStore) recordUnquantifiedAIUsage(ctx context.Context, id string, reservedMicroUSD int64, reason string) error {
	if id == "" || reservedMicroUSD <= 0 || reservedMicroUSD > aiGrossMonthlyLimitMicroUSD ||
		(reason != aiUnquantifiedReasonCost && reason != aiUnquantifiedReasonUsageCount) {
		return errAIReservation
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.paused = true

	tx, err := s.db.BeginTx(ctx, nil)
	var primaryErr error
	if err != nil {
		primaryErr = fmt.Errorf("begin unquantified AI liability transaction: %w", err)
	} else {
		var month, status string
		var storedReserved int64
		var actual sql.NullInt64
		err = tx.QueryRowContext(ctx, `SELECT month, status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, id).Scan(&month, &status, &storedReserved, &actual)
		if errors.Is(err, sql.ErrNoRows) {
			err = errAIReservation
		}
		if err == nil && (storedReserved != reservedMicroUSD || (status != "reserved" && status != "unknown") || actual.Valid) {
			err = errAIReservation
		}
		if err == nil {
			var result sql.Result
			result, err = tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown' WHERE id = ? AND month = ? AND reserved_microusd = ? AND status IN ('reserved', 'unknown') AND actual_microusd IS NULL`, id, month, reservedMicroUSD)
			if err == nil {
				err = requireOneAIReservation(result)
			}
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO ai_budget_unquantified_latches(reservation_id, month, reserved_microusd, reason) VALUES (?, ?, ?, ?) ON CONFLICT(reservation_id) DO NOTHING`, id, month, reservedMicroUSD, reason)
		}
		if err == nil {
			var latchMonth, latchReason string
			var latchReserved int64
			err = tx.QueryRowContext(ctx, `SELECT month, reserved_microusd, reason FROM ai_budget_unquantified_latches WHERE reservation_id = ?`, id).Scan(&latchMonth, &latchReserved, &latchReason)
			if err == nil && (latchMonth != month || latchReserved != reservedMicroUSD || latchReason != reason) {
				err = errAIReservation
			}
		}
		if err == nil {
			var result sql.Result
			result, err = tx.ExecContext(ctx, `UPDATE ai_budget_admission_state SET paused = 1 WHERE singleton = 1`)
			if err == nil {
				err = requireOneAIReservation(result)
			}
		}
		if err == nil {
			err = tx.Commit()
			if err == nil {
				return nil
			}
		}
		primaryErr = fmt.Errorf("persist reservation-scoped unquantified AI liability: %w", err)
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			primaryErr = errors.Join(primaryErr, fmt.Errorf("rollback unquantified AI liability transaction: %w", rollbackErr))
		}
	}

	// The global pause must commit before the reservation marker fallback. If
	// this process stops between writes, a cold opener still sees the pause.
	// Do not inherit a canceled request context for this safety persistence, but
	// keep both writes within one bounded deadline.
	fallbackCtx, cancelFallback := context.WithTimeout(context.Background(), aiBudgetFallbackPersistenceTimeout)
	defer cancelFallback()
	pauseResult, pauseErr := s.db.ExecContext(fallbackCtx, `UPDATE ai_budget_admission_state SET paused = 1 WHERE singleton = 1`)
	if pauseErr == nil {
		pauseErr = requireOneAIReservation(pauseResult)
	}
	if pauseErr != nil {
		return fmt.Errorf("could not persist durable AI admission pause; recovery of the liability reason after a process restart cannot be guaranteed: %w", errors.Join(primaryErr, pauseErr))
	}
	statusResult, statusErr := s.db.ExecContext(fallbackCtx, `UPDATE ai_budget_reservations SET status = 'unknown' WHERE id = ? AND reserved_microusd = ? AND status IN ('reserved', 'unknown') AND actual_microusd IS NULL`, id, reservedMicroUSD)
	if statusErr == nil {
		statusErr = requireOneAIReservation(statusResult)
	}
	if statusErr != nil {
		return fmt.Errorf("reservation-scoped unquantified marker failed; durable global admission pause persisted and the original hold remains: %w", errors.Join(primaryErr, statusErr))
	}
	return fmt.Errorf("reservation-scoped unquantified marker failed; durable global admission pause persisted: %w", primaryErr)
}

// markAIUsageUnknown retains the reservation when a request's outcome is uncertain.
func (s *BudgetStore) markAIUsageUnknown(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown'
		WHERE id = ? AND status IN ('reserved', 'unknown') AND actual_microusd IS NULL
		AND EXISTS (SELECT 1 FROM ai_budget_dispatches WHERE reservation_id = ? AND phase = 'hold')`, id, id)
	if err != nil {
		return fmt.Errorf("mark AI usage unknown: %w", err)
	}
	return requireOneAIReservation(result)
}

// Only a consumed owner with an ordinary uncertain result may allow a new
// separately funded ID. A failed liability or receipt write never does so.
func (s *BudgetStore) retainAIDispatch(ctx context.Context, p aiDispatchPermit, retryable bool) error {
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown'
		WHERE id = ? AND month = ? AND reserved_microusd = ? AND status = 'reserved' AND actual_microusd IS NULL
		AND EXISTS (SELECT 1 FROM ai_budget_dispatches WHERE reservation_id = ? AND owner_hash = ?
			AND phase = 'consumed' AND receipt_hash IS NULL)`, p.id, p.month, p.reserved, p.id, p.hash())
	if err != nil {
		return err
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	if retryable {
		result, err = tx.ExecContext(ctx, `UPDATE ai_budget_dispatches SET phase = 'retryable'
			WHERE reservation_id = ? AND owner_hash = ? AND phase = 'consumed' AND receipt_hash IS NULL`, p.id, p.hash())
		if err != nil {
			return err
		}
		if err := requireOneAIReservation(result); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A read only selects a candidate. Reconciliation rechecks the evidence under
// the writer lock. An old read cannot authorize a send or release another ID.
func (s *BudgetStore) recoverAIDispatch(ctx context.Context, now time.Time) error {
	var id string
	var actual int64
	err := s.db.QueryRowContext(ctx, `SELECT r.id, r.actual_microusd
		FROM ai_budget_dispatches d JOIN ai_budget_reservations r ON r.id = d.reservation_id
		WHERE d.phase = 'consumed' AND d.receipt_hash IS NOT NULL
		AND r.status = 'reserved' AND r.actual_microusd <= r.reserved_microusd`).Scan(&id, &actual)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read pending AI receipt: %w", err)
	}
	if err := s.reconcileAIUsage(ctx, id, actual, now); err != nil {
		return fmt.Errorf("recover pending AI receipt: %w", errors.Join(errAIBudgetPaused, err))
	}
	return nil
}

// reconcileAIUsage settles only an amount already persisted by the validated adapter
// completion path or a known-overrun marker. If actual usage exceeded the reservation,
// it is still recorded truthfully and future admission is paused; errAIUsageOverrun
// reports the discrepancy after the durable update.
func (s *BudgetStore) reconcileAIUsage(ctx context.Context, id string, actualMicroUSD int64, now time.Time) (resultErr error) {
	if actualMicroUSD < 0 {
		return errAIReservation
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return fmt.Errorf("begin AI usage reconciliation: %w", err)
	}
	var month, status string
	var reserved int64
	var priorActual sql.NullInt64
	knownOverrun := false
	committed := false
	defer func() {
		rollbackErr := tx.Rollback()
		if !knownOverrun || resultErr == nil || committed {
			return
		}
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, fmt.Errorf("rollback failed AI overrun settlement: %w", rollbackErr))
		}
		if markerErr := s.recordKnownAIUsageOverrunLocked(ctx, id, reserved, actualMicroUSD); markerErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("could not persist known AI overrun liability; recovery of the amount after a process restart cannot be guaranteed: %w", markerErr))
		}
	}()
	err = tx.QueryRowContext(ctx, `SELECT month, status, reserved_microusd, actual_microusd FROM ai_budget_reservations WHERE id = ?`, id).Scan(&month, &status, &reserved, &priorActual)
	if errors.Is(err, sql.ErrNoRows) {
		return errAIReservation
	}
	if err != nil {
		return fmt.Errorf("load AI reservation: %w", err)
	}
	if status == "reconciled" {
		if priorActual.Valid && priorActual.Int64 == actualMicroUSD {
			return nil
		}
		return errAIReservation
	}
	if status != "reserved" && status != "unknown" {
		return errAIReservation
	}
	if !priorActual.Valid {
		return errAIUsageEvidenceUnavailable
	}
	if priorActual.Int64 != actualMicroUSD {
		return errAIReservation
	}
	// Only the known-overrun path pairs an unknown status with an amount.
	if (actualMicroUSD > reserved) != (status == "unknown") {
		return errAIUsageEvidenceUnavailable
	}
	knownOverrun = actualMicroUSD > reserved
	if knownOverrun {
		guard.paused = true
	} else if err := verifyAIReceipt(ctx, tx, id, month, reserved, actualMicroUSD); err != nil {
		return err
	}
	if err := verifyAIMonth(ctx, tx, month); err != nil {
		return err
	}
	var spent int64
	if err = tx.QueryRowContext(ctx, `SELECT spent_microusd FROM ai_monthly_budget WHERE month = ?`, month).Scan(&spent); err != nil {
		return fmt.Errorf("load AI monthly spend before reconciliation: %w", err)
	}
	if actualMicroUSD > maxInt64-spent {
		return errors.New("actual AI gross usage exceeds integer accounting range; reservation retained")
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_monthly_budget SET reserved_microusd = reserved_microusd - ?, spent_microusd = spent_microusd + ? WHERE month = ? AND reserved_microusd >= ?`, reserved, actualMicroUSD, month, reserved)
	if err != nil {
		return fmt.Errorf("apply reconciled AI usage: %w", err)
	}
	if err = requireOneAIReservation(result); err != nil {
		return fmt.Errorf("monthly AI budget ledger mismatch: %w", err)
	}
	result, err = tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'reconciled', actual_microusd = ?, reconciled_at = ? WHERE id = ?`, actualMicroUSD, now.UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return fmt.Errorf("write AI reconciliation receipt: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	result, err = tx.ExecContext(ctx, `UPDATE ai_budget_dispatches SET phase = 'settled'
		WHERE reservation_id = ? AND phase IN ('hold','consumed')`, id)
	if err != nil {
		return fmt.Errorf("settle AI dispatch: %w", err)
	}
	// Legacy overrun markers predate permits. The permanent pause below
	// remains mandatory even for those rows.
	if !knownOverrun {
		if err := requireOneAIReservation(result); err != nil {
			return err
		}
	}
	if actualMicroUSD > reserved {
		result, err = tx.ExecContext(ctx, `UPDATE ai_budget_admission_state SET paused = 1 WHERE singleton = 1`)
		if err != nil {
			return fmt.Errorf("pause AI budget admission after overrun: %w", err)
		}
		if err = requireOneAIReservation(result); err != nil {
			return fmt.Errorf("persist AI budget admission pause: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit AI reconciliation: %w", err)
	}
	committed = true
	if actualMicroUSD > reserved {
		return errAIUsageOverrun
	}
	return nil
}

func requireOneAIReservation(result sql.Result) error {
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read AI reservation state result: %w", err)
	}
	if rows != 1 {
		return errAIReservation
	}
	return nil
}
