package offlinefixture_test

import (
	"math"
	"testing"
	"time"

	"gelt/pkg/options/offlinefixture"
	"gelt/pkg/pricing"
)

func syntheticLeg() (time.Time, offlinefixture.OptionSample, offlinefixture.ObservationLimits) {
	// The UTC date is already August 20. The quote is in the preceding slot.
	asOf := time.Date(2026, 8, 19, 20, 5, 0, 1, time.FixedZone("fixture", -4*3600))
	return asOf, offlinefixture.OptionSample{
		Symbol: "FICT260821C00200000", QuoteAt: asOf.Add(-30 * time.Second),
		BidPresent: true, BidCents: 100, AskPresent: true, AskCents: 105, IV: .25,
		Model: pricing.Result{
			Price: 1.02, Delta: .48, Gamma: .03, Vega: 7, Theta: -41, Rho: .2,
			GreeksAvailable: true,
		},
	}, offlinefixture.ObservationLimits{MaxAge: 30 * time.Second, MaxSpreadCents: 5}
}

func TestObserveOptionUTCAndInclusiveLimits(t *testing.T) {
	asOf, sample, limits := syntheticLeg()
	want := offlinefixture.SyntheticObservation{
		AsOfUTC:  time.Date(2026, 8, 20, 0, 5, 0, 1, time.UTC),
		SlotUTC:  time.Date(2026, 8, 20, 0, 5, 0, 0, time.UTC),
		QuoteUTC: time.Date(2026, 8, 20, 0, 4, 30, 1, time.UTC),
		Reason:   "usable",
	}
	if (offlinefixture.SyntheticObservation{}).Usable() {
		t.Fatal("empty observation was usable")
	}
	for _, instant := range []time.Time{asOf, asOf.UTC()} {
		got := offlinefixture.ObserveOption(instant, sample, limits)
		if got != want || !got.Usable() {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	before := asOf.Add(-2 * time.Nanosecond)
	got := offlinefixture.ObserveOption(before, sample, limits)
	if !got.Usable() || got.SlotUTC != want.SlotUTC.Add(-5*time.Minute) {
		t.Fatalf("incorrect preceding slot: %+v", got)
	}
}

func TestObserveOptionRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*offlinefixture.OptionSample)
		want string
	}{
		{"no symbol", func(s *offlinefixture.OptionSample) { s.Symbol = "" }, "fixture-symbol"},
		{"UTC expiry today", func(s *offlinefixture.OptionSample) { s.Symbol = "FICT260820C00200000" }, "fixture-date"},
		{"no time", func(s *offlinefixture.OptionSample) { s.QuoteAt = time.Time{} }, "missing_quote_timestamp"},
		{"future", func(s *offlinefixture.OptionSample) { s.QuoteAt = s.QuoteAt.Add(30*time.Second + 1) }, "future_quote"},
		{"stale", func(s *offlinefixture.OptionSample) { s.QuoteAt = s.QuoteAt.Add(-time.Nanosecond) }, "stale_quote"},
		{"absent bid", func(s *offlinefixture.OptionSample) { s.BidPresent, s.BidCents = false, 0 }, "missing_quote"},
		{"absent ask", func(s *offlinefixture.OptionSample) { s.AskPresent, s.AskCents = false, 0 }, "missing_quote"},
		{"unmarked bid", func(s *offlinefixture.OptionSample) { s.BidPresent = false }, "missing_quote"},
		{"unmarked ask", func(s *offlinefixture.OptionSample) { s.AskPresent = false }, "missing_quote"},
		{"zero bid", func(s *offlinefixture.OptionSample) { s.BidCents = 0 }, "invalid_quote"},
		{"zero ask", func(s *offlinefixture.OptionSample) { s.AskCents = 0 }, "invalid_quote"},
		{"negative", func(s *offlinefixture.OptionSample) { s.BidCents = math.MinInt64 }, "invalid_quote"},
		{"crossed", func(s *offlinefixture.OptionSample) { s.BidCents = 106 }, "crossed_market"},
		{"locked", func(s *offlinefixture.OptionSample) { s.BidCents = 105 }, "locked_market"},
		{"wide", func(s *offlinefixture.OptionSample) { s.AskCents++ }, "wide_spread"},
		{"unavailable", func(s *offlinefixture.OptionSample) { s.Model.GreeksAvailable = false }, "missing_greeks"},
		{"zero IV", func(s *offlinefixture.OptionSample) { s.IV = 0 }, "invalid_analytics"},
		{"negative price", func(s *offlinefixture.OptionSample) { s.Model.Price = -1 }, "invalid_analytics"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asOf, sample, limits := syntheticLeg()
			want := offlinefixture.ObserveOption(asOf, sample, limits)
			tc.edit(&sample)
			want.Reason = tc.want
			want.QuoteUTC = sample.QuoteAt.UTC()
			got := offlinefixture.ObserveOption(asOf, sample, limits)
			if got != want || got.Usable() {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestObserveOptionTimePrecedesQuotePresence(t *testing.T) {
	asOf, sample, limits := syntheticLeg()
	sample.BidCents = 0
	for _, present := range []bool{false, true} {
		sample.BidPresent = present
		sample.QuoteAt = asOf.Add(-limits.MaxAge - time.Nanosecond)
		if got := offlinefixture.ObserveOption(asOf, sample, limits); got.Usable() || got.Reason != "stale_quote" {
			t.Fatalf("stale, bid present=%t: %+v", present, got)
		}
		sample.QuoteAt = asOf.Add(time.Nanosecond)
		if got := offlinefixture.ObserveOption(asOf, sample, limits); got.Usable() || got.Reason != "future_quote" {
			t.Fatalf("future, bid present=%t: %+v", present, got)
		}
	}
}

func TestObserveOptionRequiresExplicitClockAndBounds(t *testing.T) {
	asOf, sample, limits := syntheticLeg()
	got := offlinefixture.ObserveOption(time.Time{}, sample, limits)
	if got.Reason != "missing_as_of" || got.Usable() || !got.SlotUTC.IsZero() || !got.AsOfUTC.IsZero() {
		t.Fatalf("missing clock: %+v", got)
	}
	for _, invalid := range []offlinefixture.ObservationLimits{
		{MaxSpreadCents: 5},
		{MaxAge: time.Minute},
		{MaxAge: 24*time.Hour + time.Nanosecond, MaxSpreadCents: 5},
	} {
		got := offlinefixture.ObserveOption(asOf, sample, invalid)
		if got.Reason != "invalid_limits" || got.Usable() {
			t.Fatalf("invalid limits %+v: %+v", invalid, got)
		}
	}
}

func TestObserveOptionRejectsNonfiniteAnalytics(t *testing.T) {
	asOf, sample, limits := syntheticLeg()
	m := &sample.Model
	for name, field := range map[string]*float64{
		"IV": &sample.IV, "price": &m.Price, "delta": &m.Delta, "gamma": &m.Gamma,
		"vega": &m.Vega, "theta": &m.Theta, "rho": &m.Rho,
	} {
		original := *field
		for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			*field = v
			got := offlinefixture.ObserveOption(asOf, sample, limits)
			if got.Reason != "nonfinite_analytics" || got.Usable() {
				t.Fatalf("%s=%v: %+v", name, v, got)
			}
		}
		*field = original
	}
}
