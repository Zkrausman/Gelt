package execsim

import (
	"testing"

	"gelt/internal/money"
)

func cryptoFee875() FeeProfile {
	return FeeProfile{ID: "crypto-a", Asset: "crypto", UnitUSD: "100000", LotStep: "0.0001",
		MinimumUSD: "10", SpreadBPS: "4", MakerBPS: "10", TakerBPS: "25", ContractFeeUSD: "0"}
}

func TestTier3FeeAuditExactRoundTrips(t *testing.T) {
	crypto := cryptoFee875()
	etf := FeeProfile{ID: "fund", Asset: "etf", UnitUSD: "80", LotStep: "0.25", MinimumUSD: "1",
		SpreadBPS: "1", MakerBPS: "0", TakerBPS: "0", ContractFeeUSD: "0"}
	debit := FeeProfile{ID: "debit", Asset: "defined_risk", UnitUSD: "75", LotStep: "1", MinimumUSD: "0",
		SpreadBPS: "20", MakerBPS: "0", TakerBPS: "0", ContractsPerUnit: 2, ContractFeeUSD: "0.65"}
	profiles := []FeeProfile{crypto, etf, debit}
	r, err := AuditTier3Fees(true, true, profiles)
	if err != nil || len(r.Comparisons) != 3 || !r.Locked || !r.Synthetic || r.Floor != "0.000207247" ||
		r.AccountUSD != "500.00" || r.ReserveUSD != "50.00" || r.BreakerUSD != "425.00" {
		t.Fatal(r, err)
	}
	for i, c := range r.Comparisons {
		if c.Profile != profiles[i] || len(c.Rows) != 4 {
			t.Fatal(c)
		}
		for j, target := range []string{"100", "150", "200", "225"} {
			row := c.Rows[j]
			n, dust := money.MustParse(row.NotionalUSD), money.MustParse(row.DustUSD)
			lot := money.MustParse(c.Profile.UnitUSD).Mul(money.MustParse(c.Profile.LotStep))
			if row.TargetUSD != target || row.Status != "MODELED" || n.Add(dust) != money.MustParse(target) ||
				dust.Sign() < 0 || dust.Cmp(lot) >= 0 || row.Maker == nil || row.Taker == nil {
				t.Fatal(row)
			}
		}
	}
	// 22 lots, $5 unspent. Flat round-trip cost is 24 or 54 bps.
	// A gross gain also incurs the proportional fee on the exit.
	x := r.Comparisons[0].Rows[3]
	if x.Quantity != "0.0022" || x.NotionalUSD != "220" || x.DustUSD != "5" ||
		*x.Maker != (FeeRoundTrip{"0.44", "0.088", "0.528", "219.78", "24.024024024024"}) ||
		*x.Taker != (FeeRoundTrip{"1.1", "0.088", "1.188", "219.45", "54.135338345865"}) {
		t.Fatal(x, *x.Maker, *x.Taker)
	}
	y := r.Comparisons[1].Rows[0]
	if y.Quantity != "1.25" || *y.Maker != *y.Taker || y.Maker.FeesUSD != "0" || y.Maker.BreakevenBPS != "1.000000000000" {
		t.Fatal(y, *y.Maker)
	}
	// Three packages x two contracts x two sides x $0.65.
	z := r.Comparisons[2].Rows[3]
	if z.Quantity != "3" || *z.Maker != *z.Taker || *z.Maker != (FeeRoundTrip{"7.8", "0.45", "8.25", "225", "366.666666666667"}) {
		t.Fatal(z, *z.Maker)
	}
}

func TestTier3FeeAuditLotAndMinimum(t *testing.T) {
	for _, tc := range []struct{ price, step, minimum, target, qty, n, dust, status string }{
		{"10", "1", "10", "10", "1", "10", "0", "MODELED"},
		{"1", "0.000000000001", "10", "9.999999999999", "9.999999999999", "9.999999999999", "0", "BELOW_MINIMUM"},
		{"37", "0.03", "100", "100", "2.7", "99.9", "0.1", "BELOW_MINIMUM"},
		{"37", "0.03", "99.9", "100", "2.7", "99.9", "0.1", "MODELED"},
		{"101", "1", "10", "100", "0", "0", "100", "NO_WHOLE_LOT"},
		{"0.000000000001", "0.000000000001", "10", "225", "225000000000000", "225", "0", "MODELED"},
	} {
		p := cryptoFee875()
		p.UnitUSD, p.LotStep, p.MinimumUSD = tc.price, tc.step, tc.minimum
		f, err := p.terms()
		if err != nil {
			t.Fatal(tc, err)
		}
		row, err := f.row(money.MustParse(tc.target))
		if err != nil {
			t.Fatal(tc, err)
		}
		if row.Quantity != tc.qty || row.NotionalUSD != tc.n || row.DustUSD != tc.dust || row.Status != tc.status ||
			(row.Maker != nil) != (tc.status == "MODELED") || (row.Taker != nil) != (tc.status == "MODELED") {
			t.Fatal(tc, row)
		}
	}
}

func TestTier3FeeAuditRejectsInvalidSchedule(t *testing.T) {
	p := cryptoFee875()
	reject := func(locked, synthetic bool, profiles ...FeeProfile) {
		t.Helper()
		r, err := AuditTier3Fees(locked, synthetic, profiles)
		if err == nil || r.Schema != "" || r.Comparisons != nil {
			t.Fatal("accepted partial schedule", r)
		}
	}
	reject(false, true, p)
	reject(true, false, p)
	reject(true, true)
	reject(true, true, p, p)
	reject(true, true, make([]FeeProfile, 33)...)
	for _, change := range []func(*FeeProfile){
		func(p *FeeProfile) { p.ID = "x|y" },
		func(p *FeeProfile) { p.Asset = "unknown" },
		func(p *FeeProfile) { p.Asset = "etf"; p.MakerBPS = "0" },
		func(p *FeeProfile) { p.Asset = "etf"; p.TakerBPS = "0" },
		func(p *FeeProfile) { p.MinimumUSD = "9.99" },
		func(p *FeeProfile) { p.UnitUSD = "0" },
		func(p *FeeProfile) { p.LotStep = "0" },
		func(p *FeeProfile) { p.MakerBPS = "-1" },
		func(p *FeeProfile) { p.TakerBPS = "10000" },
		func(p *FeeProfile) { p.SpreadBPS = "10000" },
		func(p *FeeProfile) { p.MakerBPS = "0.0000000000001" },
		func(p *FeeProfile) { p.TakerBPS = "1e2" },
		func(p *FeeProfile) { p.UnitUSD = "1/3" },
		func(p *FeeProfile) { p.ContractFeeUSD = "1" },
		func(p *FeeProfile) { p.ContractsPerUnit = 1 },
		func(p *FeeProfile) { p.Asset = "defined_risk"; p.ContractsPerUnit = 2 },
		func(p *FeeProfile) { p.Asset = "defined_risk"; p.LotStep = "1" },
	} {
		bad := p
		bad.ID = "second"
		change(&bad)
		reject(true, true, p, bad)
	}
}
