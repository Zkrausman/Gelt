package barbellpaper

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

// DryPaperSoak contains diagnostics only. No order IDs or executable payloads.
type DryPaperSoak struct {
	Schema          string            `json:"schema"`
	DryRun          bool              `json:"dry_run"`
	Locked          bool              `json:"tier3_locked"`
	SubmittedOrders int               `json:"submitted_orders"`
	OwnerFloor      string            `json:"owner_btc_floor"`
	Reserve         string            `json:"reserve_cash"`
	Sessions        []dryPaperSession `json:"sessions"`
}

type dryPaperSession struct {
	Name      string           `json:"name"`
	At        time.Time        `json:"at"`
	Equity    string           `json:"strategy_equity"`
	Verdict   PresubmitVerdict `json:"presubmit_verdict"`
	GLD       string           `json:"gld"`
	BTC       string           `json:"btc_usd"`
	Remaining string           `json:"unspent_cash"`
	Latched   bool             `json:"breaker_latched"`
}

var errSoak = errors.New("synthetic dry-paper invariant failed")

// SoakDryPaper has no transport, journal, wall clock or fill source. Carry
// only the stop across decisions. No hypothetical order changes custody.
func SoakDryPaper() (DryPaperSoak, error) {
	if OwnerBTCFloor != "0.000207247" {
		return DryPaperSoak{}, errSoak
	}
	r := DryPaperSoak{Schema: "gelt.synthetic.dry_paper_soak.v1", DryRun: true,
		Locked: true, OwnerFloor: OwnerBTCFloor, Reserve: "50.00"}
	const buy, sell, closed = "LIMIT_BUY", "PRIORITY_SELL", "NYSE_CLOSED"
	var latched bool
	for _, tc := range []struct {
		name                string
		day, hour           int
		equity              string
		verdict             PresubmitVerdict
		gld, btc, remaining string
	}{
		{"liquid", 7, 14, "500.00", ApproveDryRun, buy, buy, "50.00"},
		{"stale", 8, 14, "500.00", StaleQuote, "REFUSED", "REFUSED", "175.00"},
		{"wide", 9, 14, "500.00", WideSpreadDeferred, "SPREAD_SPIKE_VETO", buy, "150.00"},
		{"off_hours", 9, 21, "500.00", ApproveDryRun, closed, buy, "150.00"},
		{"breaker", 10, 21, "425.00", BreakerLatched, closed, sell, "175.00"},
		{"overnight_rebound", 11, 5, "500.00", BreakerLatched, closed, sell, "175.00"},
		{"reopen", 11, 14, "500.00", BreakerLatched, sell, sell, "175.00"},
	} {
		at := time.Date(2025, time.July, tc.day, tc.hour, 0, 0, 0, time.UTC)
		row, err := dryPaperStep(tc.name, at, latched)
		if err != nil || row.Equity != tc.equity || row.Verdict != tc.verdict ||
			row.GLD != tc.gld || row.BTC != tc.btc || row.Remaining != tc.remaining {
			return DryPaperSoak{}, fmt.Errorf("%s: %w", tc.name, errSoak)
		}
		r.Sessions = append(r.Sessions, row)
		latched = row.Latched
	}
	return r, nil
}

