package wiring

import (
	"gelt/internal/accounting"
	"gelt/internal/money"
)

// M6Summary exposes closing balances only for a fully reconciled synthetic
// series. The report retains diagnostics for the verified prefix on failure.
type M6Summary struct {
	Report                              accounting.ConservationReport
	SettledCash, SpendableCash          money.Decimal
	PendingDividendUSD, PendingSweepUSD money.Decimal
	TotalEquity                         money.Decimal
}

// SummarizeM6 is read-only. A successful audit grants no trading authority.
func SummarizeM6(snapshots []accounting.M6Snapshot) M6Summary {
	out := M6Summary{Report: accounting.AuditM6Conservation(snapshots)}
	if out.Report.Violation != nil || len(snapshots) == 0 || out.Report.Verified != len(snapshots) {
		return out
	}
	last := snapshots[len(snapshots)-1]
	out.SettledCash, out.SpendableCash = last.SettledCash, last.SettledCash
	out.PendingDividendUSD, out.PendingSweepUSD = last.PendingDividendUSD, last.PendingSweepUSD
	out.TotalEquity = last.TotalEquity
	return out
}
