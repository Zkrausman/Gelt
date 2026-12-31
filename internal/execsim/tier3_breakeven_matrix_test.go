package execsim

import (
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
)

func matrixFixture902() BreakevenFixture {
	return BreakevenFixture{
		Synthetic: true, Tier3Locked: true, ShadowOnly: true, OptionsLiveUnlockUSD: "2500.00",
		Profiles: []BreakevenProfile{
			{"fund", "alpaca_etf", "225", "2", "0", "0", "0", "0"},
			{"crypto", "alpaca_crypto", "225", "4", "1", "10", "25", "0"},
			{"advanced-a", "coinbase_advanced", "225", "4", "1", "5", "30", "0"},
			{"advanced-b", "coinbase_advanced", "225", "4", "1", "2", "8", "0"},
			{"vertical", "debit_vertical", "105", "20", "10", "0", "0", "0.65"},
		},
	}
}

func TestTier3BreakevenMatrix(t *testing.T) {
	f := matrixFixture902()
	r, err := Tier3BreakevenMatrix(f)
	if err != nil || len(r.Rows) != 5 || !r.Tier3Locked || !r.ShadowOnly || !r.Synthetic ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Status != "NOT_QUALIFIED" || !reflect.DeepEqual(f, matrixFixture902()) {
		t.Fatal(r, err)
	}
	slices.Reverse(f.Profiles)
	if again, err := Tier3BreakevenMatrix(f); err != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("profile order changed the comparison", again, err)
	}
	a, b, crypto, etf, vertical := r.Rows[0], r.Rows[1], r.Rows[2], r.Rows[3], r.Rows[4]
	if a.Profile.ID != "advanced-a" || b.Profile.ID != "advanced-b" ||
		a.Maker.GrossEdgeBPS != "8.004002001001" || a.Taker.GrossEdgeBPS != "64.192577733200" ||
		b.Maker.GrossEdgeBPS != "2.000400080016" || b.Taker.GrossEdgeBPS != "20.016012810248" {
		t.Fatal(a, b)
	}
	if crypto.AccountUSD != "500.00" ||
		crypto.Maker != (BreakevenPath{"0.45", "-0.045", "0.405", "224.775", "20.000000000000", "-2.000000000000", "18.018018018018", "8.108108108108"}) ||
		crypto.Taker != (BreakevenPath{"1.125", "0.09", "1.215", "224.4375", "50.000000000000", "4.000000000000", "54.135338345865", "24.360902255639"}) {
		t.Fatal(crypto)
	}
	if etf.Maker.FeesUSD != "0" || etf.Maker.GrossEdgeBPS != "-2.000000000000" ||
		etf.Taker.FeesUSD != "0" || etf.Taker.GrossEdgeBPS != "2.000000000000" {
		t.Fatal(etf)
	}
	// Two contracts per side, two sides. Divide by the package debit for
	// trade bps and the full reference account for account bps.
	if vertical.AccountUSD != "2500.00" || vertical.Maker.FeesUSD != "2.6" ||
		vertical.Maker.SpreadUSD != "0" || vertical.Maker.AccountEdgeBPS != "10.400000000000" ||
		vertical.Taker != (BreakevenPath{"2.6", "0.21", "2.81", "105", "247.619047619048", "20.000000000000", "267.619047619048", "11.240000000000"}) {
		t.Fatal(vertical)
	}
}

