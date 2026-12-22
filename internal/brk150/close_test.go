package brk150_test

import (
	"slices"
	"strings"
	"testing"

	"gelt/internal/brk150"
)

func TestMaximumWindow(t *testing.T) {
	prior := make([]string, 151)
	for i := range prior {
		prior[i] = "9"
	}
	prior[0], prior[149] = "1e1", "10.00"
	original := slices.Clone(prior)
	for _, n := range []int{0, 149, 150, 151} {
		want := ""
		if n == 150 {
			want = "1e1"
		}
		for range 2 {
			if got := brk150.Maximum(prior[:n]); got != want {
				t.Fatalf("%d closes: got %q, want %q", n, got, want)
			}
		}
	}
	if !slices.Equal(prior, original) {
		t.Fatal("Maximum changed the input")
	}
	// A last-place increase beats both numeric spellings of ten.
	prior[149] = "10.000000000000000001"
	if got := brk150.Maximum(prior[:150]); got != prior[149] {
		t.Fatalf("lost final close: %q", got)
	}
}

func TestInvalidClose(t *testing.T) {
	prior := make([]string, 150)
	for i := range prior {
		prior[i] = "2"
	}
	for _, bad := range []string{"", "0", "0.00e1", "-1", "+1", "01", " 1", "1 ", ".5", "1.", "1/2", "1e100", "1e-100", "NaN", "Inf", strings.Repeat("1", 49)} {
		prior[149] = bad
		if got := brk150.Maximum(prior); got != "" {
			t.Errorf("accepted %q in window: %q", bad, got)
		}
		if brk150.Decision(bad, "2") != "NO_DECISION" || brk150.Decision("2", bad) != "NO_DECISION" {
			t.Errorf("accepted %q in decision", bad)
		}
	}
}

func TestDecisionExact(t *testing.T) {
	for _, tc := range []struct{ high, close, want string }{
		{"10", "1.0E+1", "CASH"},
		{"10", "9.999999999999999999", "CASH"},
		{"10", "10.000000000000000001", "LONG"},
		{"1e-99", "2e-99", "LONG"},
		{"1E+99", strings.Repeat("9", 48), "CASH"},
	} {
		for range 2 {
			if got := brk150.Decision(tc.high, tc.close); got != tc.want {
				t.Errorf("high %q close %q: got %q, want %q", tc.high, tc.close, got, tc.want)
			}
		}
	}
}
