package accounting

import (
	"testing"

	"gelt/internal/money"
)

const (
	feeFillTime = "2024-04-02T12:00:00Z"
	feePostTime = "2024-04-02T12:00:01Z"
)

func lateFeeBook() LateCryptoFeeFixture {
	expected := money.MustParse("0.25")
	return LateCryptoFeeFixture{
		Synthetic: true, Tier3Locked: true, AsOf: feePostTime,
		SettledCash: money.Int(150), TotalBTC: money.MustParse("0.001207247"), Tolerance: money.MustParse("0.01"),
		Fills:  []CryptoFeeFill{{FillID: "f", Symbol: "BTC/USD", FilledAt: feeFillTime, Expected: &expected, WorstCase: money.MustParse("0.40")}},
		Debits: []CryptoFeeDebit{{EventID: "e", FillID: "f", PostedAt: feePostTime, Fee: expected}},
	}
}

func TestLateCryptoFeeReconciliation(t *testing.T) {
	for _, tc := range []struct{ fee, state, pending, free string }{
		{"0.25", "MATCHED", "0", "99.75"},
		{"0.24", "MATCHED", "0", "99.76"},
		{"0.26", "MATCHED", "0", "99.74"},
		{"0.239999999999999999", "MISMATCH", "0.4", "99.360000000000000001"},
		{"0.260000000000000001", "MISMATCH", "0.4", "99.339999999999999999"},
		{"0.75", "MISMATCH", "0.4", "98.85"},
		{"0", "MISMATCH", "0.4", "99.6"},
	} {
		f := lateFeeBook()
		f.Debits[0].Fee = money.MustParse(tc.fee)
		f.Debits = append(f.Debits, f.Debits[0])
		r, err := AuditLateCryptoFees(f)
		status := "CLEAR"
		if tc.state != "MATCHED" {
			status = "HOLD"
		}
		if err != nil || r.Status != status || len(r.Fills) != 1 || r.Fills[0].State != tc.state || !r.Fills[0].Late ||
			r.StrategyBTC.String() != "0.001" || r.OwnerBTC.String() != "0.000207247" ||
			r.Posted.String() != tc.fee || r.Pending.String() != tc.pending || r.Spendable.String() != tc.free {
			t.Fatal(tc, r, err)
		}
	}
}

func TestLateCryptoFeeAsOf(t *testing.T) {
	f := lateFeeBook()
	second := f.Fills[0]
	second.FillID, second.Symbol = "g", "ETH/USD"
	f.Fills = append(f.Fills, second)
	f.Debits = append(f.Debits, CryptoFeeDebit{EventID: "d", FillID: "g", PostedAt: feeFillTime, Fee: money.MustParse("0.25")})
	f.AsOf = "2024-04-02T12:00:00.999999999Z"
	r, err := AuditLateCryptoFees(f)
	if err != nil || r.Status != "HOLD" || r.Spendable.String() != "99.35" || r.Pending.String() != "0.4" ||
		len(r.Fills) != 2 || r.Fills[0].State != "PENDING" || r.Fills[0].EventID != "" || !r.Fills[0].Posted.IsZero() ||
		r.Fills[1].State != "MATCHED" || r.Fills[1].Late {
		t.Fatal(r, err)
	}
	f.AsOf = feePostTime
	r, err = AuditLateCryptoFees(f)
	if err != nil || r.Status != "CLEAR" || r.Spendable.String() != "99.5" || !r.Pending.IsZero() || !r.Fills[0].Late {
		t.Fatal(r, err)
	}
	f.Debits = nil
	r, err = AuditLateCryptoFees(f)
	if err != nil || r.Status != "HOLD" || r.Spendable.String() != "99.2" || r.Pending.String() != "0.8" {
		t.Fatal(r, err)
	}
}

