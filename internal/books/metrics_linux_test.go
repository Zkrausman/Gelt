package books

import "testing"

func TestMatchedAdverseSlippage(t *testing.T) {
	for _, side := range []string{"buy", "sell"} {
		var m Metrics
		x := Execution{USD: 10050000, Qty: 200000}
		if side == "sell" {
			x.USD = 9950000
		}
		m.match(Decision{Close: 50000}, side, x)
		if m.MaxSlipBP != 50 || m.Incomplete {
			t.Fatal(m)
		}
		m.match(Decision{}, side, x)
		if !m.Incomplete {
			t.Fatal("missing price treated as zero slippage")
		}
	}
}
