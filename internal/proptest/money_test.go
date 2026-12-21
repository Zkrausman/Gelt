package proptest

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"gelt/internal/money"
)

func checkDecimal(t *testing.T, d money.Decimal, want *big.Rat) {
	t.Helper()
	if d.Fixed(2) != want.FloatString(2) {
		t.Fatalf("incorrect rounded display for %s", want)
	}
	raw, err := json.Marshal(d)
	if !d.Valid() {
		if err == nil {
			t.Fatal("out-of-range result serialized")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	// Journals preserve recurring values as quoted canonical fractions.
	// Only terminating values can be exact, slash-free JSON numbers.
	places, finite := want.FloatPrec()
	if finite {
		if d.String() != want.FloatString(places) || string(raw) != d.String() {
			t.Fatalf("noncanonical finite decimal %q, JSON %s", d.String(), raw)
		}
	} else if d.String() != want.RatString() || string(raw) != `"`+want.RatString()+`"` {
		t.Fatalf("inexact recurring journal value %s, JSON %s", want, raw)
	}
	var restored money.Decimal
	if err := json.Unmarshal(raw, &restored); err != nil || restored != d {
		t.Fatalf("journal round trip for %s: %v", want, err)
	}
}

func TestRecurringJournalAndDisplay(t *testing.T) {
	n, err := money.Parse("50")
	if err != nil {
		t.Fatal(err)
	}
	q := n.Quo(money.Int(3))
	checkDecimal(t, q, big.NewRat(50, 3))
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("slash-free String/JSON requirement conflicts with exact journal encoding: String=%s JSON=%s Fixed(2)=%s", q.String(), raw, q.Fixed(2))
}

func FuzzMoney(f *testing.F) {
	for _, pair := range [][2]string{
		{"50", "3"}, {"-1.25", "0.125"}, {"0", "0"}, {"1e308", "10"},
		{"-50/3", "1"}, {"0/1", "1"}, {"1/0", "1"}, {strings.Repeat("9", 600), "1"},
		{"999999999999999999999999/3", "3"}, {"0.001", "-2e-4"},
	} {
		f.Add(pair[0], pair[1])
	}
	f.Fuzz(func(t *testing.T, left, right string) {
		if len(left) > 640 || len(right) > 640 {
			return
		}
		a, err := money.Parse(left)
		quoted, _ := json.Marshal(left)
		var journal money.Decimal
		journalErr := json.Unmarshal(quoted, &journal)
		switch left {
		case "50", "-1.25", "0", "1e308", "0.001":
			if err != nil {
				t.Fatal("valid decimal seed rejected")
			}
		case "-50/3":
			if err == nil || journalErr != nil {
				t.Fatal("recurring fraction must be journal-only")
			}
		case "0/1", "1/0", "999999999999999999999999/3", strings.Repeat("9", 600):
			if err == nil || journalErr == nil {
				t.Fatal("invalid or noncanonical seed accepted")
			}
		}
		if journalErr == nil {
			want, ok := new(big.Rat).SetString(left)
			if !ok {
				t.Fatal("journal accepted a non-number")
			}
			checkDecimal(t, journal, want)
		} else if err == nil {
			t.Fatal("quoted decimal rejected")
		}
		if err != nil {
			return
		}
		x, _ := new(big.Rat).SetString(left)
		checkDecimal(t, a, x)
		b, err := money.Parse(right)
		if err != nil {
			return
		}
		y, _ := new(big.Rat).SetString(right)
		checkDecimal(t, b, y)
		checkDecimal(t, a.Add(b), new(big.Rat).Add(x, y))
		checkDecimal(t, a.Sub(b), new(big.Rat).Sub(x, y))
		checkDecimal(t, a.Mul(b), new(big.Rat).Mul(x, y))
		if !b.IsZero() {
			checkDecimal(t, a.Quo(b), new(big.Rat).Quo(x, y))
		}
	})
}
