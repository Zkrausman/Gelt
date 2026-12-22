package proptest

import (
	"math"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"

	"gelt/internal/money"
)

const propertyCases = 10_000

// The three streams are independent deterministic fixtures. Bounds are
// small positive counts and these checks assume no particular distribution.
func propertyDraw(seed [32]byte) func(int64) int64 {
	rng := rand.NewChaCha8(seed)
	return func(bound int64) int64 {
		return int64(rng.Uint64()&math.MaxInt64) % bound
	}
}

// A bounded synthetic spot book exercises Decimal arithmetic, not a broker.
// Capitalize buy fees, release average cost on partial sales, and expense
// standalone cash fees immediately.
func TestSpotConservation(t *testing.T) {
	draw := propertyDraw([32]byte{5, 5, 5, 1})
	for i := range propertyCases {
		initial := money.Int(100_000 + draw(100_000))
		cash := initial
		var basis, realized money.Decimal
		var qty int64
		for step := range 5 + draw(4) {
			price := money.Int(1 + draw(1000))
			fee := money.Int(1 + draw(99))
			switch {
			case draw(5) == 0:
				cash = cash.Sub(fee)
				realized = realized.Sub(fee)
			case qty == 0 || draw(2) == 0:
				units := 1 + draw(10)
				cost := price.Mul(money.Int(units)).Add(fee)
				cash = cash.Sub(cost)
				basis = basis.Add(cost)
				qty += units
			default:
				units := 1 + draw(qty)
				released := basis.Mul(money.Int(units)).Quo(money.Int(qty))
				proceeds := price.Mul(money.Int(units)).Sub(fee)
				cash = cash.Add(proceeds)
				basis = basis.Sub(released)
				realized = realized.Add(proceeds.Sub(released))
				qty -= units
			}
			if cash.Sign() < 0 || qty < 0 || basis.Sign() < 0 || (qty == 0) != basis.IsZero() ||
				cash.Add(basis) != initial.Add(realized) {
				t.Fatalf("case %d step %d: cash=%s qty=%d basis=%s initial=%s realized=%s", i, step, cash, qty, basis, initial, realized)
			}
		}
	}
}

// Fixed quantities and ample funding keep fills identical across fee rates.
// Decimal products and sums are exact, so the allowed rounding dust is zero.
func TestFeeMonotonicity(t *testing.T) {
	draw := propertyDraw([32]byte{5, 5, 5, 2})
	rates := [2]money.Decimal{money.MustParse("0.0025"), money.MustParse("0.005")}
	const dust = 0
	for i := range propertyCases {
		cash := [2]money.Decimal{money.Int(100_000), money.Int(100_000)}
		var qty int64
		for range 4 + draw(4) {
			units := 1 + draw(10)
			if qty > 0 && draw(2) == 0 {
				units = -1 - draw(qty)
			}
			qty += units
			gross := money.Int(1 + draw(1000)).Mul(money.Int(units))
			for j, rate := range rates {
				cash[j] = cash[j].Sub(gross).Sub(gross.Abs().Mul(rate))
				if cash[j].Sign() < 0 {
					t.Fatalf("case %d: unfunded fill", i)
				}
			}
		}
		mark := money.Int(qty).Mul(money.Int(1 + draw(1000)))
		low, high := cash[0].Add(mark), cash[1].Add(mark)
		if high.Sub(low).Cmp(money.Int(dust)) > 0 {
			t.Fatalf("case %d: 50bp=%s > 25bp=%s", i, high, low)
		}
	}
}

func TestRationalDisplay(t *testing.T) {
	draw := propertyDraw([32]byte{5, 5, 5, 3})
	for i := range propertyCases {
		n, d := draw(2_000_001)-1_000_000, 1+draw(100_000)
		got := money.Int(n).Quo(money.Int(d)).Fixed(2)
		if strings.Contains(got, "NaN") || strings.Contains(got, "Inf") ||
			strings.Contains(got, "/") || got != big.NewRat(n, d).FloatString(2) {
			t.Fatalf("case %d: %d/%d displayed as %q", i, n, d, got)
		}
	}
}
