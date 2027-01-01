package catalog_test

import (
	"math"
	"testing"

	"gelt/internal/catalog"
	"gelt/internal/money"
)

func TestSpotEligibility(t *testing.T) {
	for _, group := range []struct {
		class                   catalog.AssetClass
		symbols                 []string
		session, minimum, below string
	}{
		{catalog.AssetEquity, []string{"XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY",
			"GLD", "IEF", "TLT", "QQQ", "SMH", "SPY", "BIL", "SGOV"}, "NYSE", "1.00", "0.999999999999999999"},
		{catalog.AssetCrypto, []string{"BTC/USD", "ETH/USD"}, "24/7", "10.00", "9.999999999999999999"},
	} {
		for _, symbol := range group.symbols {
			t.Run(symbol, func(t *testing.T) {
				q := catalog.EligibilityQuery{Class: group.class, Symbol: symbol, Tier3Locked: true,
					OwnerBTC: money.MustParse("0.000207247"), AccountEquityUSD: money.Int(500)}
				for _, tc := range []struct {
					usd  string
					code catalog.EligibilityCode
				}{
					{"0", catalog.BelowMinimum}, {group.below, catalog.BelowMinimum},
					{group.minimum, catalog.SpotEligible}, {"10.01", catalog.SpotEligible},
				} {
					q.NotionalUSD = money.MustParse(tc.usd)
					want := catalog.AssetEligibility{Code: tc.code, Class: group.class, Session: group.session,
						MinNotionalUSD: money.MustParse(group.minimum), Tier3Locked: true}
					if got := catalog.CheckAssetEligibility(q); got != want {
						t.Errorf("%s USD: got %+v, want %+v", tc.usd, got, want)
					}
				}
			})
		}
	}
}

func TestUnsupportedAssets(t *testing.T) {
	for _, tc := range []struct {
		class  catalog.AssetClass
		symbol string
	}{
		{catalog.AssetCrypto, "BTC"}, {catalog.AssetCrypto, "ETH"}, {catalog.AssetCrypto, "btc/usd"},
		{catalog.AssetCrypto, "BTC/USD "}, {catalog.AssetCrypto, "DOGE/USD"}, {catalog.AssetEquity, "AAPL"},
		{catalog.AssetEquity, ""}, {catalog.AssetEquity, "BTC/USD"}, {catalog.AssetCrypto, "SPY"}, {"", "SPY"},
	} {
		q := catalog.EligibilityQuery{Class: tc.class, Symbol: tc.symbol, Tier3Locked: true,
			OwnerBTC: money.MustParse("0.000207247"), NotionalUSD: money.Int(100), AccountEquityUSD: money.Int(3000)}
		if got := catalog.CheckAssetEligibility(q); got.Code != catalog.UnsupportedAsset || !got.Tier3Locked {
			t.Errorf("%q %q: %+v", tc.class, tc.symbol, got)
		}
	}
}

func TestOptionsCapital(t *testing.T) {
	for _, tc := range []struct {
		equity string
		want   catalog.EligibilityCode
	}{
		{"0", catalog.OptionsCapitalShort}, {"2499.999999999999999999", catalog.OptionsCapitalShort},
		{"2500.00", catalog.OptionsCapitalMet}, {"2500.01", catalog.OptionsCapitalMet},
	} {
		q := catalog.EligibilityQuery{Class: catalog.AssetOptions, Tier3Locked: true,
			OwnerBTC: money.MustParse("0.000207248"), AccountEquityUSD: money.MustParse(tc.equity)}
		want := catalog.AssetEligibility{Class: catalog.AssetOptions, Code: tc.want, Tier3Locked: true}
		if got := catalog.CheckAssetEligibility(q); got != want {
			t.Errorf("%s equity: got %+v, want %+v", tc.equity, got, want)
		}
	}
}

func TestInvalidEligibilityAmounts(t *testing.T) {
	invalid := money.Ratio(math.NaN())
	for _, tc := range []struct {
		notional, equity, owner money.Decimal
	}{
		{invalid, money.Int(500), money.Int(1)},
		{money.Int(10), invalid, money.Int(1)},
		{money.Int(10), money.Int(500), invalid},
		{money.Int(-1), money.Int(500), money.Int(1)},
		{money.Int(10), money.Int(-1), money.Int(1)},
	} {
		q := catalog.EligibilityQuery{Class: catalog.AssetCrypto, Symbol: "BTC/USD", Tier3Locked: true,
			NotionalUSD: tc.notional, AccountEquityUSD: tc.equity, OwnerBTC: tc.owner}
		if got := catalog.CheckAssetEligibility(q); got.Code != catalog.InvalidAmount || !got.Tier3Locked {
			t.Errorf("invalid amount: %+v", got)
		}
	}
}
