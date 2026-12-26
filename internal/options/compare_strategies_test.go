package options

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"gelt/internal/money"
)

func comparisonTape(t *testing.T) []Snapshot {
	t.Helper()
	return []Snapshot{
		creditDay(t, "2025-02-06", callShort, callWing, "1", "1.0500000000000001", "0.6", "0.7"),
		creditDay(t, "2025-02-07", callShort, callWing, "0.8", "0.85", "0.6", "0.7"),
	}
}

func compareSPY(terms ContractTerms, tape []Snapshot, cash, fee string, closeDTE, cooldown int) (StrategyComparison, error) {
	return terms.CompareStrategies(tape, map[string]money.Decimal{"SPY": money.Int(100)}, []string{"SPY"},
		money.MustParse(cash), money.MustParse(fee), closeDTE, cooldown)
}

func TestCompareStrategiesNaturalStress(t *testing.T) {
	d := money.MustParse
	tape := comparisonTape(t)
	terms := creditTerms(t, callShort, callWing)
	got, err := compareSPY(terms, tape, "250", "0.65", 2, 1)
	if err != nil || got.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" || len(got.FeeStress) != 3 ||
		got.InitialCash != d("250") || got.Spots["SPY"] != d("100") || len(got.Observations) != len(tape) {
		t.Fatal(got, err)
	}
	for i, obs := range got.Observations {
		if obs.Snapshot != tape[i].Name || obs.At != tape[i].At {
			t.Fatal(obs)
		}
	}
	// Pay 45.00000000000001 and recover 10 for debit. Collect 30
	// and pay 25 for credit. Each round trip incurs four leg fees.
	for i, want := range []struct{ fee, fees, debit, credit string }{
		{"0.65", "2.6", "-37.60000000000001", "2.4"},
		{"1.3", "5.2", "-40.20000000000001", "-0.2"},
		{"1.95", "7.8", "-42.80000000000001", "-2.8"},
	} {
		r := got.FeeStress[i]
		if r.Multiplier != i+1 || r.Fee != d(want.fee) || r.Credit == nil ||
			r.Debit.Cycles["SPY"] != 1 || r.Credit.Cycles["SPY"] != 1 ||
			r.Debit.Fees != d(want.fees) || r.Credit.Fees != d(want.fees) ||
			r.Debit.PeakCommitted != d("45.00000000000001").Add(d(want.fees)) ||
			r.Credit.PeakCommitted != d("100").Add(d(want.fees)) ||
			r.Debit.Realized != d(want.debit) || r.Credit.Realized != d(want.credit) ||
			r.Debit.FinalEquity != d("250").Add(d(want.debit)) || r.Credit.FinalEquity != d("250").Add(d(want.credit)) {
			t.Fatal(i, r, r.Credit)
		}
	}
	unverified, err := compareSPY(ContractTerms{}, tape, "250", "0.65", 2, 1)
	if err != nil || unverified.ContractTermsStatus != "UNVERIFIED_CONTRACT_TERMS" || len(unverified.FeeStress) != 3 {
		t.Fatal(unverified, err)
	}
	for i, row := range unverified.FeeStress {
		if row.Credit != nil || !reflect.DeepEqual(row.Debit, got.FeeStress[i].Debit) {
			t.Fatal(row)
		}
	}
}

func TestCompareStrategiesFundingAndCooldown(t *testing.T) {
	terms := creditTerms(t, callShort, callWing)
	for _, tc := range []struct {
		cash          string
		debit, credit [3]int
	}{
		{"102.6", [3]int{1, 1, 1}, [3]int{1, 0, 0}},
		{"47.60000000000001", [3]int{1, 0, 0}, [3]int{}},
		{"47.6", [3]int{}, [3]int{}},
	} {
		got, err := compareSPY(terms, comparisonTape(t), tc.cash, "0.65", 2, 1)
		if err != nil || len(got.FeeStress) != 3 {
			t.Fatal(got, err)
		}
		for i, r := range got.FeeStress {
			if r.Credit == nil || r.Debit.Cycles["SPY"] != tc.debit[i] || r.Credit.Cycles["SPY"] != tc.credit[i] ||
				r.Credit.Fees.IsZero() != (tc.credit[i] == 0) || r.Debit.Fees.IsZero() != (tc.debit[i] == 0) {
				t.Fatal(tc, r)
			}
		}
	}
	// Monday through Friday. Close Tuesday, skip Wednesday, re-enter
	// Thursday with a new expiry, then liquidate on the final observation.
	var tape []Snapshot
	for i, expiry := range []string{"250221", "250221", "250228", "250228", "250228"} {
		tape = append(tape, creditDay(t, fmt.Sprintf("2025-02-%02d", 3+i), "SPY"+expiry+"C00100000",
			"SPY"+expiry+"C00101000", "1", "1.05", "0.6", "0.7"))
	}
	terms = creditTerms(t, callShort, callWing, "SPY250228C00100000", "SPY250228C00101000")
	for _, cooldown := range []int{1, 2} {
		got, err := compareSPY(terms, tape, "250", "0.65", 17, cooldown)
		if err != nil || len(got.FeeStress) != 3 || got.CooldownSessions != cooldown {
			t.Fatal(got, err)
		}
		for _, r := range got.FeeStress {
			if r.Credit == nil || r.Debit.Cycles["SPY"] != 3-cooldown || r.Credit.Cycles["SPY"] != 3-cooldown {
				t.Fatal(cooldown, r)
			}
		}
	}
}

