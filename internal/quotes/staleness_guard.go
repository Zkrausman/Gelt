package quotes

import (
	"errors"
	"regexp"
	"time"

	"gelt/internal/money"
)

// Fixture contains only supplied observations and an explicit evaluation clock.
type Fixture struct {
	Synthetic, Tier3Locked bool
	AsOf                   time.Time
	MaxAgeMS, MaxSkewMS    int64
	MaxSpreadBPS           money.Decimal
	RejectLocked           bool
	Quotes                 []Observation
}

type Observation struct {
	ID, Symbol string
	At         time.Time
	Bid, Ask   money.Decimal
}

type AuditReport struct {
	Synthetic   bool                     `json:"synthetic"`
	Tier3Locked bool                     `json:"tier3_locked"`
	AsOf        time.Time                `json:"as_of"`
	Passed      bool                     `json:"passed"`
	Symbols     map[string]SymbolSummary `json:"symbols"`
	Quotes      []QuoteResult            `json:"quotes"`
}

type SymbolSummary struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
}

type QuoteResult struct {
	ID        string `json:"id"`
	Symbol    string `json:"symbol"`
	MidUSD    string `json:"mid_usd,omitempty"`
	SpreadBPS string `json:"spread_bps,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

var (
	errFixture = errors.New("invalid synthetic quote fixture")
	quoteID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)
	symbolName = regexp.MustCompile(`^[A-Z0-9][A-Z0-9./-]{0,31}$`)
)

// Audit returns no report for malformed input. A rejected observation produces
// a diagnostic report and a non-nil error, so callers must opt in to inspecting it.
func Audit(f Fixture) (AuditReport, error) {
	const maxMS = int64((1<<63 - 1) / time.Millisecond)
	if !f.Synthetic || !f.Tier3Locked || f.AsOf.IsZero() || len(f.Quotes) == 0 ||
		f.MaxAgeMS < 0 || f.MaxAgeMS > maxMS || f.MaxSkewMS < 0 || f.MaxSkewMS > maxMS ||
		!f.MaxSpreadBPS.Valid() || f.MaxSpreadBPS.Sign() < 0 {
		return AuditReport{}, errFixture
	}
	earliest := f.AsOf.Add(-time.Duration(f.MaxAgeMS) * time.Millisecond)
	latest := f.AsOf.Add(time.Duration(f.MaxSkewMS) * time.Millisecond)
	report := AuditReport{
		Synthetic: true, Tier3Locked: true, AsOf: f.AsOf, Passed: true,
		Symbols: make(map[string]SymbolSummary), Quotes: make([]QuoteResult, 0, len(f.Quotes)),
	}
	seen := make(map[string]bool)
	last := make(map[string]time.Time)
	for _, q := range f.Quotes {
		if !quoteID.MatchString(q.ID) || !symbolName.MatchString(q.Symbol) ||
			q.At.IsZero() || !q.Bid.Valid() || !q.Ask.Valid() {
			return AuditReport{}, errFixture
		}
		row := QuoteResult{ID: q.ID, Symbol: q.Symbol}
		previous, exists := last[q.Symbol]
		switch {
		case seen[q.ID]:
			row.Reason = "duplicate_id"
		case exists && !q.At.After(previous):
			row.Reason = "non_monotonic"
		case q.At.Before(earliest):
			row.Reason = "stale"
		case q.At.After(latest):
			row.Reason = "future_skew"
		case q.Bid.Sign() <= 0 || q.Ask.Sign() <= 0:
			row.Reason = "non_positive"
		case q.Bid.Cmp(q.Ask) > 0:
			row.Reason = "crossed"
		default:
			mid := q.Bid.Add(q.Ask).Quo(money.Int(2))
			spread := q.Ask.Sub(q.Bid).Mul(money.Int(10000)).Quo(mid)
			if !mid.Valid() || !spread.Valid() {
				return AuditReport{}, errFixture
			}
			row.MidUSD, row.SpreadBPS = mid.String(), spread.String()
			if f.RejectLocked && spread.IsZero() {
				row.Reason = "locked"
			} else if spread.Cmp(f.MaxSpreadBPS) > 0 {
				row.Reason = "wide_spread"
			}
		}
		seen[q.ID] = true
		// A backwards row must never lower the symbol's high-water mark.
		if !exists || q.At.After(previous) {
			last[q.Symbol] = q.At
		}
		summary := report.Symbols[q.Symbol]
		if row.Reason == "" {
			summary.Passed++
		} else {
			report.Passed = false
			summary.Failed++
		}
		report.Symbols[q.Symbol] = summary
		report.Quotes = append(report.Quotes, row)
	}
	if !report.Passed {
		return report, errors.New("synthetic quote audit failed")
	}
	return report, nil
}
