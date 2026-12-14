package offlinefixture_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"gelt/pkg/options/offlinefixture"
)

func suppliedVLeg(leg vLeg, asOf time.Time, bid, ask string) offlinefixture.SuppliedOption {
	return offlinefixture.SuppliedOption{
		Selection: offlinefixture.OptionSelection{Symbol: leg.Symbol, Source: "synthetic", AsOf: asOf},
		Returned:  true, QuotePresent: true, QuoteAt: leg.QuoteAt, ReceivedAt: asOf, Bid: bid, Ask: ask,
	}
}

func TestSuppliedOptionSyntheticV(t *testing.T) {
	v := syntheticV()
	// Use independent requested identities and differently formatted input
	// prices. No model values or premiums travel through the quote adapter.
	for _, tc := range []struct {
		leg              *vLeg
		symbol, bid, ask string
	}{
		{&v.long, "FICT260918P00090000", "9.80e-1", "1.0300"},
		{&v.short, "FICT260918P00095000", "2.970", "301E-2"},
	} {
		leg := tc.leg
		want := offlinefixture.OptionSelection{Symbol: tc.symbol, Source: "synthetic", AsOf: v.asOf}
		row := suppliedVLeg(*leg, v.asOf.In(time.FixedZone("fixture", -4*3600)), tc.bid, tc.ask)
		got := offlinefixture.AdaptSuppliedOption(want, row, v.limits)
		if got.Reason != "quote_only" || got.Selection != want || got.QuoteUTC != leg.QuoteAt.UTC() ||
			got.ReceivedUTC != v.asOf || !got.TradeUTC.IsZero() ||
			got.SlotUTC != v.asOf.Truncate(5*time.Minute) || got.Rights != "unknown" ||
			got.Calendar != "unknown" || got.Analytics != "unknown" ||
			got.Bid.Lexeme != tc.bid || got.Ask.Lexeme != tc.ask ||
			got.Bid.Cents != leg.BidCents || got.Ask.Cents != leg.AskCents {
			t.Fatalf("unexpected evidence: %+v", got)
		}
		sample := offlinefixture.OptionSample{
			Symbol: got.Selection.Symbol, QuoteAt: got.QuoteUTC,
			BidPresent: got.Bid.Lexeme != "", BidCents: got.Bid.Cents,
			AskPresent: got.Ask.Lexeme != "", AskCents: got.Ask.Cents,
		}
		if obs := offlinefixture.ObserveOption(v.asOf, sample, v.limits); obs.Reason != "missing_greeks" {
			t.Fatalf("quote alone supplied analytics: %+v", obs)
		}
		sample.IV, sample.Model = leg.IV, leg.Model
		leg.OptionSample = sample
	}
	payoff, reason := v.observe()
	if reason != "usable" || payoff == nil || payoff.MaxProfit.Value != 40 || payoff.MaxLoss.Value != -60 {
		t.Fatalf("synthetic V with separate analytics and premiums: %s %+v", reason, payoff)
	}
}

func TestSuppliedOptionBindings(t *testing.T) {
	v := syntheticV()
	base := suppliedVLeg(v.long, v.asOf, "0.98", "1.03")
	if got := offlinefixture.AdaptSuppliedOption(base.Selection, base, offlinefixture.ObservationLimits{}); got.Reason != "invalid_limits" {
		t.Fatalf("missing limits: %+v", got)
	}
	noClock := base
	noClock.Selection.AsOf = time.Time{}
	if got := offlinefixture.AdaptSuppliedOption(noClock.Selection, noClock, v.limits); got.Reason != "missing_as_of" {
		t.Fatalf("missing as-of: %+v", got)
	}
	for _, source := range []string{"indicative", "opra", "", "unknown", " opra"} {
		row := base
		row.Selection.Source = source
		got := offlinefixture.AdaptSuppliedOption(row.Selection, row, v.limits)
		want := "unknown_source"
		if source == "indicative" || source == "opra" {
			want = "quote_only"
		}
		if got.Reason != want || got.Rights != "unknown" || got.Calendar != "unknown" || got.Analytics != "unknown" {
			t.Fatalf("declared source %q: %+v", source, got)
		}
	}

	for _, tc := range []struct {
		name string
		edit func(*offlinefixture.SuppliedOption)
		want string
	}{
		{"wrong leg", func(r *offlinefixture.SuppliedOption) { r.Selection.Symbol = v.short.Symbol }, "selection_mismatch"},
		{"wrong source", func(r *offlinefixture.SuppliedOption) { r.Selection.Source = "opra" }, "selection_mismatch"},
		{"same slot other instant", func(r *offlinefixture.SuppliedOption) { r.Selection.AsOf = v.asOf.Add(time.Nanosecond) }, "selection_mismatch"},
		{"not returned", func(r *offlinefixture.SuppliedOption) { r.Returned = false }, "missing_symbol"},
		{"no quote", func(r *offlinefixture.SuppliedOption) { r.QuotePresent = false }, "missing_quote"},
		{"no timestamp", func(r *offlinefixture.SuppliedOption) { r.QuoteAt = time.Time{} }, "missing_quote_timestamp"},
		{"stale", func(r *offlinefixture.SuppliedOption) { r.QuoteAt = r.QuoteAt.Add(-time.Nanosecond) }, "stale_quote"},
		{"future", func(r *offlinefixture.SuppliedOption) { r.QuoteAt = v.asOf.Add(time.Nanosecond) }, "future_quote"},
		{"missing bid", func(r *offlinefixture.SuppliedOption) { r.Bid = "" }, "missing_quote"},
		{"missing ask", func(r *offlinefixture.SuppliedOption) { r.Ask = "" }, "missing_quote"},
		{"zero bid", func(r *offlinefixture.SuppliedOption) { r.Bid = "0.00" }, "invalid_quote"},
		{"zero ask", func(r *offlinefixture.SuppliedOption) { r.Ask = "0" }, "invalid_quote"},
		{"locked", func(r *offlinefixture.SuppliedOption) { r.Ask = "0.980" }, "locked_market"},
		{"crossed", func(r *offlinefixture.SuppliedOption) { r.Bid = "1.04" }, "crossed_market"},
		{"wide", func(r *offlinefixture.SuppliedOption) { r.Ask = "1.04" }, "wide_spread"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := base
			tc.edit(&row)
			got := offlinefixture.AdaptSuppliedOption(base.Selection, row, v.limits)
			if got.Reason != tc.want || got.Selection != base.Selection || got.Rights != "unknown" ||
				got.Calendar != "unknown" || got.Analytics != "unknown" {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
			if tc.want == "selection_mismatch" || !row.Returned || !row.QuotePresent {
				if got.Bid.Lexeme != "" || got.Ask.Lexeme != "" || !got.QuoteUTC.IsZero() {
					t.Fatalf("unbound quote leaked: %+v", got)
				}
			} else if got.Bid.Lexeme != row.Bid || got.Ask.Lexeme != row.Ask {
				t.Fatalf("lost side presence: %+v", got)
			}
		})
	}
}

