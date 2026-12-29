package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestBTCSignedVarianceWindow(t *testing.T) {
	t.Parallel()
	rows := make([]bar, 65)
	for i := range rows {
		rows[i].close = money.Int(100)
	}
	if slices.Contains(btcSignedGate(rows), true) {
		t.Fatal("zero denominator permitted exposure")
	}
	// +10% and -10% tie exactly. At open 30 only the negative
	// observation remains. The close at 30 first affects open 31.
	rows[1].close = money.Int(110)
	for i := 2; i < len(rows); i++ {
		rows[i].close = money.Int(99)
	}
	for i := 30; i < len(rows); i++ {
		rows[i].close = money.Int(120)
	}
	got := btcSignedGate(rows)
	if slices.Contains(got[:29], true) || !got[29] || got[30] || !got[31] || !got[58] || got[59] {
		t.Fatalf("tie, lag or expiration: %v", got)
	}
	rows[2].close = money.MustParse("98.999999999999999999")
	if btcSignedGate(rows)[29] {
		t.Fatal("lost the negative margin below an exact tie")
	}
}

// ETH breaks out at close 55. BTC allows it, then vetoes a continuing
// hold at close 56. A later ETH breakout has zero BTC variance.
func signedFixture() (Tape, Tape) {
	e, c := synthetic(false), synthetic(true)
	for _, tape := range []Tape{e, c} {
		for _, series := range tape.Bars {
			for _, row := range series {
				row[0], row[1] = "100", "100"
			}
		}
	}
	btc, eth := c.Bars["BTC/USD"], c.Bars["ETH/USD"]
	btc[55][1] = "101"
	for i := 56; i < len(btc); i++ {
		btc[i][1] = "95"
	}
	eth[55][1], eth[56][1], eth[57][0], eth[100][1] = "140", "141", "110", "160"
	return e, c
}

func TestSignedGateBothBooks(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	ep, cp, err := skewPanels(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	cp.volCap = false
	p := pathPolicy{window: 20, gate: btcSignedGate(cp.rows["BTC/USD"])}
	if p.choose(cp, 56, "") != "ETH/USD" || cp.choose(57, "ETH/USD") != "ETH/USD" ||
		p.choose(cp, 57, "ETH/USD") != "" || p.choose(cp, 101, "") != "" {
		t.Fatal("BTC must gate ETH entry and hold without an additional volatility cap")
	}
	ctrl := manifestControl{books: invPair(ep, cp, 1)}
	for _, i := range []int{56, 57} {
		if _, err := ctrl.step([2]int{-1, i}, "", false, p); err != nil {
			t.Fatal(err)
		}
	}
	if ctrl.signal != "" || ctrl.books[1].sides != 2 {
		t.Fatal("control ignored the forced exit")
	}
	before := slices.Clone(p.gate[:57])
	cp.rows["BTC/USD"][56].close = money.Int(200)
	if changed := btcSignedGate(cp.rows["BTC/USD"]); !slices.Equal(before, changed[:57]) || !changed[57] {
		t.Fatal("future BTC close leaked into the open or failed to affect the next decision")
	}
	cp.rows["BTC/USD"][55].close = money.Int(150)
	if p.choose(cp, 56, "") != "BTC/USD" || p.choose(cp, 57, "BTC/USD") != "" {
		t.Fatal("BTC bypassed gate")
	}
}

func TestSignedWindowExpiry(t *testing.T) {
	t.Parallel()
	for _, days := range []int{21, 28, 35} {
		rows := make([]bar, days+4)
		for i := range rows {
			rows[i].close = money.Int(99)
		}
		rows[0].close, rows[1].close = money.Int(100), money.Int(110)
		gate := signedWindowGate(rows, days)
		if slices.Contains(gate[:days+1], true) || !gate[days+1] || gate[days+2] ||
			days == 28 && !slices.Equal(gate, btcSignedGate(rows)) {
			t.Fatalf("incorrect warmup, tie or expiry at %d", days)
		}
	}
}

func TestSignedVolCapEntryAndHold(t *testing.T) {
	t.Parallel()
	etf, crypto := signedFixture()
	e, c, err := skewPanels(etf, crypto, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	btc, eth := c.rows["BTC/USD"], c.rows["ETH/USD"]
	p := pathPolicy{window: 20, gate: btcSignedGate(btc)}
	// ETH's 40% jump outranks quiet BTC. VolCap must reject the winner
	// without substituting BTC, even though the BTC gate is open.
	if !p.gate[56] || !quiet(btc, 56) || p.choose(c, 56, "") != "" {
		t.Fatal("volatile entry or fallback")
	}
	eth[55].close, btc[56].close = money.Int(105), money.Int(102)
	p.gate = btcSignedGate(btc)
	// At the next open ETH's trailing volatility is too high to enter,
	// but the hold continues until the BTC gate itself closes.
	if p.choose(c, 56, "") != "ETH/USD" || quiet(eth, 57) || p.choose(c, 57, "ETH/USD") != "ETH/USD" ||
		p.gate[58] || c.choose(58, "ETH/USD") != "ETH/USD" || p.choose(c, 58, "ETH/USD") != "" {
		t.Fatal("gate or entry-only volatility semantics changed")
	}
	ctrl := manifestControl{books: invPair(e, c, 1)}
	for i, want := range []string{"ETH/USD", "ETH/USD", ""} {
		if _, err := ctrl.step([2]int{-1, 56 + i}, "", false, p); err != nil || ctrl.signal != want || ctrl.books[1].held != want {
			t.Fatal(i, ctrl.signal, err)
		}
	}
	eth[55].close = money.Int(100)
	btc[55].close = money.Int(140)
	p.gate = btcSignedGate(btc)
	if p.choose(c, 56, "") != "" {
		t.Fatal("BTC volatility bypassed")
	}
}
