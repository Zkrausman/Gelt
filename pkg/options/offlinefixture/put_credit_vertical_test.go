package offlinefixture_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"gelt/pkg/options/offlinefixture"
	"gelt/pkg/pricing"
)

// V is a test-only pair of constructed observations. Premium cents are
// supplied separately from the quotes and model values. No fill is inferred.
type vLeg struct {
	offlinefixture.OptionSample
	quantity, multiplier int64
	premiumCents         int64
}

type vFixture struct {
	asOf        time.Time
	limits      offlinefixture.ObservationLimits
	long, short vLeg
}

func syntheticV() vFixture {
	asOf := time.Date(2026, 8, 20, 14, 5, 1, 0, time.UTC)
	quote := asOf.Add(-2 * time.Second)
	return vFixture{
		asOf:   asOf,
		limits: offlinefixture.ObservationLimits{MaxAge: 2 * time.Second, MaxSpreadCents: 5},
		long: vLeg{
			OptionSample: offlinefixture.OptionSample{
				Symbol: "FICT260918P00090000", QuoteAt: quote,
				BidPresent: true, BidCents: 98, AskPresent: true, AskCents: 103,
				IV: .30, Model: pricing.Result{Price: 1.01, Delta: -.2, Gamma: .03, Vega: 8, Theta: -12, Rho: -2, GreeksAvailable: true},
			},
			quantity: 2, multiplier: 10, premiumCents: 100,
		},
		short: vLeg{
			OptionSample: offlinefixture.OptionSample{
				Symbol: "FICT260918P00095000", QuoteAt: quote.In(time.FixedZone("fixture", -4*3600)),
				BidPresent: true, BidCents: 297, AskPresent: true, AskCents: 301,
				IV: .28, Model: pricing.Result{Price: 2.99, Delta: -.4, Gamma: .05, Vega: 11, Theta: -16, Rho: -3, GreeksAvailable: true},
			},
			quantity: -2, multiplier: 10, premiumCents: 300,
		},
	}
}

func (v vFixture) observe() (*pricing.ExpirationPayoff, string) {
	long, short := v.long, v.short
	longObs := offlinefixture.ObserveOption(v.asOf, long.OptionSample, v.limits)
	shortObs := offlinefixture.ObserveOption(v.asOf, short.OptionSample, v.limits)
	if !longObs.Usable() {
		return nil, "long_" + longObs.Reason
	}
	if !shortObs.Usable() {
		return nil, "short_" + shortObs.Reason
	}
	if !longObs.QuoteUTC.Equal(shortObs.QuoteUTC) {
		return nil, "quote_skew"
	}

	// ObserveOption validated both fixture symbols. The final nine bytes
	// encode right and strike in thousandths. The prefix is root + YYMMDD.
	li, si := len(long.Symbol)-9, len(short.Symbol)-9
	if long.Symbol[:li] != short.Symbol[:si] {
		return nil, "root_or_expiry"
	}
	if long.Symbol[li] != 'P' || short.Symbol[si] != 'P' {
		return nil, "requires_puts"
	}
	low, errLow := strconv.Atoi(long.Symbol[li+1:])
	high, errHigh := strconv.Atoi(short.Symbol[si+1:])
	if errLow != nil || errHigh != nil || low >= high {
		return nil, "strike_order"
	}
	if long.quantity <= 0 || short.quantity != -long.quantity || long.multiplier <= 0 || short.multiplier != long.multiplier {
		return nil, "unmatched_protection"
	}
	if long.premiumCents <= 0 || short.premiumCents <= long.premiumCents {
		return nil, "invalid_credit"
	}

	leg := func(input vLeg, strike int) pricing.StructureLeg {
		return pricing.StructureLeg{
			Option: pricing.Put, Strike: float64(strike) / 1000,
			Quantity: input.quantity, Multiplier: input.multiplier,
			Premium: float64(input.premiumCents) / 100,
		}
	}
	payoff, err := pricing.AnalyzeExpirationPayoff(pricing.OptionStructure{
		Kind: pricing.VerticalSpread,
		Legs: []pricing.StructureLeg{leg(long, low), leg(short, high)},
	})
	if err != nil || payoff.MaxProfit.Unbounded || payoff.MaxLoss.Unbounded {
		return nil, "invalid_payoff"
	}
	return &payoff, "usable"
}

