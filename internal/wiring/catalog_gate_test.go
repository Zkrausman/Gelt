package wiring_test

import (
	"testing"

	"gelt/internal/catalog"
	"gelt/internal/money"
	"gelt/internal/wiring"
)

func TestCatalogGate(t *testing.T) {
	for _, tc := range []struct {
		class                           catalog.AssetClass
		symbol, notional, equity, owner string
		locked                          bool
		want                            catalog.EligibilityCode
	}{
		{catalog.AssetEquity, "SPY", "1", "500", "0.000207247", true, catalog.SpotEligible},
		{catalog.AssetEquity, "SPY", "0.99", "500", "0.000207247", true, catalog.BelowMinimum},
		{catalog.AssetCrypto, "BTC/USD", "10", "500", "0.000207247", true, catalog.SpotEligible},
		{catalog.AssetCrypto, "BTC/USD", "9.99", "500", "1", true, catalog.BelowMinimum},
		{catalog.AssetCrypto, "BTC", "10", "500", "0.000207247", true, catalog.UnsupportedAsset},
		{catalog.AssetCrypto, "BTC/USD", "10", "500", "0.000207246999999999", true, catalog.OwnerFloorBreach},
		{catalog.AssetEquity, "GLD", "1", "500", "0", true, catalog.OwnerFloorBreach},
		{catalog.AssetCrypto, "ETH/USD", "10", "500", "0.000207247", false, catalog.Tier3LockRequired},
		{catalog.AssetOptions, "", "0", "2499.99", "1", true, catalog.OptionsCapitalShort},
		{catalog.AssetOptions, "", "0", "2500", "0.000207247", true, catalog.OptionsCapitalMet},
		{catalog.AssetOptions, "", "0", "2500", "0.000207246", true, catalog.OwnerFloorBreach},
		{catalog.AssetOptions, "", "0", "3000", "0.000207247", false, catalog.Tier3LockRequired},
		{catalog.AssetOptions, "BTC", "0", "3000", "0.000207247", true, catalog.OptionsCapitalOnly},
		{catalog.AssetOptions, "", "1", "3000", "0.000207247", true, catalog.OptionsCapitalOnly},
	} {
		q := catalog.EligibilityQuery{Class: tc.class, Symbol: tc.symbol, NotionalUSD: money.MustParse(tc.notional),
			AccountEquityUSD: money.MustParse(tc.equity), OwnerBTC: money.MustParse(tc.owner), Tier3Locked: tc.locked}
		got := wiring.CatalogGate(q)
		if got.Code != tc.want || !got.Tier3Locked || got != wiring.CatalogGate(q) {
			t.Errorf("%+v: got %+v, want stable locked result %s", q, got, tc.want)
		}
	}
}
