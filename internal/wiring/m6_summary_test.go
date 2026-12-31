package wiring_test

import (
	"reflect"
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
	"gelt/internal/wiring"
)

func m6Series() []accounting.M6Snapshot {
	d := money.MustParse
	at := time.Date(2024, 6, 3, 12, 0, 0, 0, time.UTC)
	first := accounting.M6Snapshot{At: at, Tier3Locked: true, OwnerBTC: d("0.000207247"), TotalBTC: d("0.000207247"),
		SettledCash: d("500"), SpendableCash: d("500"), TotalEquity: d("500")}
	last := first
	last.At = at.Add(time.Hour)
	last.Fills = []accounting.AccountFill{{Fill: accounting.Fill{
		ID: "buy", Asset: "IEF", At: last.At, Side: "buy", Price: d("90"), Quantity: d("5"),
	}}}
	last.Positions = []accounting.StrategyPosition{{Asset: "IEF", Quantity: d("5"), Mark: d("74.95")}}
	last.ETFValue, last.SettledCash, last.SpendableCash = d("374.75"), d("50"), d("50")
	last.PendingDividendUSD, last.PendingSweepUSD, last.TotalEquity = d("0.21"), d("0.04"), d("425")
	return []accounting.M6Snapshot{first, last}
}

func TestSummarizeM6ReadOnly(t *testing.T) {
	d := money.MustParse
	book := m6Series()
	want := wiring.M6Summary{
		Report:      accounting.ConservationReport{Verified: 2, BreakerAt: []int{1}},
		SettledCash: d("50"), SpendableCash: d("50"), PendingDividendUSD: d("0.21"),
		PendingSweepUSD: d("0.04"), TotalEquity: d("425"),
	}
	for range 2 {
		got := wiring.SummarizeM6(book)
		if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(book, m6Series()) {
			t.Fatalf("got %+v, violation %+v, book %+v", got, got.Report.Violation, book)
		}
	}
}

func TestSummarizeM6WithholdsInvalidBalances(t *testing.T) {
	d := money.MustParse
	if got := wiring.SummarizeM6(nil); got.Report.Violation == nil || got.Report.Violation.Code != accounting.InvalidSnapshot {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		code   accounting.ViolationCode
		change func(*accounting.M6Snapshot)
	}{
		{accounting.UnlockedTier, func(s *accounting.M6Snapshot) { s.Tier3Locked = false }},
		{accounting.SpendableCashDrift, func(s *accounting.M6Snapshot) { s.SpendableCash = d("50.25") }},
		{accounting.EquityDrift, func(s *accounting.M6Snapshot) { s.TotalEquity = d("424.75") }},
		{accounting.ReserveBreach, func(s *accounting.M6Snapshot) { s.Fills[0].Fee = d("0.01") }},
		{accounting.OwnerLeak, func(s *accounting.M6Snapshot) { s.TotalBTC = d("0.000207246") }},
		{accounting.NegativeSweep, func(s *accounting.M6Snapshot) { s.PendingSweepUSD = d("-0.01") }},
	} {
		book := m6Series()
		tc.change(&book[1])
		got := wiring.SummarizeM6(book)
		v := got.Report.Violation
		if v == nil || v.Code != tc.code || v.Snapshot != 1 || got.Report.Verified != 1 ||
			!reflect.DeepEqual(got, wiring.M6Summary{Report: got.Report}) || len(got.Report.BreakerAt) != 0 {
			t.Fatalf("want %s with no balances, got %+v violation %+v", tc.code, got, v)
		}
	}
}
