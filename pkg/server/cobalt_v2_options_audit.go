package server

import (
	"bytes"
	"encoding/json"
	"time"

	"gelt/internal/money"
	"gelt/internal/router"
)

type optionsAuditView struct {
	Status        string               `json:"status"`
	Tier3Locked   bool                 `json:"tier3_locked"`
	Route         string               `json:"route"`
	Unlock        string               `json:"options_live_unlock_usd"`
	Feed          string               `json:"feed"`
	Disclaimer    string               `json:"disclaimer"`
	Qualification string               `json:"qualification"`
	Terms         string               `json:"contract_terms_status,omitempty"`
	Captures      int                  `json:"captures,omitempty"`
	Roots         map[string]auditRoot `json:"roots,omitempty"`
}

type auditRoot struct {
	Median *money.WireDecimal `json:"median_spread_drag_bps"`
	P90    *money.WireDecimal `json:"p90_spread_drag_bps"`
	Stale  int                `json:"rejected_stale"`
	Debit  int                `json:"eligible_debit_pairs"`
	Credit int                `json:"eligible_credit_pairs"`
}

// Match the field order of the private options.CorpusAudit publication.
// Keep nullable spread tokens private until each exact value has been
// checked against its canonical encoding and converted to WireDecimal.
type auditPublication struct {
	Tier3Locked          bool                   `json:"tier3_locked"`
	Route                string                 `json:"route"`
	OptionsLiveUnlockUSD string                 `json:"options_live_unlock_usd"`
	Feed                 string                 `json:"feed"`
	Disclaimer           string                 `json:"disclaimer"`
	Qualification        string                 `json:"qualification"`
	ContractTermsStatus  string                 `json:"contract_terms_status"`
	CloseDTE             int                    `json:"close_dte"`
	Roots                map[string]*auditStats `json:"roots"`
	Aggregate            auditStats             `json:"aggregate"`
}

type auditStats struct {
	Captures            int             `json:"captures"`
	Quotes              int             `json:"quotes"`
	UnverifiedQuotes    int             `json:"unverified_contract_quotes"`
	RejectedZero        int             `json:"rejected_zero"`
	RejectedCrossed     int             `json:"rejected_crossed"`
	RejectedStale       int             `json:"rejected_stale"`
	MedianSpreadBPS     json.RawMessage `json:"median_spread_drag_bps"`
	P90SpreadBPS        json.RawMessage `json:"p90_spread_drag_bps"`
	DebitCandidates     int             `json:"debit_candidates"`
	CreditCandidates    int             `json:"credit_candidates"`
	EligibleDebitPairs  int             `json:"eligible_debit_pairs"`
	EligibleCreditPairs int             `json:"eligible_credit_pairs"`
}

// The CLI and its atomic export both emit json.Marshal(CorpusAudit) + LF.
// This rejects omitted, unknown, duplicate and case-aliased fields, including
// explicit nulls substituted for required counts.
func optionsAudit(path string) optionsAuditView {
	missing := optionsAuditView{
		Status: "UNAVAILABLE", Tier3Locked: true, Route: router.ShadowOnly,
		Unlock: "2500.00", Feed: "indicative", Disclaimer: "Indicative != OPRA", Qualification: "NOT_QUALIFIED",
	}
	raw := readBench(path)
	var report auditPublication
	if len(raw) == 0 || !uniquePublication(raw) || json.Unmarshal(raw, &report) != nil ||
		!report.Tier3Locked || report.Route != missing.Route || report.Qualification != missing.Qualification ||
		report.OptionsLiveUnlockUSD != missing.Unlock || report.Feed != missing.Feed || report.Disclaimer != missing.Disclaimer ||
		report.CloseDTE < 2 || report.CloseDTE >= 45 || len(report.Roots) != 3 {
		return missing
	}
	canonical, err := json.Marshal(report)
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		return missing
	}
	roots, ok := auditRows(report)
	if !ok {
		return missing
	}
	view := missing
	view.Status, view.Terms, view.Captures, view.Roots = "AVAILABLE", report.ContractTermsStatus, report.Aggregate.Captures, roots
	return view
}

