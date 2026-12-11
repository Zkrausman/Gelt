package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const AIGrossMonthlyLimitMicroUSD int64 = 90_000_000

var (
	ErrAIBudgetExceeded = errors.New("AI monthly gross reservation limit exceeded")
	ErrAIUsageOverrun   = errors.New("actual AI gross usage exceeded its reservation")
	ErrAIReservation    = errors.New("invalid AI budget reservation state")
)

const maxInt64 = int64(1<<63 - 1)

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
}

// RecordAIUsage persists non-content telemetry for a completed offline/mock receipt.
func (s *Store) RecordAIUsage(ctx context.Context, receipt AIUsageReceipt, now time.Time) error {
	if receipt.ReservationID == "" || receipt.SnapshotVersion == "" || receipt.Model == "" || receipt.Effort == "" || now.IsZero() || receipt.LatencyMillis < 0 || receipt.InputTokens < 0 || receipt.OutputTokens < 0 || receipt.CachedInputTokens < 0 || receipt.CachedInputTokens > receipt.InputTokens || receipt.ReasoningTokens < 0 || receipt.ReasoningTokens > receipt.OutputTokens || receipt.BilledInputTokens != receipt.InputTokens-receipt.CachedInputTokens || receipt.BilledOutputTokens != receipt.OutputTokens || receipt.EstimatedMicroUSD < 0 {
		return errors.New("invalid AI usage receipt")
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO ai_usage_receipts(reservation_id, snapshot_version, model, effort, latency_ms, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, billed_input_tokens, billed_output_tokens, estimated_microusd, recorded_at) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM ai_budget_reservations WHERE id = ?)`, receipt.ReservationID, receipt.SnapshotVersion, receipt.Model, receipt.Effort, receipt.LatencyMillis, receipt.InputTokens, receipt.OutputTokens, receipt.CachedInputTokens, receipt.ReasoningTokens, receipt.BilledInputTokens, receipt.BilledOutputTokens, receipt.EstimatedMicroUSD, now.UTC().Format(time.RFC3339Nano), receipt.ReservationID)
	if err != nil {
		return fmt.Errorf("persist AI usage receipt: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return fmt.Errorf("AI reservation missing or usage receipt already exists: %w", err)
	}
	return nil
}

// ReserveAIUsage atomically reserves a conservative gross estimate before any dispatch.
// The monthly cap is fixed in code and cannot be raised through configuration.
func (s *Store) ReserveAIUsage(ctx context.Context, id string, amountMicroUSD int64, now time.Time) error {
	if id == "" || now.IsZero() || amountMicroUSD <= 0 || amountMicroUSD > AIGrossMonthlyLimitMicroUSD {
		return ErrAIBudgetExceeded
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

// MarkAIUsageUnknown retains the reservation when a request's outcome is uncertain.
func (s *Store) MarkAIUsageUnknown(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE ai_budget_reservations SET status = 'unknown' WHERE id = ? AND status = 'reserved'`, id)
	if err != nil {
		return fmt.Errorf("mark AI usage unknown: %w", err)
	}
	return requireOneAIReservation(result)
}

// ReconcileAIUsage replaces a reservation with explicit actual gross usage. If actual
// usage exceeded the reservation, it is still recorded truthfully and future admission
// is blocked; ErrAIBudgetExceeded reports the overrun after the durable update.
func (s *Store) ReconcileAIUsage(ctx context.Context, id string, actualMicroUSD int64, now time.Time) error {
	if actualMicroUSD < 0 {
		return ErrAIReservation
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin AI usage reconciliation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var month, status string
	var reserved int64
	err = tx.QueryRowContext(ctx, `SELECT month, status, reserved_microusd FROM ai_budget_reservations WHERE id = ?`, id).Scan(&month, &status, &reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAIReservation
	}
	if err != nil {
		return fmt.Errorf("load AI reservation: %w", err)
	}
	if status == "reconciled" {
		var previous int64
		if err = tx.QueryRowContext(ctx, `SELECT actual_microusd FROM ai_budget_reservations WHERE id = ?`, id).Scan(&previous); err != nil {
			return fmt.Errorf("load prior AI usage: %w", err)
		}
		if previous == actualMicroUSD {
			return nil
		}
		return ErrAIReservation
	}
	if status != "reserved" && status != "unknown" {
		return ErrAIReservation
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
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit AI reconciliation: %w", err)
	}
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
