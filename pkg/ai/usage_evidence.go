//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Accounting-only holds cannot supply evidence for a dispatch.
func (s *BudgetStore) recordValidatedAIUsage(ctx context.Context, receipt aiUsageReceipt, actualMicroUSD int64, now time.Time) error {
	return s.recordAIReceipt(ctx, receipt, actualMicroUSD, now, nil)
}

// recordAIReceipt commits the validated counters, actual amount and binding
// together. A dispatch requires the original consumed permit.
func (s *BudgetStore) recordAIReceipt(ctx context.Context, receipt aiUsageReceipt, actualMicroUSD int64, now time.Time, p *aiDispatchPermit) error {
	if receipt.ReservationID == "" || receipt.SnapshotVersion == "" || receipt.Model == "" || receipt.Effort == "" || now.IsZero() || actualMicroUSD < 0 || receipt.LatencyMillis < 0 || receipt.InputTokens < 0 || receipt.OutputTokens < 0 || receipt.CachedInputTokens < 0 || receipt.CachedInputTokens > receipt.InputTokens || receipt.ReasoningTokens < 0 || receipt.ReasoningTokens > receipt.OutputTokens || receipt.BilledInputTokens != receipt.InputTokens-receipt.CachedInputTokens || receipt.BilledOutputTokens != receipt.OutputTokens || receipt.EstimatedMicroUSD < 0 {
		return errors.New("invalid validated AI usage receipt")
	}
	guard := s.aiBudgetAdmission
	guard.mu.Lock()
	defer guard.mu.Unlock()
	tx, err := s.beginBudgetWrite(ctx)
	if err != nil {
		return fmt.Errorf("begin validated AI usage receipt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var reserved int64
	var status, month string
	var priorActual sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT reserved_microusd, status, actual_microusd, month FROM ai_budget_reservations WHERE id = ?`, receipt.ReservationID).Scan(&reserved, &status, &priorActual, &month); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errAIReservation
		}
		return fmt.Errorf("load reservation for validated AI usage: %w", err)
	}
	if status != "reserved" && status != "unknown" {
		return errAIReservation
	}
	if priorActual.Valid && priorActual.Int64 != actualMicroUSD {
		return errAIReservation
	}
	if status == "unknown" && !priorActual.Valid {
		return errAIUsageEvidenceUnavailable
	}
	if actualMicroUSD > reserved && !priorActual.Valid {
		return errAIUsageEvidenceUnavailable
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_budget_reservations SET actual_microusd = ? WHERE id = ? AND status IN ('reserved', 'unknown') AND (actual_microusd IS NULL OR actual_microusd = ?)`, actualMicroUSD, receipt.ReservationID, actualMicroUSD)
	if err != nil {
		return fmt.Errorf("persist validated AI actual amount: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return fmt.Errorf("AI reservation missing or actual usage conflicts: %w", err)
	}
	var owner []byte
	phase := "hold"
	if p != nil {
		if p.id != receipt.ReservationID || p.month != month || p.reserved != reserved ||
			p.snapshot != receipt.SnapshotVersion || p.model != receipt.Model || p.effort != receipt.Effort {
			return errAIReservation
		}
		owner, phase = p.hash(), "consumed"
	}
	recordedAt := now.UTC().Format(time.RFC3339Nano)
	binding := aiReceiptHash(owner, month, reserved, actualMicroUSD, receipt, recordedAt)
	result, err = tx.ExecContext(ctx, `UPDATE ai_budget_dispatches SET receipt_hash = ?
		WHERE reservation_id = ? AND phase = ? AND owner_hash IS ? AND receipt_hash IS NULL`,
		binding, receipt.ReservationID, phase, owner)
	if err != nil {
		return fmt.Errorf("bind AI usage to reservation: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	result, err = tx.ExecContext(ctx, `INSERT INTO ai_usage_receipts(reservation_id, snapshot_version, model, effort, latency_ms, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, billed_input_tokens, billed_output_tokens, estimated_microusd, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, receipt.ReservationID, receipt.SnapshotVersion, receipt.Model, receipt.Effort, receipt.LatencyMillis, receipt.InputTokens, receipt.OutputTokens, receipt.CachedInputTokens, receipt.ReasoningTokens, receipt.BilledInputTokens, receipt.BilledOutputTokens, receipt.EstimatedMicroUSD, recordedAt)
	if err != nil {
		return fmt.Errorf("persist validated AI usage receipt: %w", err)
	}
	if err := requireOneAIReservation(result); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit validated AI usage receipt: %w", err)
	}
	if actualMicroUSD > reserved {
		guard.paused = true
	}
	return nil
}

// Detect a mismatched local record. This is not provider authentication.
func aiReceiptHash(owner []byte, month string, reserved, actual int64, r aiUsageReceipt, at string) []byte {
	sum := sha256.Sum256(fmt.Appendf(nil, "ai-receipt/v1 %x %q %d %d %q %q %q %q %q %d %d %d %d %d %d %d %d",
		owner, month, reserved, actual, at, r.ReservationID, r.SnapshotVersion, r.Model, r.Effort,
		r.LatencyMillis, r.InputTokens, r.OutputTokens, r.CachedInputTokens, r.ReasoningTokens,
		r.BilledInputTokens, r.BilledOutputTokens, r.EstimatedMicroUSD))
	return sum[:]
}

func verifyAIReceipt(ctx context.Context, tx *sql.Tx, id, month string, reserved, actual int64) error {
	r := aiUsageReceipt{ReservationID: id}
	var owner, binding []byte
	var at string
	err := tx.QueryRowContext(ctx, `SELECT d.owner_hash, d.receipt_hash, u.recorded_at, u.snapshot_version,
		u.model, u.effort, u.latency_ms, u.input_tokens, u.output_tokens, u.cached_input_tokens,
		u.reasoning_tokens, u.billed_input_tokens, u.billed_output_tokens, u.estimated_microusd
		FROM ai_usage_receipts u JOIN ai_budget_dispatches d ON d.reservation_id = u.reservation_id
		WHERE u.reservation_id = ? AND d.phase IN ('hold','consumed')`, id).Scan(
		&owner, &binding, &at, &r.SnapshotVersion, &r.Model, &r.Effort, &r.LatencyMillis,
		&r.InputTokens, &r.OutputTokens, &r.CachedInputTokens, &r.ReasoningTokens,
		&r.BilledInputTokens, &r.BilledOutputTokens, &r.EstimatedMicroUSD)
	if err != nil || !bytes.Equal(binding, aiReceiptHash(owner, month, reserved, actual, r, at)) {
		return errors.Join(errAIUsageEvidenceUnavailable, err)
	}
	return nil
}
