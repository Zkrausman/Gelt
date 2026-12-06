package offlinefixture_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"gelt/pkg/options/offlinefixture"
)

func testLimits() offlinefixture.Limits {
	return offlinefixture.Limits{MaxQuoteCents: 200, MaxQuantity: 3}
}

func testInput() offlinefixture.Input {
	return offlinefixture.Input{
		Symbol: "FICT260821C00200000", AsOfDate: "2026-08-20",
		BidCents: 100, AskCents: 125, Quantity: 1,
	}
}

func TestInputExplicitFictionalBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*offlinefixture.Input, *offlinefixture.Limits)
		want error
	}{
		{"valid", func(*offlinefixture.Input, *offlinefixture.Limits) {}, nil},
		{"maximum", func(f *offlinefixture.Input, l *offlinefixture.Limits) {
			f.AskCents = l.MaxQuoteCents
			f.Quantity = float64(l.MaxQuantity)
		}, nil},
		{"zero-bid", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.BidCents = 0 }, nil},
		{"locked", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.BidCents = f.AskCents }, nil},
		{"max-integer-cents", func(f *offlinefixture.Input, l *offlinefixture.Limits) {
			l.MaxQuoteCents = math.MaxInt64
			f.AskCents = math.MaxInt64
			f.BidCents = math.MaxInt64
		}, nil},
		{"max-uint32-quantity", func(f *offlinefixture.Input, l *offlinefixture.Limits) {
			l.MaxQuantity = math.MaxUint32
			f.Quantity = float64(math.MaxUint32)
		}, nil},
		{"leap-day", func(f *offlinefixture.Input, _ *offlinefixture.Limits) {
			f.Symbol = "FICT280229P00200000"
			f.AsOfDate = "2028-02-28"
		}, nil},
		{"year-boundary", func(f *offlinefixture.Input, _ *offlinefixture.Limits) {
			f.Symbol = "FICT270101C00200000"
			f.AsOfDate = "2026-12-31"
		}, nil},
		{"no-quote-limit", func(_ *offlinefixture.Input, l *offlinefixture.Limits) { l.MaxQuoteCents = 0 }, offlinefixture.ErrLimits},
		{"negative-limit", func(_ *offlinefixture.Input, l *offlinefixture.Limits) { l.MaxQuoteCents = -1 }, offlinefixture.ErrLimits},
		{"no-quantity-limit", func(_ *offlinefixture.Input, l *offlinefixture.Limits) { l.MaxQuantity = 0 }, offlinefixture.ErrLimits},
		{"bad-symbol", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Symbol = "FICT260821X00200000" }, offlinefixture.ErrSymbol},
		{"space-in-symbol", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Symbol = "FICT 260821C00200000" }, offlinefixture.ErrSymbol},
		{"oversize-symbol", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Symbol = strings.Repeat("X", 4096) }, offlinefixture.ErrSymbol},
		{"zero-strike", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Symbol = "FICT260821C00000000" }, offlinefixture.ErrSymbol},
		{"invalid-expiry", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Symbol = "FICT270229C00200000" }, offlinefixture.ErrDate},
		{"invalid-as-of", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.AsOfDate = "2026-02-29" }, offlinefixture.ErrDate},
		{"noncanonical-as-of", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.AsOfDate = "2026-8-20" }, offlinefixture.ErrDate},
		{"as-of-outside-fixture-century", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.AsOfDate = "1999-12-31" }, offlinefixture.ErrDate},
		{"same-day", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.AsOfDate = "2026-08-21" }, offlinefixture.ErrDate},
		{"expired", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.AsOfDate = "2026-08-22" }, offlinefixture.ErrDate},
		{"negative-bid", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.BidCents = -1 }, offlinefixture.ErrQuote},
		{"negative-ask", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.AskCents = -1 }, offlinefixture.ErrQuote},
		{"crossed", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.BidCents = f.AskCents + 1 }, offlinefixture.ErrQuote},
		{"zero-ask", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.BidCents = 0; f.AskCents = 0 }, offlinefixture.ErrQuote},
		{"quote-over", func(f *offlinefixture.Input, l *offlinefixture.Limits) { f.AskCents = l.MaxQuoteCents + 1 }, offlinefixture.ErrQuote},
		{"caller-narrower-quote", func(_ *offlinefixture.Input, l *offlinefixture.Limits) { l.MaxQuoteCents = 124 }, offlinefixture.ErrQuote},
		{"quantity-zero", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Quantity = 0 }, offlinefixture.ErrQuantity},
		{"quantity-negative", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Quantity = -1 }, offlinefixture.ErrQuantity},
		{"quantity-fractional", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Quantity = 1.5 }, offlinefixture.ErrQuantity},
		{"quantity-over", func(f *offlinefixture.Input, l *offlinefixture.Limits) { f.Quantity = float64(l.MaxQuantity) + 1 }, offlinefixture.ErrQuantity},
		{"quantity-nan", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Quantity = math.NaN() }, offlinefixture.ErrQuantity},
		{"quantity-positive-infinity", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Quantity = math.Inf(1) }, offlinefixture.ErrQuantity},
		{"quantity-negative-infinity", func(f *offlinefixture.Input, _ *offlinefixture.Limits) { f.Quantity = math.Inf(-1) }, offlinefixture.ErrQuantity},
		{"quantity-uint32-overflow-boundary", func(f *offlinefixture.Input, l *offlinefixture.Limits) {
			l.MaxQuantity = math.MaxUint32
			f.Quantity = float64(math.MaxUint32) + 1
		}, offlinefixture.ErrQuantity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, limits := testInput(), testLimits()
			tc.edit(&input, &limits)
			for i := 0; i < 3; i++ {
				if got := offlinefixture.ValidateInput(input, limits); got != tc.want {
					t.Fatalf("run %d got %v; want %v", i+1, got, tc.want)
				}
			}
		})
	}
}

