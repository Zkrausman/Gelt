package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gelt/pkg/store"
)

// recordValidatedAIUsage is called only after Adapter.Evaluate has decoded and
// validated a completed response. Keeping this transition private prevents a
// Store caller from turning an in-flight reservation into spendable actual usage
// by writing a fabricated receipt.
func recordValidatedAIUsage(ctx context.Context, budget *store.Store, receipt store.AIUsageReceipt, actualMicroUSD int64, now time.Time) error {
	if budget == nil || receipt.ReservationID == "" || receipt.SnapshotVersion == "" || receipt.Model == "" || receipt.Effort == "" || now.IsZero() || actualMicroUSD < 0 || receipt.LatencyMillis < 0 || receipt.InputTokens < 0 || receipt.OutputTokens < 0 || receipt.CachedInputTokens < 0 || receipt.CachedInputTokens > receipt.InputTokens || receipt.ReasoningTokens < 0 || receipt.ReasoningTokens > receipt.OutputTokens || receipt.BilledInputTokens != receipt.InputTokens-receipt.CachedInputTokens || receipt.BilledOutputTokens != receipt.OutputTokens || receipt.EstimatedMicroUSD < 0 {
		return errors.New("invalid validated AI usage receipt")
	}
	tx, err := budget.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin validated AI usage receipt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var reserved int64
	var status string
	var priorActual sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT reserved_microusd, status, actual_microusd FROM ai_budget_reservations WHERE id = ?`, receipt.ReservationID).Scan(&reserved, &status, &priorActual); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrAIReservation
		}
		return fmt.Errorf("load reservation for validated AI usage: %w", err)
	}
	if status != "reserved" && status != "unknown" {
		return store.ErrAIReservation
	}
	if priorActual.Valid && priorActual.Int64 != actualMicroUSD {
		return store.ErrAIReservation
	}
	if status == "unknown" && !priorActual.Valid {
		return store.ErrAIUsageEvidenceUnavailable
	}
	if actualMicroUSD > reserved && !priorActual.Valid {
		return store.ErrAIUsageEvidenceUnavailable
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET actual_microusd = ? WHERE id = ? AND status IN ('reserved', 'unknown') AND (actual_microusd IS NULL OR actual_microusd = ?)`, actualMicroUSD, receipt.ReservationID, actualMicroUSD)
	if err != nil {
		return fmt.Errorf("persist validated AI actual amount: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read validated AI actual result: %w", err)
	}
	if rows != 1 {
		return store.ErrAIReservation
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_usage_receipts(reservation_id, snapshot_version, model, effort, latency_ms, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, billed_input_tokens, billed_output_tokens, estimated_microusd, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, receipt.ReservationID, receipt.SnapshotVersion, receipt.Model, receipt.Effort, receipt.LatencyMillis, receipt.InputTokens, receipt.OutputTokens, receipt.CachedInputTokens, receipt.ReasoningTokens, receipt.BilledInputTokens, receipt.BilledOutputTokens, receipt.EstimatedMicroUSD, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("persist validated AI usage receipt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit validated AI usage receipt: %w", err)
	}
	return nil
}
