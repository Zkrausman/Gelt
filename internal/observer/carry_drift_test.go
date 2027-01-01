package observer

import (
	"reflect"
	"slices"
	"testing"
)

func carrySample() CarryFixture {
	return CarryFixture{
		Synthetic: true, Locked: true, AsOf: "2027-02-02T18:00:00Z",
		Opening: "50.00", Spendable: "1.03", Spends: []CarrySpend{},
		Claims: []CarryClaim{
			{ID: "s1", Kind: "SWEEP", Status: "posted", EarnedAt: "2027-01-30T23:00:00Z", PostedAt: "2027-02-01T09:00:00Z", Expected: "0.03", Realized: "0.03"},
			{ID: "s2", Kind: "SWEEP", Status: "pending", EarnedAt: "2027-01-31T23:00:00Z", Expected: "0.02", Realized: "0.02"},
			{ID: "s3", Kind: "SWEEP", Status: "pending", EarnedAt: "2027-02-01T23:00:00Z", Expected: "0.04", Realized: "0.04"},
			{ID: "d1", Kind: "BIL", Status: "posted", EarnedAt: "2027-01-31T14:00:00Z", PostedAt: "2027-02-02T12:00:00Z", Expected: "1", Realized: "1"},
			{ID: "d2", Kind: "SGOV", Status: "pending", EarnedAt: "2027-02-02T14:00:00Z", Expected: "0.1"},
		},
	}
}

