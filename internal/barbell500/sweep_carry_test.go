package barbell500

import (
	"testing"
	"time"

	"gelt/internal/money"
)

func TestSweepEffectiveYear(t *testing.T) {
	// $450 is the pair of idle books. No reserve dollars earn yield.
	for i, want := range []string{"450", "459", "465.75", "469.125"} {
		rates, err := sweepRates(sweepTerms[i].factor)
		if err != nil {
			t.Fatal(err)
		}
		var ledger sweepLedger
		for j, rate := range rates {
			if err := ledger.accrue(bearStart+int64(j)*day, money.Int(450), rate); err != nil {
				t.Fatal(err)
			}
			if i == 2 && j == 0 && ledger.pending.Fixed(18) != "0.042414716643075236" {
				t.Fatal("expected effective daily return", ledger.pending)
			}
			if j < 30 && !ledger.posted.IsZero() {
				t.Fatal("early January credit", j)
			}
		}
		if ledger.posted.Add(money.Int(450)).String() != want || !ledger.pending.IsZero() ||
			i > 0 && ledger.credits != 12 || i == 0 && ledger.credits != 0 {
			t.Fatal(i, ledger)
		}
	}
}

func TestSweepPostingAndCutoff(t *testing.T) {
	// Artificial 1% daily multiplier isolates the balance and credit clock.
	var ledger sweepLedger
	rate := money.MustParse("0.01")
	for _, tc := range []struct {
		date            string
		cash            int64
		posted, pending string
		credits         int
	}{
		{"2024-02-28", 100, "0", "1", 0},
		{"2024-02-29", 0, "1.01", "0", 1},
		{"2024-03-01", 200, "1.01", "2.0101", 1},
	} {
		at, err := time.Parse(time.DateOnly, tc.date)
		if err != nil || ledger.accrue(at.Unix(), money.Int(tc.cash), rate) != nil ||
			ledger.posted.String() != tc.posted || ledger.pending.String() != tc.pending || ledger.credits != tc.credits {
			t.Fatal(tc, ledger, err)
		}
	}
	ledger = sweepLedger{}
	if err := ledger.accrue(end-day, money.Int(100), rate); err != nil || !ledger.posted.IsZero() || ledger.pending != one {
		t.Fatal("cutoff must leave a claim", err, ledger)
	}
	before := ledger
	for _, ts := range []int64{end, end + day, end - 1} {
		if ledger.accrue(ts, money.Int(100), rate) == nil || ledger != before {
			t.Fatal("invalid daily accrual", ts)
		}
	}
}

func TestSweepClosedDaysAndVariableIdle(t *testing.T) {
	// The first 2022 open is Monday. Two idle weekend days earn on $450.
	// Spending it all Monday cannot consume the accrued claim.
	var s sweepLedger
	rate := money.MustParse("0.01")
	for i, cash := range []int64{450, 450, 0, 225} {
		if err := s.accrue(bearStart+int64(i)*day, money.Int(cash), rate); err != nil {
			t.Fatal(err)
		}
	}
	if s.pending.String() != "11.4768045" || !s.posted.IsZero() {
		t.Fatal(s)
	}
}