func TestTier3BreakevenMatrixCashFlows(t *testing.T) {
	f := matrixFixture902()
	p := &f.Profiles[1]
	p.NotionalUSD, p.MakerBPS, p.TakerBPS = "150.000000000001", "0.000000000001", "25.000000000001"
	p.MakerOffsetBPS = "3.999999999999"
	r, err := Tier3BreakevenMatrix(f)
	if err != nil {
		t.Fatal(err)
	}
	// Independently price entry and exit at symmetric touches. The exact
	// implied gross move must balance cash, including the fee on exit gains.
	d := money.MustParse
	for _, row := range r.Rows {
		p := row.Profile
		n, fixed := d(p.NotionalUSD), d(p.ContractFeeUSD).Mul(money.Int(2))
		for _, maker := range []bool{true, false} {
			path, fee, offset := row.Taker, d(p.TakerBPS), d(p.SpreadBPS)
			if maker {
				path, fee, offset = row.Maker, d(p.MakerBPS), d(p.MakerOffsetBPS)
			}
			diff := n.Mul(offset.Sub(d(p.SpreadBPS).Quo(money.Int(2)))).Quo(scale)
			entry := n.Add(diff).Mul(unit.Add(fee.Quo(scale))).Add(fixed)
			gain := n.Mul(d(path.CostUSD)).Quo(d(path.NetBasisUSD))
			exit := n.Sub(diff).Add(gain).Mul(unit.Sub(fee.Quo(scale))).Sub(fixed)
			if entry != exit || gain.Mul(scale).Quo(n).Fixed(12) != path.GrossEdgeBPS ||
				gain.Mul(scale).Quo(d(row.AccountUSD)).Fixed(12) != path.AccountEdgeBPS {
				t.Fatal(p.ID, maker, entry, exit, path)
			}
		}
	}
}

func TestTier3BreakevenMatrixRefusals(t *testing.T) {
	for _, change := range []func(*BreakevenFixture){
		func(f *BreakevenFixture) { f.Tier3Locked = false },
		func(f *BreakevenFixture) { f.Synthetic = false },
		func(f *BreakevenFixture) { f.ShadowOnly = false },
		func(f *BreakevenFixture) { f.OptionsLiveUnlockUSD = "2500" },
		func(f *BreakevenFixture) { f.Profiles = f.Profiles[1:] },
		func(f *BreakevenFixture) { f.Profiles = slices.Delete(f.Profiles, 3, 4) }, // only one Coinbase tier
		func(f *BreakevenFixture) { f.Profiles[3].Market = "alpaca_crypto" },       // five rows, still one tier
		func(f *BreakevenFixture) { f.Profiles[0].Market = "alpaca_crypto" },       // no ETF
		func(f *BreakevenFixture) { f.Profiles = make([]BreakevenProfile, 33) },
		func(f *BreakevenFixture) { f.Profiles[4].ID = f.Profiles[0].ID },
		func(f *BreakevenFixture) { f.Profiles[0].ID = "bad id" },
		func(f *BreakevenFixture) { f.Profiles[3].Market = "unknown" },
		func(f *BreakevenFixture) { f.Profiles[0].MakerBPS = "1" },
		func(f *BreakevenFixture) { f.Profiles[0].NotionalUSD = "99.999999999999" },
		func(f *BreakevenFixture) { f.Profiles[1].NotionalUSD = "225.000000000001" },
		func(f *BreakevenFixture) { f.Profiles[2].NotionalUSD = "149.999999999999" },
		func(f *BreakevenFixture) { f.Profiles[2].ContractFeeUSD = "0.01" },
		func(f *BreakevenFixture) { f.Profiles[3].MakerOffsetBPS = "4" },
		func(f *BreakevenFixture) { f.Profiles[1].SpreadBPS = "10000" },
		func(f *BreakevenFixture) { f.Profiles[1].TakerBPS = "10000" },
		func(f *BreakevenFixture) { f.Profiles[1].MakerBPS = "-1" },
		func(f *BreakevenFixture) { f.Profiles[1].TakerBPS = "1e1" },
		func(f *BreakevenFixture) { f.Profiles[4].ContractFeeUSD = "0.0000000000001" },
		func(f *BreakevenFixture) { f.Profiles[4].NotionalUSD = "0" },
		func(f *BreakevenFixture) { f.Profiles[4].NotionalUSD = "2500.000000000001" },
		func(f *BreakevenFixture) { f.Profiles[4].TakerBPS = "1" },
	} {
		f := matrixFixture902()
		change(&f)
		if r, err := Tier3BreakevenMatrix(f); err == nil || r.Schema != "" || r.Rows != nil {
			t.Fatal(f, r, err)
		}
	}
}
