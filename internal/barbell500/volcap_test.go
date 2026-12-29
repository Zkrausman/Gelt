package barbell500

import (
	"testing"

	"gelt/internal/money"
)

func TestVolCapFractionVectors(t *testing.T) {
	t.Parallel()
	// Python Fraction quiet() vectors. Alternating 0% and +8% gives
	// a nonzero mean and exactly 4% population standard deviation.
	for _, tc := range []struct {
		alternating bool
		last        string
		want        bool
	}{
		{true, "215.892499727278669823", true},
		{true, "215.892499727278669824", false},
		{true, "215.892499727278669825", false},
		{false, "118", true},
		{false, "119", false},
	} {
		rows := make([]bar, 21)
		closePrice := money.Int(100)
		for j := range rows {
			if tc.alternating && j > 0 && j%2 == 0 {
				closePrice = closePrice.Mul(money.MustParse("1.08"))
			}
			rows[j].close = closePrice
		}
		rows[20].close = money.MustParse(tc.last)
		if got := quiet(rows, 21); got != tc.want {
			t.Errorf("last %s: quiet = %t, want %t", tc.last, got, tc.want)
		}
	}
}

func TestVolCapWindow(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 24)
	for j := 1; j <= 21; j++ {
		rows[j].close = one
	}
	// Zeroes outside [1,22) must be ignored, including the decision close.
	if !quiet(rows, 22) || quiet(rows, 23) || quiet(rows, 21) {
		t.Fatal("incorrect completed-close window")
	}
	for _, i := range []int{-1, 0, 20, 24} {
		if quiet(rows[1:], i) {
			t.Errorf("accepted index %d", i)
		}
	}
	large := money.MustParse("1e200")
	for _, bad := range []money.Decimal{{}, money.Int(-1), large.Mul(large)} {
		rows[10].close = bad
		if quiet(rows, 22) {
			t.Fatal("accepted invalid close")
		}
	}
}

func TestReplayWithVolCap(t *testing.T) {
	t.Parallel()
	etf, crypto := synthetic(false), synthetic(true)
	// BTC beats quiet ETH at the first breakout, but fails the cap.
	// The later ETH breakout also fails. No runner-up may enter.
	crypto.Bars["BTC/USD"][55][1] = "119"
	plain, err := Replay(etf, crypto)
	if err != nil {
		t.Fatal(err)
	}
	capped, err := ReplayWithVolCap(etf, crypto, Audit)
	if err != nil || !capped.Tier3Locked || capped.Route != Route || len(capped.Runs) != 3 {
		t.Fatalf("invalid capped result: %+v, %v", capped, err)
	}
	for j, run := range capped.Runs {
		base := plain.Runs[j]
		if base.Sides[1] != 4 || run.Sides[1] != 0 || !run.Fees[1].IsZero() ||
			run.Sides[0] != base.Sides[0] || run.Fees[0] != base.Fees[0] {
			t.Fatalf("tier %d: %+v", j+1, run)
		}
	}
	crypto.Tier3Locked = false
	if _, err := ReplayWithVolCap(etf, crypto, Audit); err == nil {
		t.Fatal("accepted unlocked input")
	}
}

func TestVolCapOnlyGatesEntries(t *testing.T) {
	t.Parallel()
	crypto := synthetic(true)
	crypto.Bars["BTC/USD"][56][1] = "150"
	crypto.Bars["BTC/USD"][57][1] = "90"
	p, err := parse(crypto, true)
	if err != nil {
		t.Fatal(err)
	}
	p.volCap = true
	const btc = "BTC/USD"
	if p.choose(56, "") != btc || p.choose(57, "") != "" ||
		p.choose(57, btc) != btc || p.choose(58, btc) != "" {
		t.Fatal("expected quiet entry, volatile entry veto, hold, then exit")
	}
}