func testGroup() offlinefixture.Group {
	return offlinefixture.Group{
		Underlying: "FICT", AsOfDate: "2026-08-20",
		Members: []offlinefixture.Member{
			{Kind: "option", Symbol: "FICT260821C00200000", BidCents: 100, AskCents: 125, Quantity: 1},
			{Kind: "option", Symbol: "FICT260821P00300000", BidCents: 75, AskCents: 100, Quantity: 1},
		},
	}
}

func addTestMember(group *offlinefixture.Group, symbol string) {
	group.Members = append(group.Members, offlinefixture.Member{
		Kind: "option", Symbol: symbol, BidCents: 0, AskCents: 100, Quantity: 2,
	})
}

func TestGroupStructuralBoundariesOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*offlinefixture.Group, *offlinefixture.GroupLimits)
		want error
	}{
		{"two", func(*offlinefixture.Group, *offlinefixture.GroupLimits) {}, nil},
		{"caller-exact-two", func(_ *offlinefixture.Group, l *offlinefixture.GroupLimits) { l.MaxMembers = 2 }, nil},
		{"four", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) {
			addTestMember(g, "FICT260822C00210000")
			addTestMember(g, "FICT260823P00310000")
		}, nil},
		{"no-count-limit", func(_ *offlinefixture.Group, l *offlinefixture.GroupLimits) { l.MaxMembers = 0 }, offlinefixture.ErrLimits},
		{"limit-below-two", func(_ *offlinefixture.Group, l *offlinefixture.GroupLimits) { l.MaxMembers = 1 }, offlinefixture.ErrLimits},
		{"limit-over-four", func(_ *offlinefixture.Group, l *offlinefixture.GroupLimits) { l.MaxMembers = 5 }, offlinefixture.ErrLimits},
		{"invalid-per-member-limit", func(_ *offlinefixture.Group, l *offlinefixture.GroupLimits) { l.PerMember.MaxQuantity = 0 }, offlinefixture.ErrLimits},
		{"empty", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members = nil }, offlinefixture.ErrLegCount},
		{"one", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members = g.Members[:1] }, offlinefixture.ErrLegCount},
		{"five", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) {
			addTestMember(g, "FICT260822C00210000")
			addTestMember(g, "FICT260823P00310000")
			addTestMember(g, "FICT260824C00220000")
		}, offlinefixture.ErrLegCount},
		{"caller-narrower", func(g *offlinefixture.Group, l *offlinefixture.GroupLimits) {
			l.MaxMembers = 2
			addTestMember(g, "FICT260822C00210000")
		}, offlinefixture.ErrLegCount},
		{"equity-member", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members[1].Kind = "equity" }, offlinefixture.ErrLegKind},
		{"missing-kind", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members[1].Kind = "" }, offlinefixture.ErrLegKind},
		{"mixed-underlying", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) {
			g.Members[1].Symbol = "OTHER260821P00300000"
		}, offlinefixture.ErrUnderlying},
		{"declared-root-mismatch", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Underlying = "OTHER" }, offlinefixture.ErrUnderlying},
		{"invalid-declared-root", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Underlying = "FICT/" }, offlinefixture.ErrUnderlying},
		{"duplicate-symbol", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) {
			g.Members[1].Symbol = g.Members[0].Symbol
		}, offlinefixture.ErrDuplicate},
		{"malformed-second-symbol", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members[1].Symbol = "synthetic-secret" }, offlinefixture.ErrSymbol},
		{"invalid-shared-date", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.AsOfDate = "2026-13-01" }, offlinefixture.ErrDate},
		{"same-day-second-expiry", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) {
			g.Members[1].Symbol = "FICT260820P00300000"
		}, offlinefixture.ErrDate},
		{"second-crossed", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members[1].BidCents = 101 }, offlinefixture.ErrQuote},
		{"second-quantity-fractional", func(g *offlinefixture.Group, _ *offlinefixture.GroupLimits) { g.Members[1].Quantity = 1.5 }, offlinefixture.ErrQuantity},
		{"caller-member-limit", func(g *offlinefixture.Group, l *offlinefixture.GroupLimits) {
			g.Members[1].Quantity = 2
			l.PerMember.MaxQuantity = 1
		}, offlinefixture.ErrQuantity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group, limits := testGroup(), offlinefixture.GroupLimits{PerMember: testLimits(), MaxMembers: 4}
			tc.edit(&group, &limits)
			before := group
			before.Members = append([]offlinefixture.Member(nil), group.Members...)
			for i := 0; i < 3; i++ {
				if got := offlinefixture.ValidateGroup(group, limits); got != tc.want {
					t.Fatalf("run %d got %v; want %v", i+1, got, tc.want)
				}
			}
			if !reflect.DeepEqual(before, group) {
				t.Fatal("validator changed fixture input")
			}
		})
	}
}

func FuzzInputDeterministic(f *testing.F) {
	base := testInput()
	f.Add(base.Symbol, base.AsOfDate, base.BidCents, base.AskCents, base.Quantity)
	f.Add("synthetic-secret", "2026-02-29", int64(-1), int64(0), math.NaN())
	f.Fuzz(func(t *testing.T, symbol, date string, bid, ask int64, quantity float64) {
		input := offlinefixture.Input{Symbol: symbol, AsOfDate: date, BidCents: bid, AskCents: ask, Quantity: quantity}
		first := offlinefixture.ValidateInput(input, testLimits())
		if second := offlinefixture.ValidateInput(input, testLimits()); second != first {
			t.Fatal("same fixture produced a different diagnostic")
		}
		switch first {
		case nil, offlinefixture.ErrSymbol, offlinefixture.ErrDate, offlinefixture.ErrQuote, offlinefixture.ErrQuantity:
		default:
			t.Fatal("unexpected fixture diagnostic")
		}
	})
}
