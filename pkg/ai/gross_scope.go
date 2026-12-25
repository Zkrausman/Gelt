//go:build legacy_parked

package ai

import (
	"context"
	"database/sql"
)

const mockAggregateLimit int64 = 100_000_000

// Synthetic full-month upper bound for one exclusive mock ledger.
// priorLocal covers Gelt spend outside this DB. outside bounds nonlocal
// settled, pending and concurrent costs. Neither comes from signed Costs.
type grossScope struct {
	identity, month     string
	priorLocal, outside int64
	complete, legacy    bool
}

// Pin on first scoped reservation. Never migrate the observer schema.
// An unscoped caller cannot downgrade a bound ledger on a fresh handle.
// Both checks run under the writer lock. At consumption held includes next.
func checkGrossScope(ctx context.Context, tx *sql.Tx, scope grossScope, month string, next int64, consuming bool) error {
	var bound bool
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='ai_mock_scope')").Scan(&bound) != nil {
		return errAIBudgetPaused
	}
	if scope == (grossScope{legacy: true}) && !bound {
		return nil
	}
	if scope.legacy || !scope.complete || scope.identity == "" || scope.month != month || scope.priorLocal < 0 || scope.priorLocal > aiGrossMonthlyLimitMicroUSD || scope.outside < 0 || scope.outside > mockAggregateLimit {
		return errAIBudgetPaused
	}
	if !bound {
		if consuming {
			return errAIBudgetPaused
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE ai_mock_scope(month TEXT PRIMARY KEY, identity TEXT NOT NULL, prior INTEGER NOT NULL, outside INTEGER NOT NULL) STRICT`); err != nil {
			return errAIBudgetPaused
		}
	}
	if !consuming {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ai_mock_scope VALUES(?,?,?,?)`, month, scope.identity, scope.priorLocal, scope.outside); err != nil {
			return errAIBudgetPaused
		}
	}
	var spent, held int64
	err := tx.QueryRowContext(ctx, `SELECT b.spent_microusd,b.reserved_microusd FROM ai_monthly_budget b
 JOIN ai_mock_scope p ON b.month=p.month
 WHERE p.month=? AND p.identity=? AND p.prior=? AND p.outside=?
 AND NOT EXISTS (SELECT 1 FROM ai_mock_scope WHERE identity<>p.identity OR month>p.month)
 AND NOT EXISTS (SELECT 1 FROM ai_budget_reservations WHERE status='unknown' OR month>p.month OR (month<p.month AND status<>'reconciled'))`, month, scope.identity, scope.priorLocal, scope.outside).Scan(&spent, &held)
	if err != nil {
		return errAIBudgetPaused
	}
	room := min(aiGrossMonthlyLimitMicroUSD, mockAggregateLimit-scope.outside)
	for _, n := range []int64{scope.priorLocal, spent, held, next} {
		if n < 0 || n > room {
			return errAIBudgetExceeded
		}
		room -= n
	}
	return nil
}
