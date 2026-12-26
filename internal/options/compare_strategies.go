package options

import (
	"maps"
	"time"

	"gelt/internal/money"
)

// StrategyComparison binds all six runs to one ordered set of captures and
// observation clocks. Each run has its own initial cash and risk budget.
type StrategyComparison struct {
	Tier3Locked          bool                     `json:"tier3_locked"`
	Route                string                   `json:"route"`
	OptionsLiveUnlockUSD string                   `json:"options_live_unlock_usd"`
	Feed                 string                   `json:"feed"`
	Disclaimer           string                   `json:"disclaimer"`
	Qualification        string                   `json:"qualification"`
	ContractTermsStatus  string                   `json:"contract_terms_status"`
	InitialCash          money.Decimal            `json:"initial_cash_usd"`
	Spots                map[string]money.Decimal `json:"spots"`
	CloseDTE             int                      `json:"close_dte"`
	CooldownSessions     int                      `json:"cooldown_sessions"`
	Observations         []ComparisonObservation  `json:"observations"`
	FeeStress            []FeeComparison          `json:"fee_stress"`
}

type ComparisonObservation struct {
	Snapshot string    `json:"snapshot"`
	At       time.Time `json:"at"`
}

// A null credit result means there was no contract attestation. It must
// remain distinguishable from a verified run with zero funded spreads.
type FeeComparison struct {
	Multiplier int             `json:"fee_multiplier"`
	Fee        money.Decimal   `json:"fee_per_leg_contract"`
	Debit      StrategyResult  `json:"debit"`
	Credit     *StrategyResult `json:"credit"`
}

type StrategyResult struct {
	Cycles        map[string]int `json:"cycles"`
	PeakCommitted money.Decimal  `json:"peak_committed_usd"`
	Fees          money.Decimal  `json:"fees_usd"`
	Realized      money.Decimal  `json:"realized_usd"`
	FinalEquity   money.Decimal  `json:"final_equity_usd"`
}

// CompareStrategies preserves both continuity rules. No weekend padding,
// date compression or synthetic contract coverage can make a tape eligible.
func (terms ContractTerms) CompareStrategies(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE, cooldownSessions int) (StrategyComparison, error) {
	var zero StrategyComparison
	if !cash.Valid() || cash.Sign() <= 0 || cash.Cmp(money.Int(250)) > 0 || !fee.Valid() || fee.Sign() < 0 ||
		len(records) < 2 || len(records) > 256 || !ConsecutiveSnapshotSessions(records) {
		return zero, errFixture
	}
	report := StrategyComparison{
		Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		Feed: "indicative", Disclaimer: "Indicative != OPRA", Qualification: "NOT_QUALIFIED",
		ContractTermsStatus: "UNVERIFIED_CONTRACT_TERMS",
		InitialCash:         cash, Spots: maps.Clone(spots), CloseDTE: closeDTE, CooldownSessions: cooldownSessions,
	}
	remaining := 128 << 20
	var nextDay time.Time
	for i, record := range records {
		day := record.At.Truncate(24 * time.Hour)
		if i > 0 && !day.Equal(nextDay) || len(record.Data) > remaining {
			return zero, errFixture
		}
		nextDay = day.AddDate(0, 0, 1)
		remaining -= len(record.Data)
		report.Observations = append(report.Observations, ComparisonObservation{record.Name, record.At})
		if terms.standard != nil {
			// A supplied file must cover the whole tape, including debit-only
			// candidates and symbols first observed on the closing date.
			legs, err := decodeSnapshot(record)
			if err != nil {
				return zero, err
			}
			for _, l := range legs {
				if !terms.standard[l.OCC] {
					return zero, errFixture
				}
			}
		}
	}
	if terms.standard != nil {
		report.ContractTermsStatus = "VERIFIED_STANDARD_CONTRACTS"
	}
	for multiplier := 1; multiplier <= 3; multiplier++ {
		// Re-run allocation, since fees can change which spreads fit.
		row := FeeComparison{Multiplier: multiplier, Fee: fee.Mul(money.Int(int64(multiplier)))}
		debit, err := ReplayRollingPortfolio(records, spots, roots, cash, row.Fee, closeDTE, cooldownSessions)
		if err != nil {
			return zero, err
		}
		d := debit.Marks[len(records)-1]
		row.Debit = StrategyResult{Cycles: debit.Cycles, Fees: d.Fees, Realized: d.Realized, FinalEquity: d.Equity}
		for _, mark := range debit.Marks {
			if mark.OpenRisk.Cmp(row.Debit.PeakCommitted) > 0 {
				row.Debit.PeakCommitted = mark.OpenRisk
			}
		}
		if terms.standard != nil {
			credit, err := terms.ReplayRollingCreditPortfolio(records, spots, roots, cash, row.Fee, closeDTE, cooldownSessions)
			if err != nil {
				return zero, err
			}
			c := credit.Marks[len(records)-1]
			row.Credit = &StrategyResult{Cycles: credit.Cycles, Fees: c.Fees, Realized: c.Realized, FinalEquity: c.Equity}
			for _, mark := range credit.Marks {
				if mark.GrossWidthCollateral.Cmp(row.Credit.PeakCommitted) > 0 {
					row.Credit.PeakCommitted = mark.GrossWidthCollateral
				}
			}
		}
		report.FeeStress = append(report.FeeStress, row)
	}
	return report, nil
}