func TestSyntheticVProtectedPutCredit(t *testing.T) {
	v := syntheticV()
	got, reason := v.observe()
	if reason != "usable" || got == nil {
		t.Fatalf("valid synthetic V rejected: %s", reason)
	}
	// 20 units, $2 credit per unit, $5 strike width. Check both signed
	// extrema and the isolated break-even independently of the pricing code.
	if got.MaxProfit != (pricing.PayoffLimit{Value: 40}) || got.MaxLoss != (pricing.PayoffLimit{Value: -60}) ||
		len(got.BreakEvenRegions) != 1 || got.BreakEvenRegions[0] != (pricing.BreakEvenRegion{LowerSpot: 93, UpperSpot: 93}) {
		t.Fatalf("unexpected synthetic V expiration payoff: %+v", got)
	}
	t.Logf("synthetic V %s as_of=%s quote=%s max_profit=%g max_loss=%g", reason, v.asOf, v.long.QuoteAt, got.MaxProfit.Value, got.MaxLoss.Value)
}

func TestSyntheticCondorPutBinding(t *testing.T) {
	// This comparison fixes V's put pair before reading the four rows.
	// Call strikes and premiums are fictional inputs, not selection rules.
	v := syntheticV()
	quote := func(symbol, bid, ask string) offlinefixture.SuppliedOption {
		return offlinefixture.SuppliedOption{
			Selection: offlinefixture.OptionSelection{Symbol: symbol, Source: "synthetic", AsOf: v.asOf},
			Returned:  true, QuotePresent: true, QuoteAt: v.long.QuoteAt, ReceivedAt: v.asOf,
			Bid: bid, Ask: ask,
		}
	}
	legs := [...]struct {
		requested string
		right     pricing.OptionType
		terms     vLeg
		row       offlinefixture.SuppliedOption
	}{
		{v.long.Symbol, pricing.Put, v.long, quote("FICT260918P00090000", "0.98", "1.03")},
		{v.short.Symbol, pricing.Put, v.short, quote("FICT260918P00095000", "2.97", "3.01")},
		{"FICT260918C00105000", pricing.Call, v.short, quote("FICT260918C00105000", "2.98", "3.02")},
		{"FICT260918C00110000", pricing.Call, v.long, quote("FICT260918C00110000", "0.99", "1.01")},
	}
	for _, tc := range []struct {
		protection string
		maxLoss    float64
		want       string
	}{
		{"FICT260918P00090000", -20, "quote_only"},
		{"FICT260918P00089000", -40, "selection_mismatch"},
	} {
		legs[0].row.Selection.Symbol = tc.protection
		// Both condors are bounded in isolation. A $1 wider put wing
		// changes the downside by $20 even with unchanged premiums.
		shape := pricing.OptionStructure{Kind: pricing.IronCondor}
		for i, leg := range legs {
			row := leg.row
			got := offlinefixture.AdaptSuppliedOption(row.Selection, row, v.limits)
			if got.Reason != "quote_only" || got.QuoteUTC != v.long.QuoteAt || got.Rights != "unknown" {
				t.Fatalf("standalone leg %d: %+v", i, got)
			}
			symbol := got.Selection.Symbol
			strike, err := strconv.Atoi(symbol[len(symbol)-8:])
			if err != nil {
				t.Fatal(err)
			}
			shape.Legs = append(shape.Legs, pricing.StructureLeg{
				Option: leg.right, Strike: float64(strike) / 1000,
				Quantity: leg.terms.quantity, Multiplier: leg.terms.multiplier,
				Premium: float64(leg.terms.premiumCents) / 100,
			})

			request := offlinefixture.OptionSelection{Symbol: leg.requested, Source: "synthetic", AsOf: v.asOf}
			want := "quote_only"
			if i == 0 {
				want = tc.want
			}
			bound := offlinefixture.AdaptSuppliedOption(request, row, v.limits)
			if bound.Reason != want || bound.Selection != request || bound.Rights != "unknown" {
				t.Fatalf("requested %s, received %s: got %+v, want %s", request.Symbol, symbol, bound, want)
			}
		}
		payoff, err := pricing.AnalyzeExpirationPayoff(shape)
		if err != nil || payoff.MaxLoss != (pricing.PayoffLimit{Value: tc.maxLoss}) {
			t.Fatalf("%s: standalone payoff=%+v err=%v", tc.protection, payoff, err)
		}
	}
}