func TestSuppliedOptionSnapshotTiming(t *testing.T) {
	v := syntheticV()
	base := suppliedVLeg(v.long, v.asOf, "0.98", "1.03")
	base.Selection.Source = "opra"
	base.TradeAt = v.asOf.In(time.FixedZone("fixture", -4*3600))
	for _, tc := range []struct {
		name string
		edit func(*offlinefixture.SuppliedOption)
		want string
	}{
		{"trade at receipt", func(r *offlinefixture.SuppliedOption) { r.ReceivedAt = r.TradeAt }, "quote_only"},
		{"fresh trade stale quote", func(r *offlinefixture.SuppliedOption) { r.QuoteAt = r.QuoteAt.Add(-time.Nanosecond) }, "stale_quote"},
		{"trade without quote time", func(r *offlinefixture.SuppliedOption) { r.QuoteAt = time.Time{} }, "missing_quote_timestamp"},
		{"missing receipt", func(r *offlinefixture.SuppliedOption) { r.ReceivedAt = time.Time{} }, "missing_receipt"},
		{"future receipt", func(r *offlinefixture.SuppliedOption) { r.ReceivedAt = v.asOf.Add(time.Nanosecond) }, "future_receipt"},
		{"quote after receipt", func(r *offlinefixture.SuppliedOption) {
			r.TradeAt = time.Time{}
			r.ReceivedAt = r.QuoteAt.Add(-time.Nanosecond)
		}, "quote_after_receipt"},
		{"trade after receipt", func(r *offlinefixture.SuppliedOption) { r.ReceivedAt = v.asOf.Add(-time.Nanosecond) }, "trade_after_receipt"},
		{"old trade timely quote", func(r *offlinefixture.SuppliedOption) {
			r.TradeAt = r.QuoteAt.Add(-time.Hour)
			r.ReceivedAt = r.QuoteAt
		}, "quote_only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := base
			tc.edit(&row)
			got := offlinefixture.AdaptSuppliedOption(base.Selection, row, v.limits)
			if got.Reason != tc.want || got.QuoteUTC != row.QuoteAt.UTC() ||
				got.TradeUTC != row.TradeAt.UTC() || got.ReceivedUTC != row.ReceivedAt.UTC() ||
				got.Rights != "unknown" || got.Calendar != "unknown" || got.Analytics != "unknown" {
				t.Fatalf("got %+v, want %s with separate snapshot times", got, tc.want)
			}
		})
	}

	indicative := base
	indicative.Selection.Source = "indicative"
	got := offlinefixture.AdaptSuppliedOption(base.Selection, indicative, v.limits)
	if got.Reason != "selection_mismatch" || got.Rights != "unknown" || !got.QuoteUTC.IsZero() ||
		!got.TradeUTC.IsZero() || !got.ReceivedUTC.IsZero() || got.Bid.Lexeme != "" || got.Ask.Lexeme != "" {
		t.Fatalf("indicative snapshot leaked into OPRA evidence: %+v", got)
	}
}

func TestSuppliedOptionExactCents(t *testing.T) {
	v := syntheticV()
	row := suppliedVLeg(v.long, v.asOf, "92233720368547758.06", "92233720368547758.07")
	got := offlinefixture.AdaptSuppliedOption(row.Selection, row, v.limits)
	if got.Reason != "quote_only" || got.Bid.Cents != math.MaxInt64-1 || got.Ask.Cents != math.MaxInt64 {
		t.Fatalf("adjacent exact cents: %+v", got)
	}
	row.Bid, row.Ask = "1."+strings.Repeat("0", 46), "101e-2"
	if got := offlinefixture.AdaptSuppliedOption(row.Selection, row, v.limits); got.Reason != "quote_only" {
		t.Fatalf("48-byte price: %+v", got)
	}
	for _, raw := range []string{
		"1." + strings.Repeat("0", 47), "92233720368547758.08", "0.001", "1.00000000000000000001",
		"1e999999999999999999999", "0e33", "0e-33", "-1", "+1", "01", ".1", "1.", " 1", "1/2", "NaN", "Inf",
	} {
		row.Ask = raw
		got := offlinefixture.AdaptSuppliedOption(row.Selection, row, v.limits)
		if got.Reason != "invalid_price" || got.Bid.Lexeme != "" || got.Ask.Lexeme != "" {
			t.Fatalf("invalid lexeme %q: %+v", raw, got)
		}
	}
}