func dryPaperStep(name string, at time.Time, latched bool) (dryPaperSession, error) {
	bar := at.Truncate(24 * time.Hour)
	dates, err := sessions(bar)
	if err != nil || len(dates) < 60 {
		return dryPaperSession{}, errSoak
	}
	// The forward stays active even on the rebound. Only account marks
	// can trip this stop, and only the preceding session can carry it.
	f := forward{Schema: "gelt.barbell.forward.v1", CryptoSHA: strings.Repeat("1", 64), ETFSHA: strings.Repeat("2", 64),
		Strategy: cappedCore, Mode: "invvol", State: "active", AsOf: bar, Locked: true,
		Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED", Equity: "500.00", Reserve: "50.00",
		ETF: "225.00", Crypto: "225.00", ETFHeld: "GLD", CryptoHeld: "BTC/USD", MaxDD: "0.000000",
		Bars: 90, ETFBars: 60, CryptoFirst: bar.AddDate(0, 0, -90), ETFFirst: dates[len(dates)-60].Truncate(24 * time.Hour)}

	mark := money.Int(100000)
	if name == "breaker" {
		mark = money.Int(62500)
	}
	s := snapshot{At: at, Cash: "175.00", Positions: []position{
		{"GLD", "1.000000000", "1.000000000", "125.000000000"},
		{"BTC/USD", "0.002207247", "0.002207247", mark.Fixed(9)},
	}}
	// Exclude the owner's BTC. Compare against the auditor's independent
	// valuation from raw custody and the planner's own breaker decision.
	s.Equity = money.Int(300).Add(mark.Mul(money.MustParse("0.002"))).Fixed(2)
	ts := at.Add(-time.Second).Format(time.RFC3339Nano)
	book := collars{MaxAgeMS: 1000, Quotes: []quote{
		{"GLD", ts, "124.90", "125", "5", "5"},
		{"BTC/USD", ts, mark.Sub(money.Int(50)).String(), mark.String(), "1", "1"},
	}}
	switch name {
	case "stale":
		book.Quotes[1].At = at.Add(-time.Second - time.Nanosecond).Format(time.RFC3339Nano)
	case "wide":
		book.Quotes[0].Bid = "120"
	case "breaker", "overnight_rebound":
		// A routine BTC order would be vetoed at this spread.
		book.Quotes[1].Bid = mark.Sub(money.Int(1000)).String()
	}
	p, err := planAccount(f, s, latched, &book, nil)
	if err != nil || !p.Locked || p.At != at || len(p.Intents) != 2 {
		return dryPaperSession{}, errSoak
	}
	row := dryPaperSession{Name: name, At: at, Equity: s.Equity, Latched: p.Breaker, Remaining: p.Remaining.String()}
	// Probe both routine targets even when a collar defers one. On a
	// stop, audit the marked account before any proposed liquidation.
	batch := presubmitBatch{Schema: "gelt.synthetic.presubmit.v1", Locked: p.Locked, Latched: latched,
		At: at, Cash: s.Cash, Positions: s.Positions, Book: book, Orders: []presubmitOrder{}}
	if !p.Breaker {
		if nyseOpen(at) {
			batch.Orders = append(batch.Orders, presubmitOrder{"GLD", "buy", "0.800000000"})
		}
		batch.Orders = append(batch.Orders, presubmitOrder{"BTC/USD", "buy", "0.000250000"})
	}
	audit, err := AuditPresubmit(publicationJSON(batch))
	if err != nil || !audit.Locked || audit.Latched != p.Breaker || (audit.Verdict == BreakerLatched) != p.Breaker ||
		p.Breaker && !slices.Equal(audit.PriorityExits, []string{"BTC/USD", "GLD"}) {
		return dryPaperSession{}, errSoak
	}
	row.Verdict = audit.Verdict
	err = (Pricing{StrictQuotes: true}).checkBook(&book, p)
	if audit.Verdict == StaleQuote {
		stale, ageErr := (collarSession{Book: book}).staleBook(p)
		if !errors.Is(err, errInput) || ageErr != nil || !stale {
			return dryPaperSession{}, errSoak
		}
		// Reject the entire provisional plan, including the fresh GLD leg.
		row.GLD, row.BTC, row.Remaining = "REFUSED", "REFUSED", s.Cash
		return row, nil
	}
	if err != nil {
		return dryPaperSession{}, err
	}
	if err := row.checkIntents(p, s); err != nil {
		return dryPaperSession{}, err
	}
	return row, nil
}

// Check actual limit commitments without crediting sales, and subtract
// planned sales from gross inventory before testing the protected floor.
func (row *dryPaperSession) checkIntents(p Plan, s snapshot) error {
	cash, ok := cashBalance(s.Cash)
	btc := inventory(s)["BTC/USD"]
	if _, err := replayAccount(s); err != nil || !ok || btc.Cmp(owner) < 0 {
		return errSoak
	}
	for _, i := range p.Intents {
		var action *string
		switch i.Symbol {
		case "GLD":
			action = &row.GLD
		case "BTC/USD":
			action = &row.BTC
		default:
			return errSoak
		}
		if i.Priority != p.Breaker || *action != "" {
			return errSoak
		}
		o := i.Order
		if o == nil {
			closed := i.Symbol == "GLD" && i.Deferred == "NYSE_CLOSED" && !nyseOpen(s.At)
			veto := !i.Priority && i.Deferred == "SPREAD_SPIKE_VETO"
			if !closed && !veto {
				return errSoak
			}
			*action = i.Deferred
			continue
		}
		if o.Symbol != i.Symbol || i.Deferred != "" || !o.validShape() || o.Qty == nil {
			return errSoak
		}
		qty, valid := amount(o.Qty.String(), 9)
		if !valid || qty.IsZero() {
			return errSoak
		}
		if p.Breaker {
			if o.Side != "sell" || o.Type != "market" {
				return errSoak
			}
			if i.Symbol == "BTC/USD" {
				btc = btc.Sub(qty)
				if btc != owner {
					return errSoak
				}
			} else if qty != money.Int(1) {
				return errSoak
			}
			*action = "PRIORITY_SELL"
			continue
		}
		if o.Side != "buy" || o.Type != "limit" {
			return errSoak
		}
		price, _ := decimal(o.LimitPrice.String())
		if i.Symbol == "GLD" && (price != money.Int(125) || qty != money.MustParse("0.8")) ||
			i.Symbol == "BTC/USD" && (price != money.Int(100000) || qty != money.MustParse("0.00025")) {
			return errSoak
		}
		cash = cash.Sub(qty.Mul(price))
		*action = "LIMIT_BUY"
	}
	if cash.Cmp(money.Int(50)) < 0 || cash.Fixed(2) != p.Remaining.String() {
		return errSoak
	}
	return nil
}