// Root capture counts can overlap. All other counts are additive. Percentiles
// are pooled by the producer and cannot be reconstructed from root medians.
func auditRows(report auditPublication) (map[string]auditRoot, bool) {
	a := report.Aggregate
	if a.Captures < 1 || a.Captures > optionsFileCount || a.Quotes < 2*a.Captures {
		return nil, false
	}
	if _, ok := projectAuditRoot(a); !ok {
		return nil, false
	}
	terms := "VERIFIED_STANDARD_CONTRACTS"
	if a.UnverifiedQuotes != 0 {
		terms = "UNVERIFIED_CONTRACT_TERMS"
	}
	if report.ContractTermsStatus != terms {
		return nil, false
	}
	roots := make(map[string]auditRoot, 3)
	var sum auditStats
	for _, name := range []string{"SPY", "QQQ", "IBIT"} {
		s := report.Roots[name]
		if s == nil || s.Captures < 0 || s.Captures > a.Captures {
			return nil, false
		}
		row, ok := projectAuditRoot(*s)
		if !ok {
			return nil, false
		}
		roots[name] = row
		sum.Captures += s.Captures
		sum.Quotes += s.Quotes
		sum.UnverifiedQuotes += s.UnverifiedQuotes
		sum.RejectedZero += s.RejectedZero
		sum.RejectedCrossed += s.RejectedCrossed
		sum.RejectedStale += s.RejectedStale
		sum.DebitCandidates += s.DebitCandidates
		sum.CreditCandidates += s.CreditCandidates
		sum.EligibleDebitPairs += s.EligibleDebitPairs
		sum.EligibleCreditPairs += s.EligibleCreditPairs
	}
	return roots, sum.Captures >= a.Captures && sum.Quotes == a.Quotes && sum.UnverifiedQuotes == a.UnverifiedQuotes &&
		sum.RejectedZero == a.RejectedZero && sum.RejectedCrossed == a.RejectedCrossed && sum.RejectedStale == a.RejectedStale &&
		sum.DebitCandidates == a.DebitCandidates && sum.CreditCandidates == a.CreditCandidates &&
		sum.EligibleDebitPairs == a.EligibleDebitPairs && sum.EligibleCreditPairs == a.EligibleCreditPairs
}

// A root occurs at least once in each reported capture. To maximize
// within-capture pairs, concentrate usable quotes in the fullest capture
// first, reserving a quote (possibly rejected) for each remaining capture.
func (s auditStats) maxPairs(usable int) int64 {
	var pairs int64
	quotes := s.Quotes
	for captures := s.Captures; captures > 0 && usable > 1; captures-- {
		n := min(usable, optionsQuoteLimit, quotes-(captures-1))
		pairs += int64(n) * int64(n-1) / 2
		quotes -= n
		usable -= n
	}
	return pairs
}

func projectAuditRoot(s auditStats) (auditRoot, bool) {
	if s.Quotes < s.Captures || s.Quotes > s.Captures*optionsQuoteLimit {
		return auditRoot{}, false
	}
	for _, n := range []int{s.UnverifiedQuotes, s.RejectedZero, s.RejectedCrossed, s.RejectedStale} {
		if n < 0 || n > s.Quotes {
			return auditRoot{}, false
		}
	}
	usable := s.Quotes - s.RejectedZero - s.RejectedCrossed - s.RejectedStale
	if usable < 0 {
		return auditRoot{}, false
	}
	// Each pair needs two usable quotes. Partial attestations can still
	// yield eligible pairs, but only among verified contracts.
	possible := s.maxPairs(usable)
	eligible := s.maxPairs(min(usable, s.Quotes-s.UnverifiedQuotes))
	for _, counts := range [][2]int{{s.DebitCandidates, s.EligibleDebitPairs}, {s.CreditCandidates, s.EligibleCreditPairs}} {
		candidates, approved := counts[0], counts[1]
		if approved < 0 || approved > candidates || int64(candidates) > possible || int64(approved) > eligible ||
			s.UnverifiedQuotes == 0 && approved != candidates {
			return auditRoot{}, false
		}
	}
	row := auditRoot{Stale: s.RejectedStale, Debit: s.EligibleDebitPairs, Credit: s.EligibleCreditPairs}
	if usable == 0 {
		return row, string(s.MedianSpreadBPS) == "null" && string(s.P90SpreadBPS) == "null"
	}
	median, p90 := money.Int(0), money.Int(0)
	if json.Unmarshal(s.MedianSpreadBPS, &median) != nil || json.Unmarshal(s.P90SpreadBPS, &p90) != nil ||
		median.Sign() < 0 || median.Cmp(p90) > 0 || p90.Cmp(money.Int(10000)) >= 0 || usable == 1 && median != p90 {
		return auditRoot{}, false
	}
	m, err := median.MarshalJSON()
	if err != nil || !bytes.Equal(m, s.MedianSpreadBPS) {
		return auditRoot{}, false
	}
	p, err := p90.MarshalJSON()
	if err != nil || !bytes.Equal(p, s.P90SpreadBPS) {
		return auditRoot{}, false
	}
	mw, err := money.NewWireDecimal(median, 2)
	if err != nil {
		return auditRoot{}, false
	}
	pw, err := money.NewWireDecimal(p90, 2)
	if err != nil {
		return auditRoot{}, false
	}
	row.Median, row.P90 = &mw, &pw
	return row, true
}

