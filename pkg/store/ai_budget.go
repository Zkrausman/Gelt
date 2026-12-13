package store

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
)

const AIGrossMonthlyLimitMicroUSD int64 = 90_000_000

var (
	ErrAIBudgetExceeded           = errors.New("AI monthly gross reservation limit exceeded")
	ErrAIBudgetPaused             = fmt.Errorf("%w: admissions paused after a known usage overrun", ErrAIBudgetExceeded)
	ErrAIUsageOverrun             = errors.New("actual AI gross usage exceeded its reservation")
	ErrAIUsageEvidenceUnavailable = errors.New("AI usage reconciliation requires a persisted known-usage receipt")
	ErrAIReservation              = errors.New("invalid AI budget reservation state")
)

const maxInt64 = int64(1<<63 - 1)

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

// AIUsageReceipt contains model/latency/token accounting only; prompt and response
// content are deliberately not persisted here.
type AIUsageReceipt struct {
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
	ActualMicroUSD     int64
}

// RecordAIUsage persists non-content telemetry and the validated actual amount for a
// completed offline/mock receipt. The amount is recorded on the reservation in the
// same transaction so reconciliation cannot accept an unproven caller value.
func (s *Store) RecordAIUsage(ctx context.Context, receipt AIUsageReceipt, now time.Time) error {
	if receipt.ReservationID == "" || receipt.SnapshotVersion == "" || receipt.Model == "" || receipt.Effort == "" || now.IsZero() || receipt.LatencyMillis < 0 || receipt.InputTokens < 0 || receipt.OutputTokens < 0 || receipt.CachedInputTokens < 0 || receipt.CachedInputTokens > receipt.InputTokens || receipt.ReasoningTokens < 0 || receipt.ReasoningTokens > receipt.OutputTokens || receipt.BilledInputTokens != receipt.InputTokens-receipt.CachedInputTokens || receipt.BilledOutputTokens != receipt.OutputTokens || receipt.EstimatedMicroUSD < 0 || receipt.ActualMicroUSD < 0 {
		return errors.New("invalid AI usage receipt")
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin AI usage receipt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var reserved int64
	var status string
	var actual sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT reserved_microusd, status, actual_microusd FROM ai_budget_reservations WHERE id = ?`, receipt.ReservationID).Scan(&reserved, &status, &actual); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAIReservation
		}
		return fmt.Errorf("load AI reservation for usage receipt: %w", err)
	}
	if status != "reserved" && status != "unknown" {
		return ErrAIReservation
	}
	if actual.Valid && actual.Int64 != receipt.ActualMicroUSD {
		return ErrAIReservation
	}
	if status == "unknown" && !actual.Valid {
		return ErrAIUsageEvidenceUnavailable
	}
	if receipt.ActualMicroUSD > reserved {
		guard.paused = true
		if !actual.Valid {
			return ErrAIUsageEvidenceUnavailable
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET actual_microusd = ? WHERE id = ? AND status IN ('reserved', 'unknown') AND (actual_microusd IS NULL OR actual_microusd = ?)`, receipt.ActualMicroUSD, receipt.ReservationID, receipt.ActualMicroUSD)
	if err != nil {
		return fmt.Errorf("persist actual AI usage amount: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return fmt.Errorf("AI reservation missing or actual usage conflicts: %w", err)
	}
	result, err = tx.ExecContext(ctx, `INSERT INTO ai_usage_receipts(reservation_id, snapshot_version, model, effort, latency_ms, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, billed_input_tokens, billed_output_tokens, estimated_microusd, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, receipt.ReservationID, receipt.SnapshotVersion, receipt.Model, receipt.Effort, receipt.LatencyMillis, receipt.InputTokens, receipt.OutputTokens, receipt.CachedInputTokens, receipt.ReasoningTokens, receipt.BilledInputTokens, receipt.BilledOutputTokens, receipt.EstimatedMicroUSD, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("persist AI usage receipt: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return fmt.Errorf("AI usage receipt already exists: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit AI usage receipt: %w", err)
	}
	return nil
}

// ReserveAIUsage atomically reserves a conservative gross estimate before any dispatch.
// The monthly cap is fixed in code and cannot be raised through configuration.
func (s *Store) ReserveAIUsage(ctx context.Context, id string, amountMicroUSD int64, now time.Time) error {
	if id == "" || now.IsZero() || amountMicroUSD <= 0 || amountMicroUSD > AIGrossMonthlyLimitMicroUSD {
		return ErrAIBudgetExceeded
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.paused {
		return ErrAIBudgetPaused
	}
	month := now.UTC().Format("2006-01")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin AI budget reservation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO ai_monthly_budget(month, reserved_microusd, spent_microusd) VALUES (?, 0, 0)`, month); err != nil {
		return fmt.Errorf("initialize AI monthly budget: %w", err)
	}
	var paused int
	if err = tx.QueryRowContext(ctx, `SELECT paused FROM ai_budget_admission_state WHERE singleton = 1`).Scan(&paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("AI budget admission state missing: %w", ErrAIBudgetExceeded)
		}
		return fmt.Errorf("read AI budget admission state: %w", err)
	}
	if paused != 0 {
		guard.paused = true
		return ErrAIBudgetPaused
	}
	var unresolvedOverrun int
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM ai_budget_reservations WHERE actual_microusd IS NOT NULL AND actual_microusd > reserved_microusd)`).Scan(&unresolvedOverrun); err != nil {
		return fmt.Errorf("read known AI overrun liability: %w", err)
	}
	if unresolvedOverrun != 0 {
		guard.paused = true
		return ErrAIBudgetPaused
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_monthly_budget SET reserved_microusd = reserved_microusd + ? WHERE month = ? AND spent_microusd + reserved_microusd + ? <= ?`, amountMicroUSD, month, amountMicroUSD, AIGrossMonthlyLimitMicroUSD)
	if err != nil {
		return fmt.Errorf("reserve AI monthly budget: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read AI budget reservation result: %w", err)
	}
	if rows != 1 {
		return ErrAIBudgetExceeded
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ai_budget_reservations(id, month, reserved_microusd, status, actual_microusd, created_at) VALUES (?, ?, ?, 'reserved', NULL, ?)`, id, month, amountMicroUSD, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("write AI reservation receipt: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit AI reservation: %w", err)
	}
	return nil
}

// RecordKnownAIUsageOverrun latches local admission closed before trying to
// persist a known liability. The database marker blocks new processes when it
// can be written; the in-process latch still protects reopened handles if all
// durable writes fail.
func (s *Store) RecordKnownAIUsageOverrun(ctx context.Context, id string, reservedMicroUSD, actualMicroUSD int64) error {
	if id == "" || reservedMicroUSD <= 0 || actualMicroUSD <= reservedMicroUSD {
		return ErrAIReservation
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.paused = true
	if err := s.recordKnownAIUsageOverrunLocked(ctx, id, reservedMicroUSD, actualMicroUSD); err != nil {
		return fmt.Errorf("could not persist known AI overrun liability; admissions remain blocked only in this process and a process restart cannot be guaranteed to stay blocked: %w", err)
	}
	return nil
}

func (s *Store) recordKnownAIUsageOverrunLocked(ctx context.Context, id string, reservedMicroUSD, actualMicroUSD int64) error {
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
	return ErrAIReservation
}

// MarkAIUsageUnknown retains the reservation when a request's outcome is uncertain.
func (s *Store) MarkAIUsageUnknown(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown' WHERE id = ? AND status IN ('reserved', 'unknown')`, id)
	if err != nil {
		return fmt.Errorf("mark AI usage unknown: %w", err)
	}
	return requireOneAIReservation(result)
}

// ReconcileAIUsage settles only an amount previously persisted by RecordAIUsage or a
// known-overrun marker. If actual usage exceeded the reservation, it is still recorded
// truthfully and future admission is paused; ErrAIUsageOverrun reports the discrepancy
// after the durable update.
func (s *Store) ReconcileAIUsage(ctx context.Context, id string, actualMicroUSD int64, now time.Time) (resultErr error) {
	if actualMicroUSD < 0 {
		return ErrAIReservation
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
		return ErrAIReservation
	}
	if err != nil {
		return fmt.Errorf("load AI reservation: %w", err)
	}
	if status == "reconciled" {
		if priorActual.Valid && priorActual.Int64 == actualMicroUSD {
			return nil
		}
		return ErrAIReservation
	}
	if status != "reserved" && status != "unknown" {
		return ErrAIReservation
	}
	if !priorActual.Valid {
		return ErrAIUsageEvidenceUnavailable
	}
	if priorActual.Int64 != actualMicroUSD {
		return ErrAIReservation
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
		return ErrAIUsageOverrun
	}
	return nil
}

func requireOneAIReservation(result sql.Result) error {
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read AI reservation state result: %w", err)
	}
	if rows != 1 {
		return ErrAIReservation
	}
	return nil
}
