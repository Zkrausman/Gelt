package ai

import (
	"context"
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

const aiUnquantifiedFallbackPersistenceTimeout = 2 * time.Second

const (
	aiUnquantifiedReasonCost       = "reported_cost_uncomputable"
	aiUnquantifiedReasonUsageCount = "usage_count_out_of_range"
)

var (
	errAIBudgetExceeded           = errors.New("AI monthly gross reservation limit exceeded")
	errAIBudgetPaused             = fmt.Errorf("%w: admissions paused after unresolved usage liability", errAIBudgetExceeded)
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
	INSERT OR IGNORE INTO ai_budget_admission_state(singleton, paused) VALUES (1, 0);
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

// reserveAIUsage atomically reserves a conservative gross estimate before any dispatch.
// The monthly cap is fixed in code and cannot be raised through configuration.
func (s *BudgetStore) reserveAIUsage(ctx context.Context, id string, amountMicroUSD int64, now time.Time) error {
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin AI budget reservation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// A prior UTC-month reservation still marked reserved leaves dispatch and
	// settlement ambiguous. Quarantine admission before creating this month's
	// row; the existing reservation remains the source of truth, with no spend
	// or receipt inferred. Settled and ordinary unknown reservations retain
	// their existing behavior.
	var priorMonthReserved int
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM ai_budget_reservations WHERE status = 'reserved' AND month < ?
	)`, month).Scan(&priorMonthReserved); err != nil {
		return fmt.Errorf("check prior-month AI reservations: %w", err)
	}
	if priorMonthReserved != 0 {
		return errAIBudgetPaused
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO ai_monthly_budget(month, reserved_microusd, spent_microusd) VALUES (?, 0, 0)`, month); err != nil {
		return fmt.Errorf("initialize AI monthly budget: %w", err)
	}
	var paused int
	if err = tx.QueryRowContext(ctx, `SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("AI budget admission state missing: %w", errAIBudgetExceeded)
		}
		return fmt.Errorf("read AI budget admission state: %w", err)
	}
	if paused != 0 {
		guard.paused = true
		return errAIBudgetPaused
	}
	var unresolvedLiability int
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM ai_budget_overrun_latches
		UNION ALL
		SELECT 1 FROM ai_budget_unquantified_latches
		UNION ALL
		SELECT 1 FROM ai_budget_reservations WHERE actual_microusd IS NOT NULL AND actual_microusd > reserved_microusd
	)`).Scan(&unresolvedLiability); err != nil {
		return fmt.Errorf("read unresolved AI usage liability: %w", err)
	}
	if unresolvedLiability != 0 {
		guard.paused = true
		return errAIBudgetPaused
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
	if _, err = tx.ExecContext(ctx, `INSERT INTO ai_budget_reservations(id, month, reserved_microusd, status, actual_microusd, created_at) VALUES (?, ?, ?, 'reserved', NULL, ?)`, id, month, amountMicroUSD, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("write AI reservation receipt: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit AI reservation: %w", err)
	}
	return nil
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
		return fmt.Errorf("could not persist known AI overrun liability; admissions remain blocked only in this process and a process restart cannot be guaranteed to stay blocked: %w", errors.Join(err, latchErr))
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
	fallbackCtx, cancelFallback := context.WithTimeout(context.Background(), aiUnquantifiedFallbackPersistenceTimeout)
	defer cancelFallback()
	pauseResult, pauseErr := s.db.ExecContext(fallbackCtx, `UPDATE ai_budget_admission_state SET paused = 1 WHERE singleton = 1`)
	if pauseErr == nil {
		pauseErr = requireOneAIReservation(pauseResult)
	}
	if pauseErr != nil {
		return fmt.Errorf("could not persist durable AI admission pause; admissions remain blocked only in this process and a process restart cannot be guaranteed to stay blocked: %w", errors.Join(primaryErr, pauseErr))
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
	result, err := s.db.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown' WHERE id = ? AND status IN ('reserved', 'unknown')`, id)
	if err != nil {
		return fmt.Errorf("mark AI usage unknown: %w", err)
	}
	return requireOneAIReservation(result)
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
	tx, err := s.db.BeginTx(ctx, nil)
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
			resultErr = errors.Join(resultErr, fmt.Errorf("could not persist known AI overrun liability; admissions remain blocked only in this process and a process restart cannot be guaranteed to stay blocked: %w", markerErr))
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
	knownOverrun = actualMicroUSD > reserved
	if knownOverrun {
		guard.paused = true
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
	if _, err = tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'reconciled', actual_microusd = ?, reconciled_at = ? WHERE id = ?`, actualMicroUSD, now.UTC().Format(time.RFC3339Nano), id); err != nil {
		return fmt.Errorf("write AI reconciliation receipt: %w", err)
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
