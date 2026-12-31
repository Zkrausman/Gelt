package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestOverlayFrozenParity(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	j := slices.Index(etf.Sessions, int64(start+day))
	etf.Bars["GLD"][j+1][1], etf.Bars["GLD"][j+3][0] = "110", "107"
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	until, _ := slices.BinarySearch(etf.Sessions, int64(bearEnd))
	etf.Bars["GLD"][first-1][1], etf.Bars["GLD"][first+1][0] = "110", "103"
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	plan := planDefense(e, etf.Sessions, cappedCore)
	policy := pathPolicy{window: 20, defense: &plan, gate: btcSignedGate(c.rows["BTC/USD"])}
	for tier := int64(1); tier <= 3; tier++ {
		marks, run, err := policy.path(e, c, plan.symbols, nil, "invvol", EnforceBreaker, tier)
		if err != nil || run.Sides != [2]int{2, 2} {
			t.Fatal(tier, err, run)
		}
		bear, err := crisisBear(coreStudy{e: e, sessions: etf.Sessions}, plan, first, until, tier)
		if err != nil || bear.account.Sides != 2 {
			t.Fatal(tier, err, bear.account)
		}
		for _, m := range []overlayMarket{
			{e: e, c: c, dates: crypto.Sessions, first: -1, policy: policy},
			{e: e, dates: etf.Sessions[first:until], first: first, policy: policy},
		} {
			want, fees, dd := marks, run.Fees[0].Add(run.Fees[1]), run.MaxDD
			if m.first >= 0 {
				want, fees, dd = bear.marks, bear.account.Fees, bear.account.MaxDD
			}
			a := newOverlay(m, overlayAllocations[0], tier)
			for i := range m.dates {
				if err := a.advance(m, i); err != nil || a.audit.Final != want[i] {
					t.Fatal(tier, i, err, a.audit.Final, want[i])
				}
			}
			if a.audit.MaxDD != dd || a.lead[0].fees.Add(a.lead[1].fees) != fees {
				t.Fatal(tier, a.audit)
			}
		}
	}
}

func TestOverlayCalmar(t *testing.T) {
	t.Parallel()
	if _, ok := overlayCalmar(money.Int(500), money.Decimal{}, 365); ok {
		t.Fatal("undefined ratio")
	}
	for _, tc := range []struct {
		final, days int64
		want        string
	}{{550, 365, "1"}, {605, 730, "1"}, {405, 730, "-1"}} {
		got, ok := overlayCalmar(money.Int(tc.final), money.MustParse("0.1"), tc.days)
		if !ok || got.String() != tc.want {
			t.Fatal(tc, got)
		}
	}
}