func TestSyntheticVRejectsInvalidPair(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*vFixture)
		want string
	}{
		{"missing protection", func(v *vFixture) { v.long = vLeg{} }, "long_fixture-symbol"},
		{"missing short", func(v *vFixture) { v.short = vLeg{} }, "short_fixture-symbol"},
		{"wrong root", func(v *vFixture) { v.short.Symbol = "OTHER260918P00095000" }, "root_or_expiry"},
		{"wrong expiry", func(v *vFixture) { v.short.Symbol = "FICT261016P00095000" }, "root_or_expiry"},
		{"call protection", func(v *vFixture) { v.long.Symbol = "FICT260918C00090000" }, "requires_puts"},
		{"short call", func(v *vFixture) { v.short.Symbol = "FICT260918C00095000" }, "requires_puts"},
		{"duplicate", func(v *vFixture) { v.short.Symbol = v.long.Symbol }, "strike_order"},
		{"reversed strikes", func(v *vFixture) { v.long.Symbol, v.short.Symbol = v.short.Symbol, v.long.Symbol }, "strike_order"},
		{"reversed sides", func(v *vFixture) { v.long.quantity, v.short.quantity = -2, 2 }, "unmatched_protection"},
		{"same side", func(v *vFixture) { v.short.quantity = 2 }, "unmatched_protection"},
		{"underprotected", func(v *vFixture) { v.long.quantity = 1 }, "unmatched_protection"},
		{"no size", func(v *vFixture) { v.long.quantity, v.short.quantity = 0, 0 }, "unmatched_protection"},
		{"mismatched multiplier", func(v *vFixture) { v.short.multiplier++ }, "unmatched_protection"},
		{"no multiplier", func(v *vFixture) { v.long.multiplier, v.short.multiplier = 0, 0 }, "unmatched_protection"},
		{"missing premium", func(v *vFixture) { v.long.premiumCents = 0 }, "invalid_credit"},
		{"zero credit", func(v *vFixture) { v.short.premiumCents = v.long.premiumCents }, "invalid_credit"},
		{"debit", func(v *vFixture) { v.short.premiumCents = 99 }, "invalid_credit"},
		{"pricing limit", func(v *vFixture) { v.short.premiumCents = math.MaxInt64 }, "invalid_payoff"},
		{"same slot different instant", func(v *vFixture) { v.short.QuoteAt = v.short.QuoteAt.Add(time.Nanosecond) }, "quote_skew"},
		{"stale long", func(v *vFixture) { v.long.QuoteAt = v.long.QuoteAt.Add(-time.Nanosecond) }, "long_stale_quote"},
		{"future short", func(v *vFixture) { v.short.QuoteAt = v.asOf.Add(time.Nanosecond) }, "short_future_quote"},
		{"absent bid", func(v *vFixture) { v.long.BidPresent = false }, "long_missing_quote"},
		{"zero bid", func(v *vFixture) { v.short.BidCents = 0 }, "short_invalid_quote"},
		{"crossed", func(v *vFixture) { v.short.BidCents = 302 }, "short_crossed_market"},
		{"wide", func(v *vFixture) { v.long.AskCents++ }, "long_wide_spread"},
		{"missing Greeks", func(v *vFixture) { v.short.Model.GreeksAvailable = false }, "short_missing_greeks"},
		{"invalid IV", func(v *vFixture) { v.long.IV = math.NaN() }, "long_nonfinite_analytics"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := syntheticV()
			tc.edit(&v)
			if payoff, reason := v.observe(); payoff != nil || reason != tc.want {
				t.Fatalf("got payoff=%+v reason=%s, want no payoff and %s", payoff, reason, tc.want)
			}
		})
	}
}
