package options

import (
	"slices"
	"time"

	"gelt/internal/money"
)

// CorpusAudit describes indicative observations only. Contract verification
// refers to the supplied attestation, never to a broker or an inferred fill.
type CorpusAudit struct {
	Tier3Locked          bool                    `json:"tier3_locked"`
	Route                string                  `json:"route"`
	OptionsLiveUnlockUSD string                  `json:"options_live_unlock_usd"`
	Feed                 string                  `json:"feed"`
	Disclaimer           string                  `json:"disclaimer"`
	Qualification        string                  `json:"qualification"`
	ContractTermsStatus  string                  `json:"contract_terms_status"`
	CloseDTE             int                     `json:"close_dte"`
	Roots                map[string]*CorpusStats `json:"roots"`
	Aggregate            CorpusStats             `json:"aggregate"`
}

type CorpusStats struct {
	Captures            int            `json:"captures"`
	Quotes              int            `json:"quotes"`
	UnverifiedQuotes    int            `json:"unverified_contract_quotes"`
	RejectedZero        int            `json:"rejected_zero"`
	RejectedCrossed     int            `json:"rejected_crossed"`
	RejectedStale       int            `json:"rejected_stale"`
	MedianSpreadBPS     *money.Decimal `json:"median_spread_drag_bps"`
	P90SpreadBPS        *money.Decimal `json:"p90_spread_drag_bps"`
	DebitCandidates     int            `json:"debit_candidates"`
	CreditCandidates    int            `json:"credit_candidates"`
	EligibleDebitPairs  int            `json:"eligible_debit_pairs"`
	EligibleCreditPairs int            `json:"eligible_credit_pairs"`
}

// AuditCorpus accepts gaps and intraday captures with distinct trusted clocks.
// Any structural or future-dated row invalidates the entire report.
func (terms ContractTerms) AuditCorpus(records []Snapshot, closeDTE int) (CorpusAudit, error) {
	if len(records) == 0 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 {
		return CorpusAudit{}, errFixture
	}
	report := CorpusAudit{
		Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		Feed: "indicative", Disclaimer: "Indicative != OPRA", Qualification: "NOT_QUALIFIED",
		ContractTermsStatus: "VERIFIED_STANDARD_CONTRACTS", CloseDTE: closeDTE,
		Roots: map[string]*CorpusStats{"SPY": {}, "QQQ": {}, "IBIT": {}},
	}
	spreads := make(map[string][]money.Decimal)
	seen := make(map[string]bool)
	remaining := 128 << 20
	var previous time.Time
	for _, record := range records {
		if len(record.Data) > remaining || seen[record.Name] || !record.At.After(previous) {
			return CorpusAudit{}, errFixture
		}
		remaining -= len(record.Data)
		seen[record.Name] = true
		previous = record.At
		// The entry decoder preserves rejected neighbors and authenticates
		// canonical bytes, symbols, dates and prices before classification.
		chain, err := DefaultSpreadLimits().entryChain(record)
		if err != nil {
			return CorpusAudit{}, err
		}
		report.Aggregate.Captures++
		for i, row := range chain {
			root := report.Roots[row.Root]
			if i == 0 || chain[i-1].Root != row.Root {
				root.Captures++
			}
			standard := terms.standard[row.OCC]
			if !standard {
				report.ContractTermsStatus = "UNVERIFIED_CONTRACT_TERMS"
			}
			if row.reason == "future_quote" {
				return CorpusAudit{}, errFixture
			}
			for _, stats := range []*CorpusStats{root, &report.Aggregate} {
				stats.Quotes++
				if !standard {
					stats.UnverifiedQuotes++
				}
				switch row.reason {
				case "zero_bid", "zero_ask":
					stats.RejectedZero++
				case "inverted_quote":
					stats.RejectedCrossed++
				case "stale_quote":
					stats.RejectedStale++
				}
			}
			if !auditMarket(row) {
				continue
			}
			// Same denominator as SpreadLimits. Wide markets are evidence
			// for this distribution, even when a strategy would skip them.
			drag := row.Ask.Sub(row.Bid).Mul(money.Int(10000)).Quo(row.Ask)
			spreads[row.Root] = append(spreads[row.Root], drag)
			if i > 0 && auditMarket(chain[i-1]) {
				report.countVertical(chain[i-1], row, record.At, standard && terms.standard[chain[i-1].OCC])
			}
		}
	}
	var pooled []money.Decimal
	for name, stats := range report.Roots {
		stats.percentiles(spreads[name])
		pooled = append(pooled, spreads[name]...)
	}
	report.Aggregate.percentiles(pooled)
	return report, nil
}

func auditMarket(row entryLeg) bool {
	return row.reason == "" || row.reason == "relative_spread" || row.reason == "absolute_spread"
}

// Count each original adjacent pair once per capture. The debit long and
// credit short are the lower call or higher put. Reserve gross width for
// credit, without allowing the quoted premium to finance the reservation.
func (r *CorpusAudit) countVertical(lower, upper entryLeg, at time.Time, standard bool) {
	if lower.Root != upper.Root || lower.Expiry != upper.Expiry || lower.Right != upper.Right ||
		!entryExpiry(lower.Expiry, at) || !lower.Expiry.After(at.Truncate(24*time.Hour).AddDate(0, 0, r.CloseDTE)) {
		return
	}
	width := upper.Strike.Sub(lower.Strike).Mul(money.Int(100))
	near, wing := lower, upper
	if lower.Right == "P" {
		near, wing = upper, lower
	}
	debit := near.Ask.Sub(wing.Bid).Mul(money.Int(100))
	credit := near.Bid.Sub(wing.Ask).Mul(money.Int(100))
	debitOK := debit.Sign() > 0 && debit.Cmp(width) < 0 && debit.Cmp(money.Int(250)) <= 0
	creditOK := credit.Sign() > 0 && credit.Cmp(width) < 0 && width.Cmp(money.Int(250)) <= 0
	for _, stats := range []*CorpusStats{r.Roots[lower.Root], &r.Aggregate} {
		if debitOK {
			stats.DebitCandidates++
			if standard {
				stats.EligibleDebitPairs++
			}
		}
		if creditOK {
			stats.CreditCandidates++
			if standard {
				stats.EligibleCreditPairs++
			}
		}
	}
}

func (s *CorpusStats) percentiles(values []money.Decimal) {
	n := len(values)
	if n == 0 {
		return
	}
	slices.SortFunc(values, money.Decimal.Cmp)
	median := values[n/2]
	if n%2 == 0 {
		median = values[n/2-1].Add(median).Quo(money.Int(2))
	}
	p90 := values[(9*n-1)/10] // nearest rank, ceil(0.90*n) - 1
	s.MedianSpreadBPS, s.P90SpreadBPS = &median, &p90
}
