package shadow

import (
	"errors"
	"slices"
	"strconv"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/options/offlinefixture"
)

var (
	ErrMarketSelection = errors.New("invalid shadow market selection")
	ErrMarketSession   = errors.New("outside supported option session")
	ErrMarketEvidence  = errors.New("invalid shadow market evidence")
)

// OptionWatch names contracts before a query. The caller may declare cash
// intent for L. No strategy runs here. C has no independent put inputs.
type OptionWatch struct {
	Underlying, Expiry                            string
	LongPut, ShortPut, LCall, ShortCall, LongCall string
	MaxAge                                        time.Duration
	MaxSpreadCents                                int64
	LCashIntent                                   bool // Caller declaration only. LCall stays mandatory.
}

func (w OptionWatch) Symbols() []string {
	return []string{w.LongPut, w.ShortPut, w.LCall, w.ShortCall, w.LongCall}
}

// Session validates the exact unadjusted symbols and returns a conservative
// exclusive close. The same checks run before reading configuration and on
// the final observation. The exchange schedule is not a live halt check.
func (w OptionWatch) Session(at time.Time) (time.Time, error) {
	if broker.ValidateOptionsChainSelection(w.Underlying, w.Expiry, "indicative") != nil ||
		w.MaxAge <= 0 || w.MaxAge > 24*time.Hour || w.MaxSpreadCents <= 0 || at.IsZero() ||
		w.Expiry <= at.UTC().Format(time.DateOnly) {
		return time.Time{}, ErrMarketSelection
	}
	expiry, _ := time.Parse(time.DateOnly, w.Expiry)
	prefix := w.Underlying + expiry.Format("060102")
	var strikes [5]uint64
	for i, symbol := range w.Symbols() {
		if len(symbol) != len(prefix)+9 || symbol[:len(prefix)] != prefix || symbol[len(prefix)] != "PPCCC"[i] {
			return time.Time{}, ErrMarketSelection
		}
		strike, err := strconv.ParseUint(symbol[len(prefix)+1:], 10, 32)
		if err != nil || strike == 0 {
			return time.Time{}, ErrMarketSelection
		}
		strikes[i] = strike
	}
	if strikes[0] >= strikes[1] || strikes[1] >= strikes[3] || strikes[3] >= strikes[4] {
		return time.Time{}, ErrMarketSelection
	}
	_, closeAt, err := optionSession(at)
	return closeAt, err
}

// Cboe US equity options RTH and published 2026/2027 exceptions. Exclude
// extended sessions, ETF extensions and years outside the reviewed table.
func optionSession(at time.Time) (time.Time, time.Time, error) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.Time{}, time.Time{}, ErrMarketSession
	}
	et := at.In(loc)
	year, month, day := et.Date()
	if (year != 2026 && year != 2027) || et.Weekday() == time.Saturday || et.Weekday() == time.Sunday {
		return time.Time{}, time.Time{}, ErrMarketSession
	}
	hour := 16
	switch et.Format(time.DateOnly) {
	case "2026-01-01", "2026-01-19", "2026-02-16", "2026-04-03", "2026-05-25",
		"2026-06-19", "2026-07-03", "2026-09-07", "2026-11-26", "2026-12-25",
		"2027-01-01", "2027-01-18", "2027-02-15", "2027-03-26", "2027-05-31",
		"2027-06-18", "2027-07-05", "2027-09-06", "2027-11-25", "2027-12-24":
		return time.Time{}, time.Time{}, ErrMarketSession
	case "2026-11-27", "2026-12-24", "2027-11-26":
		hour = 13
	}
	open := time.Date(year, month, day, 9, 30, 0, 0, loc).UTC()
	closeAt := time.Date(year, month, day, hour, 0, 0, 0, loc).UTC()
	if at.Before(open) || !at.Before(closeAt) {
		return time.Time{}, time.Time{}, ErrMarketSession
	}
	return open, closeAt, nil
}

