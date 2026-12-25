package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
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
		chain, err := auditChain(record)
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
		}
		// Collector order groups each root, expiry and right contiguously.
		for len(chain) > 0 {
			first := chain[0]
			end := 1
			for end < len(chain) && chain[end].Root == first.Root && chain[end].Expiry.Equal(first.Expiry) && chain[end].Right == first.Right {
				end++
			}
			if end > 1 && entryExpiry(first.Expiry, record.At) &&
				first.Expiry.After(record.At.Truncate(24*time.Hour).AddDate(0, 0, closeDTE)) {
				terms.countVerticals(chain[:end], report.Roots[first.Root], &report.Aggregate)
			}
			chain = chain[end:]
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

// The collector can retain a prior session's latest quote. Unlike replay,
// count it as stale without changing the authenticated bytes or inferring
// a new timestamp. Keep the snapshot adapter's structural checks.
func auditChain(s Snapshot) ([]entryLeg, error) {
	if s.At.Location() != time.UTC || len(s.Data) > 8<<20 || s.Name != fmt.Sprintf("%x.json", sha256.Sum256(s.Data)) {
		return nil, errFixture
	}
	var record chainRecord
	if json.Unmarshal(s.Data, &record) != nil || record.Date != s.At.Format(time.DateOnly) ||
		record.Feed != "indicative" || len(record.Quotes) < 2 || len(record.Quotes) > maxSnapshotQuotes {
		return nil, errFixture
	}
	canonical, err := json.Marshal(record)
	if err != nil || !bytes.Equal(s.Data, canonical) {
		return nil, errFixture
	}
	day := s.At.Truncate(24 * time.Hour)
	limits := DefaultSpreadLimits()
	chain := make([]entryLeg, len(record.Quotes))
	for i, q := range record.Quotes {
		c, err := ParseOCC(q.Symbol)
		if err != nil || strings.Contains(q.Symbol, " ") || (c.Root != "SPY" && c.Root != "QQQ" && c.Root != "IBIT") ||
			i > 0 && q.Symbol <= record.Quotes[i-1].Symbol || !c.Expiry.After(day) || c.Expiry.After(day.AddDate(0, 0, 45)) {
			return nil, errFixture
		}
		at, err := time.Parse(time.RFC3339Nano, q.Timestamp)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != q.Timestamp || at.After(s.At) ||
			!snapshotPrice.MatchString(q.Bid) || !snapshotPrice.MatchString(q.Ask) {
			return nil, errFixture
		}
		bid, be := money.Parse(q.Bid)
		ask, ae := money.Parse(q.Ask)
		if be != nil || ae != nil {
			return nil, errFixture
		}
		quote := Quote{OCC: q.Symbol, Bid: bid, Ask: ask}
		reason := "stale_quote"
		if !at.Before(day) {
			reason = limits.quality(quote, at, s.At)
		}
		chain[i] = entryLeg{leg{c, quote}, reason}
	}
	return chain, nil
}

func auditMarket(row entryLeg) bool {
	return row.reason == "" || row.reason == "relative_spread" || row.reason == "absolute_spread"
}

// Compare every usable pair within one expiry and right. Rank the exact
// prices and thresholds once so the quadratic loop needs only integer
// comparisons, with no rounding or per-pair decimal allocations.
func (terms ContractTerms) countVerticals(chain []entryLeg, root, aggregate *CorpusStats) {
	type strike struct {
		bid, ask, bidPlusCap, k, kPlusCap, bidPlusK, askPlusK int
		standard                                              bool
	}
	strikes := make([]strike, 0, len(chain))
	capPerShare := money.Int(250).Quo(money.Int(100))
	// Calls run low to high. For puts, negate strikes and reverse the
	// sequence so that wing.k - near.k is always positive.
	if chain[0].Right == "P" {
		slices.Reverse(chain)
	}
	ids := make(map[money.Decimal]int)
	index := func(price money.Decimal) int {
		if i, ok := ids[price]; ok {
			return i
		}
		i := len(ids)
		ids[price] = i
		return i
	}
	for _, row := range chain {
		if !auditMarket(row) {
			continue
		}
		k := row.Strike
		if row.Right == "P" {
			k = money.Decimal{}.Sub(k)
		}
		strikes = append(strikes, strike{
			bid: index(row.Bid), ask: index(row.Ask), bidPlusCap: index(row.Bid.Add(capPerShare)),
			k: index(k), kPlusCap: index(k.Add(capPerShare)),
			bidPlusK: index(row.Bid.Add(k)), askPlusK: index(row.Ask.Add(k)),
			standard: terms.standard[row.OCC],
		})
	}
	order := make([]int, len(ids))
	for rank, price := range slices.SortedFunc(maps.Keys(ids), money.Decimal.Cmp) {
		order[ids[price]] = rank
	}
	var counts CorpusStats
	for i, near := range strikes {
		for _, wing := range strikes[i+1:] {
			// Premium < width iff near price + near strike < wing price + wing strike.
			if order[near.ask] > order[wing.bid] && order[near.ask] <= order[wing.bidPlusCap] &&
				order[near.askPlusK] < order[wing.bidPlusK] {
				counts.DebitCandidates++
				if near.standard && wing.standard {
					counts.EligibleDebitPairs++
				}
			}
			// Reserve gross width. Credit cannot finance collateral.
			if order[wing.k] <= order[near.kPlusCap] && order[near.bid] > order[wing.ask] &&
				order[near.bidPlusK] < order[wing.askPlusK] {
				counts.CreditCandidates++
				if near.standard && wing.standard {
					counts.EligibleCreditPairs++
				}
			}
		}
	}
	for _, stats := range []*CorpusStats{root, aggregate} {
		stats.DebitCandidates += counts.DebitCandidates
		stats.CreditCandidates += counts.CreditCandidates
		stats.EligibleDebitPairs += counts.EligibleDebitPairs
		stats.EligibleCreditPairs += counts.EligibleCreditPairs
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