func TestCompareStrategiesRefusesPartialResults(t *testing.T) {
	tape := comparisonTape(t)
	terms := creditTerms(t, callShort, callWing)
	for _, tc := range []struct {
		cash, fee          string
		closeDTE, cooldown int
	}{
		{"250.00000000000001", "0.65", 2, 1}, {"250", "0.65", 1, 1}, {"250", "0.65", 45, 1},
		{"250", "0.65", 2, 0}, {"250", "21", 2, 1}, // first two runs fit, third cannot
	} {
		got, err := compareSPY(terms, tape, tc.cash, tc.fee, tc.closeDTE, tc.cooldown)
		if err == nil || !reflect.DeepEqual(got, StrategyComparison{}) {
			t.Fatal(tc, got, err)
		}
	}
	for _, bad := range [][]Snapshot{
		{tape[1], tape[0]}, {tape[0], tape[0]},
		{tape[1], creditDay(t, "2025-02-10", callShort, callWing, "1", "1.05", "0.6", "0.7")},
		{tape[1], creditDay(t, "2025-02-08", callShort, callWing, "1", "1.05", "0.6", "0.7")},
		{tape[0], creditDay(t, "2025-02-07", callShort, callWing, "1.55", "1.70", "0.6", "0.7")},
	} {
		got, err := compareSPY(terms, bad, "250", "0.65", 2, 1)
		if err == nil || !reflect.DeepEqual(got, StrategyComparison{}) {
			t.Fatal(got, err)
		}
	}
	for _, invalid := range []ContractTerms{creditTerms(t, callShort), creditTerms(t)} {
		if _, err := compareSPY(invalid, tape, "250", "0.65", 2, 1); err == nil {
			t.Fatal("accepted incomplete attestation")
		}
	}
}

func TestCompareStrategiesThreeRoots(t *testing.T) {
	var tape []Snapshot
	var symbols []string
	roots := []string{"IBIT", "QQQ", "SPY"}
	spots := map[string]money.Decimal{}
	var quotes []chainQuote
	for _, root := range roots {
		spots[root] = money.Int(100)
		a, b := root+"250221C00100000", root+"250221C00101000"
		symbols = append(symbols, a, b)
		quotes = append(quotes, chainQuote{a, "1", "1.05", ""}, chainQuote{b, "0.6", "0.7", ""})
	}
	for _, day := range []string{"2025-02-06", "2025-02-07"} {
		tape = append(tape, observed(t, day, 19, slices.Clone(quotes)...))
	}
	slices.Reverse(roots)
	got, err := creditTerms(t, symbols...).CompareStrategies(tape, spots, roots, money.Int(250), money.Decimal{}, 2, 1)
	if err != nil || len(got.FeeStress) != 3 || roots[0] != "SPY" {
		t.Fatal(got, err)
	}
	for _, r := range got.FeeStress {
		if r.Credit == nil || !reflect.DeepEqual(r.Credit.Cycles, map[string]int{"IBIT": 1, "QQQ": 1, "SPY": 0}) ||
			!reflect.DeepEqual(r.Debit.Cycles, map[string]int{"IBIT": 1, "QQQ": 1, "SPY": 1}) ||
			r.Credit.PeakCommitted != money.Int(200) || r.Debit.PeakCommitted != money.Int(135) {
			t.Fatal(r)
		}
	}
}