// MarketObservation is a one-shot, no-order shadow input receipt. A successful
// data read conveys no trading permission, entitlement or strategy result.
type MarketObservation struct {
	broker.MarketRead
	Source         string             `json:"source"`
	Rights         string             `json:"rights"`
	Status         string             `json:"status"`
	MaxAge         string             `json:"max_age"`
	Underlying     string             `json:"underlying,omitempty"`
	Expiry         string             `json:"expiry,omitempty"`
	Feed           string             `json:"requested_feed,omitempty"`
	MaxSpreadCents int64              `json:"max_spread_cents,omitempty"`
	Candidates     []OptionReceipt    `json:"candidates,omitempty"`
	Pair           string             `json:"pair,omitempty"`
	BarCount       int                `json:"requested_bars,omitempty"`
	LastEnd        time.Time          `json:"last_end_utc,omitzero"`
	Bars           []broker.CryptoBar `json:"bars,omitempty"`
	Reason         string             `json:"reason,omitempty"`
}

type OptionReceipt struct {
	Candidate        string       `json:"candidate"`
	Action           string       `json:"action"`
	Reason           string       `json:"reason"`
	Legs             []LegReceipt `json:"legs"`
	DiagnosticIntent string       `json:"diagnostic_intent,omitempty"`
}

type LegReceipt struct {
	Role     string    `json:"role"`
	Symbol   string    `json:"symbol"`
	Reason   string    `json:"reason"`
	Page     int       `json:"page,omitempty"`
	QuoteAt  time.Time `json:"quote_utc,omitzero"`
	TradeAt  time.Time `json:"trade_utc,omitzero"`
	BidCents int64     `json:"bid_cents,omitempty"`
	AskCents int64     `json:"ask_cents,omitempty"`
}

// Keep each page cutoff stable even when a caller reuses the input buffers.
func snapshotRead(read broker.MarketRead) broker.MarketRead {
	read.Receipts = slices.Clone(read.Receipts)
	return read
}

// ObserveIndicative rechecks identity separately from the wire key, then
// compares quote and optional trade times with that row's own page receipt.
// No missing or rejected call can turn into a cash decision.
func ObserveIndicative(w OptionWatch, chain broker.IndicativeChain) (MarketObservation, error) {
	if !chain.ValidTiming() || chain.Underlying != w.Underlying ||
		chain.Expiry != w.Expiry || chain.Feed != "indicative" {
		return MarketObservation{}, ErrMarketEvidence
	}
	closeAt, err := w.Session(chain.Started)
	if err != nil {
		return MarketObservation{}, err
	}
	open, end, err := optionSession(chain.AsOf)
	if err != nil || !end.Equal(closeAt) {
		return MarketObservation{}, ErrMarketSession
	}
	out := MarketObservation{MarketRead: snapshotRead(chain.MarketRead), Source: "alpaca_option_chain", Rights: "unverified",
		Feed: chain.Feed, Underlying: w.Underlying, Expiry: w.Expiry, Status: "diagnostic_only",
		MaxAge: w.MaxAge.String(), MaxSpreadCents: w.MaxSpreadCents}
	limits := offlinefixture.ObservationLimits{MaxAge: w.MaxAge, MaxSpreadCents: w.MaxSpreadCents}
	var legs [5]LegReceipt
	for i, symbol := range w.Symbols() {
		leg := LegReceipt{Role: [...]string{"long_put", "short_put", "long_call", "short_call", "long_call"}[i], Symbol: symbol}
		row, found := chain.Rows[symbol]
		want := offlinefixture.OptionSelection{Symbol: symbol, Source: "indicative", AsOf: chain.AsOf}
		input := offlinefixture.SuppliedOption{Selection: want, Returned: found}
		if found {
			if row.Page < 1 || row.Page > len(chain.Receipts) || row.Symbol != symbol {
				return MarketObservation{}, ErrMarketEvidence
			}
			leg.Page = row.Page
			received := chain.Receipts[row.Page-1]
			// The supplied quote adapter can return on price or presence first.
			// Do not publish either event until both meet this page's cutoff.
			switch {
			case row.QuoteAt.After(chain.AsOf):
				leg.Reason = "future_quote"
			case row.QuoteAt.After(received):
				leg.Reason = "quote_after_receipt"
			case row.TradeAt.After(received):
				leg.Reason = "trade_after_receipt"
			}
			if leg.Reason != "" {
				legs[i] = leg
				continue
			}
			leg.TradeAt, leg.QuoteAt = row.TradeAt, row.QuoteAt
			input.QuotePresent, input.Bid, input.Ask = row.QuotePresent, row.Bid, row.Ask
			input.QuoteAt, input.TradeAt, input.ReceivedAt = row.QuoteAt, row.TradeAt, received
		}
		evidence := offlinefixture.AdaptSuppliedOption(want, input, limits)
		leg.Reason = evidence.Reason
		if leg.Reason == "quote_only" {
			if row.QuoteAt.Before(open) {
				leg.Reason = "outside_session"
			} else {
				leg.BidCents, leg.AskCents = evidence.Bid.Cents, evidence.Ask.Cents
			}
		}
		legs[i] = leg
	}
	// Caller intent is independent of the quote outcome, including failures.
	call := OptionReceipt{Candidate: "L", Legs: []LegReceipt{legs[2]}}
	if w.LCashIntent {
		call.DiagnosticIntent = "deliberate_cash"
	}
	// The first two legs are the exact same observations in V and C.
	out.Candidates = []OptionReceipt{
		{Candidate: "V", Legs: []LegReceipt{legs[0], legs[1]}},
		call,
		{Candidate: "C", Legs: []LegReceipt{legs[0], legs[1], legs[3], legs[4]}},
	}
	for i := range out.Candidates {
		c := &out.Candidates[i]
		c.Action, c.Reason = "skip", "indicative_only"
		for _, leg := range c.Legs {
			if leg.Reason != "quote_only" {
				c.Reason = leg.Reason
				break
			}
			if !leg.QuoteAt.Equal(c.Legs[0].QuoteAt) {
				c.Reason = "quote_skew"
			}
		}
		if c.Reason != "indicative_only" {
			out.Status = "incomplete"
		}
	}
	return out, nil
}

