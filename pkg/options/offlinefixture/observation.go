package offlinefixture

import (
	"math"
	"time"

	"gelt/pkg/pricing"
)

// OptionSample describes one constructed leg. IV is an annualized decimal.
// A side is absent unless its presence flag is set, regardless of its cents.
// A present side with zero cents is invalid for observation.
// Model and IV are supplied together with the quote, never inferred or fetched.
type OptionSample struct {
	Symbol     string
	QuoteAt    time.Time
	BidPresent bool
	BidCents   int64
	AskPresent bool
	AskCents   int64
	IV         float64
	Model      pricing.Result
}

// ObservationLimits are fictional, inclusive bounds. Age must be in (0, 24h].
type ObservationLimits struct {
	MaxAge         time.Duration
	MaxSpreadCents int64
}

// SyntheticObservation reports the first failed check or "usable" for this
// fixture only. It makes no claim about source, session or strategy eligibility.
type SyntheticObservation struct {
	AsOfUTC  time.Time
	SlotUTC  time.Time
	QuoteUTC time.Time
	Reason   string
}

// Usable reports whether all local checks passed. The zero value fails closed.
func (o SyntheticObservation) Usable() bool { return o.Reason == "usable" }

// ObserveOption checks a single synthetic quote and its supplied analytics.
// SlotUTC starts the five-minute interval containing asOf. Freshness uses
// the exact instant, including across slot boundaries. As with ValidateInput,
// the symbol must expire after the fixture date (here the UTC as-of date).
func ObserveOption(asOf time.Time, sample OptionSample, limits ObservationLimits) SyntheticObservation {
	asOf = asOf.UTC()
	quote := sample.QuoteAt.UTC()
	return SyntheticObservation{
		AsOfUTC:  asOf,
		SlotUTC:  asOf.Truncate(5 * time.Minute),
		QuoteUTC: quote,
		Reason:   observationReason(asOf, quote, sample, limits),
	}
}

func contextRejection(asOf time.Time, symbol string, limits ObservationLimits) string {
	if asOf.IsZero() {
		return "missing_as_of"
	}
	if limits.MaxAge <= 0 || limits.MaxAge > 24*time.Hour || limits.MaxSpreadCents <= 0 {
		return "invalid_limits"
	}
	if _, err := validateIdentity(symbol, asOf.Format(time.DateOnly)); err != nil {
		return err.Error()
	}
	return ""
}

func quoteRejection(asOf, quote time.Time, s OptionSample, limits ObservationLimits) string {
	switch {
	case quote.IsZero():
		return "missing_quote_timestamp"
	case quote.After(asOf):
		return "future_quote"
	case asOf.Sub(quote) > limits.MaxAge:
		return "stale_quote"
	case !s.BidPresent || !s.AskPresent:
		return "missing_quote"
	case s.BidCents <= 0 || s.AskCents <= 0:
		return "invalid_quote"
	case s.BidCents > s.AskCents:
		return "crossed_market"
	case s.BidCents == s.AskCents:
		return "locked_market"
	case s.AskCents-s.BidCents > limits.MaxSpreadCents:
		return "wide_spread"
	}
	return ""
}

func observationReason(asOf, quote time.Time, s OptionSample, limits ObservationLimits) string {
	if reason := contextRejection(asOf, s.Symbol, limits); reason != "" {
		return reason
	}
	if reason := quoteRejection(asOf, quote, s, limits); reason != "" {
		return reason
	}
	m := s.Model
	if !m.GreeksAvailable {
		return "missing_greeks"
	}
	for _, v := range []float64{s.IV, m.Price, m.Delta, m.Gamma, m.Vega, m.Theta, m.Rho} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "nonfinite_analytics"
		}
	}
	if s.IV <= 0 || m.Price < 0 {
		return "invalid_analytics"
	}
	return "usable"
}
