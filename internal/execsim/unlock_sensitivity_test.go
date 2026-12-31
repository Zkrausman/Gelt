package execsim

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestUnlockSensitivityBudgets(t *testing.T) {
	r := SimulateUnlockSensitivity()
	if !r.Synthetic || !r.Tier3Locked || !r.ShadowOnly || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Status != "NOT_QUALIFIED" || r.LiveAllocated != "0.00" || r.OptionsLiveUnlockUSD != "2500.00" ||
		r.OwnerBTCFloor != "0.000207247" || r.ReserveUSD != "50.00" || r.CapFraction != "0.15" ||
		r.DebitPerShareUSD != "1.24" || r.ContractFeeUSD != "0.65" || r.CryptoFeeBPS != 25 {
		t.Fatal(r)
	}
	want := []struct {
		account, capUSD, unused, leg, baselineFees, mixedFees, mixedBPS string
		contracts                                                       int64
	}{
		{"500.00", "75", "75", "225", "1.12359375", "1.12359375", "22.471875", 0},
		{"1000.00", "150", "23.4", "411.7", "2.37203125", "4.655926875", "46.55926875", 1},
		{"2500.00", "375", "121.8", "1098.4", "6.11734375", "10.685135", "42.74054", 2},
		{"5000.00", "750", "117", "2158.5", "12.35953125", "23.779009375", "47.55801875", 5},
	}
	if len(r.Rows) != len(want) {
		t.Fatal(r.Rows)
	}
	for i, w := range want {
		row := r.Rows[i]
		if row.AccountUSD != w.account || row.LiveOptionsUSD != "0.00" ||
			row.CapUSD != w.capUSD || row.ContractsPerLeg != w.contracts || row.UnusedCapUSD != w.unused ||
			row.WithVerticals.CryptoUSD != w.leg || row.Barbell.TotalFeesUSD != w.baselineFees ||
			row.WithVerticals.TotalFeesUSD != w.mixedFees || row.WithVerticals.AccountDragBPS != w.mixedBPS {
			t.Fatal(row)
		}
		// A third $124 debit fits $375 only if fees are incorrectly omitted.
		count := money.Int(w.contracts)
		budget := money.MustParse(row.OptionsBudgetUSD)
		if budget != count.Mul(money.MustParse("126.60")) ||
			budget.Add(money.MustParse(w.unused)) != money.MustParse(w.capUSD) ||
			money.MustParse(w.unused).Cmp(money.MustParse("126.60")) >= 0 {
			t.Fatal(row)
		}
		checkUnlockPath(t, row.Barbell, w.account, money.Decimal{}, money.Decimal{})
		checkUnlockPath(t, row.WithVerticals, w.account, budget, count.Mul(money.MustParse("2.60")))
	}
}

func checkUnlockPath(t *testing.T, path UnlockPath, account string, budget, optionFees money.Decimal) {
	t.Helper()
	equity := money.MustParse(account)
	leg := money.MustParse(path.CryptoUSD)
	if path.ETFUSD != path.CryptoUSD || leg.Mul(money.Int(2)).Add(budget).Add(money.Int(50)) != equity ||
		path.OptionsFeesUSD != optionFees.String() {
		t.Fatal(path)
	}
	btc := money.MustParse(path.StrategyBTC)
	// Independently mark the net BTC and then the net cash from a flat exit.
	keep := money.MustParse("0.9975")
	mark := btc.Mul(money.Int(50000))
	fees := leg.Sub(mark.Mul(keep))
	total := fees.Add(optionFees)
	if money.MustParse(path.CustodyBTC).Sub(btc) != money.MustParse("0.000207247") ||
		mark != leg.Mul(keep) || mark.Cmp(money.Int(10)) < 0 || path.CryptoFeesUSD != fees.String() ||
		path.TotalFeesUSD != total.String() || money.MustParse(path.AccountDragBPS).Mul(equity) != total.Mul(money.Int(10000)) {
		t.Fatal(path)
	}
}

func TestUnlockSensitivityWholePackage(t *testing.T) {
	// A cap of $126.5985 must not round up to a $126.60 package.
	below := unlockRow(money.MustParse("843.99"))
	exact := unlockRow(money.Int(844))
	if below.ContractsPerLeg != 0 || below.UnusedCapUSD != "126.5985" ||
		exact.ContractsPerLeg != 1 || exact.UnusedCapUSD != "0" ||
		below.LiveOptionsUSD != "0.00" || exact.LiveOptionsUSD != "0.00" {
		t.Fatal(below, exact)
	}
}

func TestUnlockSensitivityGate(t *testing.T) {
	for _, tc := range []struct{ account, gate string }{
		{"500", "LOCKED_BELOW_2500_USD"}, {"1000", "LOCKED_BELOW_2500_USD"},
		{"2499.99", "LOCKED_BELOW_2500_USD"}, {"2500.00", "TIER3_LOCKED"},
		{"2500.01", "TIER3_LOCKED"}, {"5000", "TIER3_LOCKED"},
	} {
		row := unlockRow(money.MustParse(tc.account))
		if row.Gate != tc.gate || row.LiveOptionsUSD != "0.00" {
			t.Fatal(row)
		}
	}
}

func TestUnlockSensitivityCryptoMinimum(t *testing.T) {
	r := SimulateUnlockSensitivity()
	// Owner inventory alone marks above $10. It cannot rescue strategy dust.
	want := []UnlockProbe{
		{"9.99", "0", "0", "0", "BELOW_MINIMUM"},
		{"10.00", "0.0001995", "9.975", "0.025", "DUST"},
		{"10.02", "0.000199899", "9.99495", "0.02505", "DUST"},
		{"10.03", "0.0002000985", "10.004925", "0.0500873125", "MEETS_MINIMUM"},
	}
	if r.BTCMarkUSD != "50000.00" || r.MinimumUSD != "10.00" || r.MinimumBTC != "0.0002" ||
		!slices.Equal(r.Probes, want) {
		t.Fatal(r.Probes)
	}
	// Check equality at the exact net threshold before any display rounding.
	target := money.Int(10).Quo(money.MustParse("0.9975"))
	net, fees, status := unlockCrypto(target)
	if net != money.Int(10) || status != "MEETS_MINIMUM" || fees != target.Sub(money.MustParse("9.975")) {
		t.Fatal(net, fees, status)
	}
}
