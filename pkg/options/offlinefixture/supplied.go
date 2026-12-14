package offlinefixture

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// OptionSelection identifies one requested fixture row. Source is a
// declaration ("synthetic", "indicative" or "opra"), never proof of rights.
type OptionSelection struct {
	Symbol, Source string
	AsOf           time.Time
}

// SuppliedOption repeats the selection independently, even for a missing
// symbol. Empty Bid or Ask means absent. "0" is a present price.
// ReceivedAt is when the caller received the snapshot. TradeAt is optional
// context from that snapshot and never substitutes for QuoteAt.
type SuppliedOption struct {
	Selection                    OptionSelection
	Returned, QuotePresent       bool
	QuoteAt, TradeAt, ReceivedAt time.Time
	Bid, Ask                     string
}

// PriceEvidence preserves a bounded USD-per-share number and its exact cents.
// An empty Lexeme means no price was retained.
type PriceEvidence struct {
	Lexeme string
	Cents  int64
}

// QuoteEvidence describes a single unverified row. Even "quote_only" leaves
// rights, session eligibility and analytics unknown. It cannot qualify a
// real observation or supply an execution price.
type QuoteEvidence struct {
	Selection                   OptionSelection
	SlotUTC, QuoteUTC           time.Time
	TradeUTC, ReceivedUTC       time.Time
	Bid, Ask                    PriceEvidence
	Rights, Calendar, Analytics string
	Reason                      string
}

// AdaptSuppliedOption binds the supplied row to the caller's selection.
// It never guesses an absent side, rounds a price or derives analytics.
func AdaptSuppliedOption(want OptionSelection, row SuppliedOption, limits ObservationLimits) QuoteEvidence {
	want.AsOf = want.AsOf.UTC()
	out := QuoteEvidence{Rights: "unknown", Calendar: "unknown", Analytics: "unknown"}
	if reason := contextRejection(want.AsOf, want.Symbol, limits); reason != "" {
		out.Reason = reason
		return out
	}
	if want.Source != "synthetic" && want.Source != "indicative" && want.Source != "opra" {
		out.Reason = "unknown_source"
		return out
	}
	out.Selection = want
	out.SlotUTC = want.AsOf.Truncate(5 * time.Minute)
	row.Selection.AsOf = row.Selection.AsOf.UTC()
	switch {
	case row.Selection != want:
		out.Reason = "selection_mismatch"
	case !row.Returned:
		out.Reason = "missing_symbol"
	case !row.QuotePresent:
		out.Reason = "missing_quote"
	default:
		out.QuoteUTC = row.QuoteAt.UTC()
		out.TradeUTC = row.TradeAt.UTC()
		out.ReceivedUTC = row.ReceivedAt.UTC()
		bid, bidOK := exactPrice(row.Bid)
		ask, askOK := exactPrice(row.Ask)
		if !bidOK || !askOK {
			out.Reason = "invalid_price"
			return out
		}
		out.Bid, out.Ask = bid, ask
		out.Reason = quoteRejection(want.AsOf, out.QuoteUTC, OptionSample{
			BidPresent: bid.Lexeme != "", BidCents: bid.Cents,
			AskPresent: ask.Lexeme != "", AskCents: ask.Cents,
		}, limits)
		if out.Reason != "" {
			return out
		}
		// The quote event sets age. The receipt only bounds what could
		// have been known at the selected instant.
		switch {
		case out.ReceivedUTC.IsZero():
			out.Reason = "missing_receipt"
		case out.ReceivedUTC.After(want.AsOf):
			out.Reason = "future_receipt"
		case out.QuoteUTC.After(out.ReceivedUTC):
			out.Reason = "quote_after_receipt"
		case !out.TradeUTC.IsZero() && out.TradeUTC.After(out.ReceivedUTC):
			out.Reason = "trade_after_receipt"
		default:
			out.Reason = "quote_only"
		}
	}
	return out
}

// Bound both the JSON grammar and the exponent before rational conversion.
var priceNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

func exactPrice(raw string) (PriceEvidence, bool) {
	if raw == "" {
		return PriceEvidence{}, true
	}
	if len(raw) > 48 || !priceNumber.MatchString(raw) {
		return PriceEvidence{}, false
	}
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		exp, err := strconv.Atoi(raw[i+1:])
		if err != nil || exp < -32 || exp > 32 {
			return PriceEvidence{}, false
		}
	}
	n, ok := new(big.Rat).SetString(raw)
	if !ok || n.Sign() < 0 {
		return PriceEvidence{}, false
	}
	n.Mul(n, big.NewRat(100, 1))
	if !n.IsInt() || !n.Num().IsInt64() {
		return PriceEvidence{}, false
	}
	return PriceEvidence{Lexeme: raw, Cents: n.Num().Int64()}, true
}