func TestLateCryptoFeeUnconfirmedAndReserve(t *testing.T) {
	f := lateFeeBook()
	f.Fills[0].Expected = nil
	f.Fills[0].FeeStatus = "unknown"
	f.TotalBTC = money.MustParse(OwnerBTCFloor)
	f.SettledCash = money.MustParse("50.25")
	r, err := AuditLateCryptoFees(f)
	if err != nil || r.Status != "HOLD" || r.Fills[0].State != "UNKNOWN" || !r.Spendable.IsZero() ||
		r.Pending.String() != "0.4" || !r.StrategyBTC.IsZero() || r.OwnerBTC != f.TotalBTC {
		t.Fatal(r, err)
	}
	f.Fills = lateFeeBook().Fills
	r, err = AuditLateCryptoFees(f)
	if err != nil || r.Status != "CLEAR" || !r.Spendable.IsZero() {
		t.Fatal(r, err)
	}
	f.SettledCash = money.MustParse("50.249999999")
	r, err = AuditLateCryptoFees(f)
	if err != nil || r.Status != "HOLD" || !r.Spendable.IsZero() || r.OwnerBTC != f.TotalBTC {
		t.Fatal(r, err)
	}
}

func TestLateCryptoFeeInvalidIsAtomic(t *testing.T) {
	for _, change := range []func(*LateCryptoFeeFixture){
		func(f *LateCryptoFeeFixture) { f.Tier3Locked = false },
		func(f *LateCryptoFeeFixture) { f.Synthetic = false },
		func(f *LateCryptoFeeFixture) { f.TotalBTC = money.MustParse("0.000207246") },
		func(f *LateCryptoFeeFixture) { f.Fills[0].Symbol = "BTC" },
		func(f *LateCryptoFeeFixture) { f.Fills = append(f.Fills, f.Fills[0]) },
		func(f *LateCryptoFeeFixture) { f.Fills[0].Expected = nil },
		func(f *LateCryptoFeeFixture) { f.Fills[0].WorstCase = money.MustParse("0.259") },
		func(f *LateCryptoFeeFixture) { f.Fills[0].FeeStatus = "pending" },
		func(f *LateCryptoFeeFixture) { f.Debits[0].Fee = money.Int(-1) },
		func(f *LateCryptoFeeFixture) { f.Debits[0].FillID = "missing" },
		func(f *LateCryptoFeeFixture) { f.Debits[0].PostedAt = "2024-04-02T11:59:59Z" },
		func(f *LateCryptoFeeFixture) { f.Debits[0].PostedAt = "2024-04-02T12:00:01.0000000001Z" },
		func(f *LateCryptoFeeFixture) { f.Debits = append(f.Debits, f.Debits[0]); f.Debits[1].EventID = "other" },
		func(f *LateCryptoFeeFixture) {
			f.Debits = append(f.Debits, f.Debits[0])
			f.Debits[1].Fee = money.Int(1)
		},
		func(f *LateCryptoFeeFixture) {
			f.Fills = append(f.Fills, f.Fills[0])
			f.Fills[1].FillID = "g"
			f.Debits = append(f.Debits, f.Debits[0])
			f.Debits[1].FillID = "g"
		},
		func(f *LateCryptoFeeFixture) {
			f.Fills[0].WorstCase = money.MustParse("1e308")
			f.Fills = append(f.Fills, f.Fills[0])
			f.Fills[1].FillID = "g"
			f.Debits = nil
		},
	} {
		f := lateFeeBook()
		change(&f)
		if r, err := AuditLateCryptoFees(f); err != ErrLateFeeHold || r.Status != "" || r.Fills != nil || !r.Spendable.IsZero() || !r.Posted.IsZero() {
			t.Fatal(f, r, err)
		}
	}
}

func TestLateCryptoFeeZeroNeedsConfirmation(t *testing.T) {
	f := lateFeeBook()
	f.Debits[0].Fee = money.Decimal{}
	f.Tolerance = money.MustParse("0.25")
	f.Fills[0].WorstCase = money.MustParse("0.5")
	r, err := AuditLateCryptoFees(f)
	if err != nil || r.Status != "HOLD" || r.Fills[0].State != "MISMATCH" {
		t.Fatal(r, err)
	}
	f.Fills[0].Expected = new(money.Decimal)
	r, err = AuditLateCryptoFees(f)
	if err != nil || r.Status != "CLEAR" || r.Spendable.String() != "100" {
		t.Fatal(r, err)
	}
	f.Debits = nil
	r, err = AuditLateCryptoFees(f)
	if err != nil || r.Status != "HOLD" || r.Pending.String() != "0.5" {
		t.Fatal(r, err)
	}
}