// Keep barbell_forward byte-compatible. A missing summary denotes an older
// receipt or unusable history, distinct from a published empty array.
type episodeSummary struct {
	Count int                `json:"count"`
	Worst *money.WireDecimal `json:"worst_pct,omitempty"`
}

type forwardSummaries struct {
	Fixed  *episodeSummary `json:"fixed,omitempty"`
	InvVol *episodeSummary `json:"invvol,omitempty"`
}

func (c *console) forwardSnapshot(now time.Time) (barbellForwardView, forwardSummaries) {
	view := barbellForwardView{Tier3Locked: true, Route: router.ShadowOnly, OwnerFloor: router.OwnerBTCFloor}
	var summaries forwardSummaries
	view.Fixed, summaries.Fixed = forwardWithSummary(c.fixedPath, "fixed", now)
	view.InvVol, summaries.InvVol = forwardWithSummary(c.invVolPath, "invvol", now)
	return view, summaries
}

// Apply readForwardBook's canonical checks once to a single private read.
// A replacement cannot mix a book with episodes from another publication.
func forwardWithSummary(path, mode string, now time.Time) (barbellForwardBook, *episodeSummary) {
	missing := barbellForwardBook{Status: "UNAVAILABLE"}
	raw := readForwardReceipt(path)
	var r barbellForwardReceipt
	if len(raw) == 0 || json.Unmarshal(raw, &r) != nil {
		return missing, nil
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, canonical) || !r.valid(mode, now) {
		return missing, nil
	}
	book := r.project()
	if book.Status != "NOT_QUALIFIED" || r.DrawdownEpisodes == nil {
		return book, nil
	}
	return book, summarizeEpisodes(r)
}

// Match barbellReceipt.episodes: validate the daily sequence and exact
// equity identities before converting unit drawdowns to percentage points.
func summarizeEpisodes(r barbellForwardReceipt) *episodeSummary {
	rows := r.DrawdownEpisodes
	if len(rows) == 0 {
		if r.MaxDDPct.String() != "0.000000" {
			return nil
		}
		return &episodeSummary{}
	}
	if r.State == "warmup" || len(rows) > r.BarsProcessed/2 {
		return nil
	}
	earliest, high, worst := r.CryptoFirstDate, money.Int(500), money.Int(0)
	for i, row := range rows {
		peak, err := time.Parse(time.DateOnly, row.PeakDate)
		h, l, dd := row.PeakEquity.Decimal(), row.TroughEquity.Decimal(), row.DrawdownPct.Decimal()
		if err != nil || peak.Before(earliest) || !peak.Before(r.AsOf) ||
			row.PeakToTroughSessions < 1 || row.DurationSessions < row.PeakToTroughSessions || row.DurationSessions >= r.BarsProcessed ||
			peak.AddDate(0, 0, row.PeakToTroughSessions).Format(time.DateOnly) != row.TroughDate ||
			h.Cmp(high) < 0 || l.Cmp(money.Int(50)) < 0 || l.Cmp(h) >= 0 || h.Sub(l).Quo(h) != dd {
			return nil
		}
		end := peak.AddDate(0, 0, row.DurationSessions)
		if row.Recovered {
			if row.DurationSessions <= row.PeakToTroughSessions || !end.Before(r.AsOf) || row.RecoveryDate != end.Format(time.DateOnly) {
				return nil
			}
		} else if i != len(rows)-1 || row.RecoveryDate != "" || !end.AddDate(0, 0, 1).Equal(r.AsOf) {
			return nil
		}
		if dd.Cmp(worst) > 0 {
			worst = dd
		}
		earliest, high = end, h
	}
	pct := worst.Mul(money.Int(100))
	if pct.Fixed(6) != r.MaxDDPct.String() {
		return nil
	}
	wire, err := money.NewWireDecimal(pct, 2)
	if err != nil {
		return nil
	}
	return &episodeSummary{Count: len(rows), Worst: &wire}
}