func carryResult(t *testing.T, f CarryFixture) CarryReport {
	t.Helper()
	r, err := AuditCarryDrift(f)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func rejectCarry(t *testing.T, f CarryFixture) {
	t.Helper()
	r, err := AuditCarryDrift(f)
	if err == nil || !reflect.DeepEqual(r, CarryReport{}) {
		t.Fatal("expected no receipt", r, err)
	}
}

func TestCarryExactTotals(t *testing.T) {
	f := carrySample()
	r := carryResult(t, f)
	if r.Breach || !r.Locked || !r.Synthetic || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Settled != "51.03" || r.Reserve != "50" || r.Spendable != "1.03" ||
		r.DividendPosted != "1" || r.DividendPending != "0.1" || r.Withholding != "0" ||
		r.SweepPosted != "0.03" || r.SweepPending != "0.06" || len(r.Daily) != 3 || len(r.Monthly) != 2 ||
		r.Monthly[0].Period != "2027-01" || r.Monthly[0].Realized != "0.05" || r.Monthly[1].Expected != "0.04" {
		t.Fatal(r)
	}
	for _, row := range r.Daily {
		if row.Shortfall || row.BPS == nil || row.BPS.String() != "0.000000000000" || row.Absolute != "0" {
			t.Fatal(row)
		}
	}
	slices.Reverse(f.Claims)
	if !reflect.DeepEqual(carryResult(t, f), r) {
		t.Fatal("claim order changed receipt")
	}
}

func TestCarryShortfallAndWithholding(t *testing.T) {
	f := carrySample()
	f.Claims[1].Realized = "0.015"
	r := carryResult(t, f)
	if !r.Breach || !r.Daily[1].Shortfall || r.Daily[1].BPS.String() != "-2500.000000000000" ||
		r.Monthly[0].BPS.String() != "-1000.000000000000" || r.Monthly[0].Absolute != "0.005" ||
		r.Monthly[0].Realized != "0.045" || r.SweepPending != "0.055" || r.Spendable != "1.03" {
		t.Fatal(r)
	}

	// A better day can offset the monthly gap but never erase a daily miss.
	f.Claims[0].Expected = "0.025"
	r = carryResult(t, f)
	if !r.Breach || r.Monthly[0].Absolute != "0" || r.Monthly[0].Shortfall || r.Daily[0].Shortfall {
		t.Fatal(r)
	}

	f = carrySample()
	f.Claims[3].Realized = "0.85"
	f.Spendable = "0.88"
	r = carryResult(t, f)
	if !r.Breach || r.Withholding != "0.15" || r.DividendPosted != "0.85" || r.DividendPending != "0.1" || r.Settled != "50.88" {
		t.Fatal(r)
	}
}

func TestCarryExactBeforeDisplay(t *testing.T) {
	f := carrySample()
	f.Claims[1].Expected = "100"
	f.Claims[1].Realized = "99.999999999999999999"
	f.Claims[2].Expected = "0"
	r := carryResult(t, f)
	if !r.Breach || !r.Daily[1].Shortfall || r.Daily[1].Absolute != "0.000000000000000001" ||
		r.Daily[2].BPS != nil || r.Monthly[1].BPS != nil || r.Monthly[1].Absolute != "0.04" {
		t.Fatal(r)
	}
}

func TestCarrySettlementPrefixAndAttribution(t *testing.T) {
	f := carrySample()
	f.Spends = []CarrySpend{{At: "2027-02-02T11:59:59.999999999Z", USD: "0.030000000000000001"}}
	f.Spendable = "0.999999999999999999"
	rejectCarry(t, f) // Closing balance reconciles, but free cash at spend is only 0.03.
	f.Spends[0].At = f.Claims[3].PostedAt
	carryResult(t, f)
	f.Spends[0].ClaimID = "d1"
	carryResult(t, f)

	f.Opening = "150"
	f.Spendable = "100.999999999999999999"
	for _, id := range []string{"d2", "s2", "unknown", "s1"} {
		f.Spends[0].ClaimID = id
		rejectCarry(t, f)
	}
	f.Spends[0].ClaimID = "d1"
	f.Spends[0].At = "2027-02-02T11:59:59.999999999Z"
	rejectCarry(t, f) // Plenty of unrelated cash, but that claim has not posted.
	f.Spends = []CarrySpend{{At: f.Claims[3].PostedAt, USD: "0.6", ClaimID: "d1"}, {At: f.AsOf, USD: "0.4", ClaimID: "d1"}}
	f.Spendable = "100.03"
	carryResult(t, f)
	f.Spends[1].USD = "0.41"
	f.Spendable = "100.02"
	rejectCarry(t, f)
}

func TestCarryLaterCreditCannotCoverReusedClaim(t *testing.T) {
	f := carrySample()
	f.Spends = []CarrySpend{
		{At: f.Claims[0].PostedAt, USD: "0.03"},
		{At: f.AsOf, USD: "0.03", ClaimID: "s1"},
	}
	f.Spendable = "0.97"
	rejectCarry(t, f) // The first spend needed all of s1 before d1 arrived.
	f.Spends[1].ClaimID = "d1"
	carryResult(t, f)
	f.Spends[1].ClaimID = "s1"
	f.Spends[0].At = f.Claims[3].PostedAt
	carryResult(t, f) // d1 can now fund the unassigned spend.
}

func TestCarryInvalidInputs(t *testing.T) {
	for name, mutate := range map[string]func(*CarryFixture){
		"unlock":                   func(f *CarryFixture) { f.Locked = false },
		"real":                     func(f *CarryFixture) { f.Synthetic = false },
		"missing asof":             func(f *CarryFixture) { f.AsOf = "" },
		"no claims":                func(f *CarryFixture) { f.Claims = nil },
		"missing spends":           func(f *CarryFixture) { f.Spends = nil },
		"negative opening":         func(f *CarryFixture) { f.Opening = "-1" },
		"reserve already breached": func(f *CarryFixture) { f.Opening = "49.99"; f.Spendable = "1.02" },
		"negative free":            func(f *CarryFixture) { f.Spendable = "-0.01" },
		"dividend counted":         func(f *CarryFixture) { f.Spendable = "1.13" },
		"sweep counted":            func(f *CarryFixture) { f.Spendable = "1.09" },
		"duplicate across kinds":   func(f *CarryFixture) { f.Claims[4].ID = "s1" },
		"duplicate day":            func(f *CarryFixture) { f.Claims[1].EarnedAt = "2027-01-30T12:00:00Z" },
		"bad id":                   func(f *CarryFixture) { f.Claims[4].ID = "d1 " },
		"negative pending":         func(f *CarryFixture) { f.Claims[4].Expected = "-0.1" },
		"negative sweep":           func(f *CarryFixture) { f.Claims[1].Realized = "-0.01" },
		"overpaid dividend":        func(f *CarryFixture) { f.Claims[3].Expected = "0.99" },
		"missing realized":         func(f *CarryFixture) { f.Claims[1].Realized = "" },
		"pending credit":           func(f *CarryFixture) { f.Claims[4].Realized = "0" },
		"bad kind":                 func(f *CarryFixture) { f.Claims[4].Kind = "BTC" },
		"missing status":           func(f *CarryFixture) { f.Claims[4].Status = "" },
		"missing earned":           func(f *CarryFixture) { f.Claims[4].EarnedAt = "" },
		"missing posted":           func(f *CarryFixture) { f.Claims[3].PostedAt = "" },
		"before earned":            func(f *CarryFixture) { f.Claims[3].PostedAt = "2027-01-30T09:00:00Z" },
		"future posting":           func(f *CarryFixture) { f.Claims[3].PostedAt = "2027-02-02T18:00:00.000000001Z" },
		"pending posting":          func(f *CarryFixture) { f.Claims[4].PostedAt = f.AsOf },
		"future accrual":           func(f *CarryFixture) { f.Claims[4].EarnedAt = "2027-02-03T00:00:00Z" },
		"excess precision":         func(f *CarryFixture) { f.Claims[3].PostedAt = "2027-02-02T12:00:00.0000000001Z" },
		"naive":                    func(f *CarryFixture) { f.AsOf = "2027-02-02T18:00:00" },
		"zero spend":               func(f *CarryFixture) { f.Spends = []CarrySpend{{At: f.AsOf, USD: "0"}} },
		"missing spend time":       func(f *CarryFixture) { f.Spends = []CarrySpend{{USD: "1"}}; f.Spendable = "0.03" },
		"reverse spends": func(f *CarryFixture) {
			f.Spends = []CarrySpend{{At: f.AsOf, USD: "0.5"}, {At: f.Claims[3].PostedAt, USD: "0.5"}}
			f.Spendable = "0.03"
		},
	} {
		t.Run(name, func(t *testing.T) { f := carrySample(); mutate(&f); rejectCarry(t, f) })
	}
}