// ObserveCryptoBars checks a complete requested window in original order.
// The provider's start is inclusive. Receipt never refreshes an old close.
func ObserveCryptoBars(pair string, count int, maxAge time.Duration, data broker.CryptoWindow) (MarketObservation, error) {
	if (pair != "BTC/USD" && pair != "ETH/USD") || count < 1 || count > 100 || maxAge <= 0 || maxAge > 24*time.Hour {
		return MarketObservation{}, ErrMarketSelection
	}
	if !data.ValidTiming() || data.Pair != pair {
		return MarketObservation{}, ErrMarketEvidence
	}
	out := MarketObservation{MarketRead: snapshotRead(data.MarketRead), Source: "alpaca_us_5min", Rights: "unverified", Status: "incomplete",
		Pair: pair, BarCount: count, MaxAge: maxAge.String()}
	const step = 5 * time.Minute
	end := data.Started.Truncate(step)
	first := end.Add(-time.Duration(count) * step)
	previousPage := 0
	for i, bar := range data.Bars {
		if bar.Page < 1 || bar.Page > len(data.Receipts) || bar.Page < previousPage || bar.Page > previousPage+1 {
			return MarketObservation{}, ErrMarketEvidence
		}
		previousPage = bar.Page
		switch {
		case bar.Start.Add(step).After(data.Receipts[bar.Page-1]):
			out.Reason = "incomplete_bar"
		case !bar.Start.Equal(first.Add(time.Duration(i) * step)):
			out.Reason = "bar_window_mismatch"
		case !bar.ValidOHLCV():
			out.Reason = "invalid_bar"
		}
		if out.Reason != "" {
			return out, nil
		}
	}
	switch {
	case len(data.Bars) != count:
		out.Reason = "bar_count_mismatch"
	case !end.Equal(data.AsOf.Truncate(step)):
		out.Reason = "boundary_changed"
	case data.AsOf.Sub(end) > maxAge:
		out.Reason = "stale_bar"
	default:
		out.Status, out.LastEnd, out.Bars = "observed", end, slices.Clone(data.Bars)
	}
	return out, nil
}
