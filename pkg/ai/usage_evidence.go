package ai

import (
	"context"
	"errors"
	"time"

	"gelt/internal/aiusage"
	"gelt/pkg/store"
)

// recordValidatedAIUsage is called only after Adapter.Evaluate has decoded and
// validated a completed response. The Store commits the receipt through a
// module-internal evidence type and exposes no raw writable database handle.
func recordValidatedAIUsage(ctx context.Context, budget *store.Store, receipt store.AIUsageReceipt, actualMicroUSD int64, now time.Time) error {
	if budget == nil {
		return errors.New("invalid validated AI usage receipt")
	}
	completed := aiusage.NewCompletedResponse(receipt.ReservationID, receipt.SnapshotVersion, receipt.Model, receipt.Effort, receipt.LatencyMillis, receipt.InputTokens, receipt.OutputTokens, receipt.CachedInputTokens, receipt.ReasoningTokens, receipt.BilledInputTokens, receipt.BilledOutputTokens, receipt.EstimatedMicroUSD, actualMicroUSD)
	return budget.RecordValidatedAIUsage(ctx, completed, now)
}
