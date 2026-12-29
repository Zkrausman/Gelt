package execsim

import (
	"encoding/json"
	"testing"
	"time"

	"gelt/internal/money"
)

func dragBars(n int) []DragBar {
	bars := make([]DragBar, n)
	for i := range bars {
		bars[i] = DragBar{
			At:     time.Date(2025, 7, 2, 14, i, 0, 0, time.UTC),
			ETF:    DragQuote{Mid: money.Int(100), Size: money.Int(10)},
			Crypto: DragQuote{Mid: money.Int(100000), Size: unit},
		}
	}
	return bars
}

func dragRun(t *testing.T, bars []DragBar, collar int64) [3]DragTier {
	t.Helper()
	r, err := SimulateBarbellDrag(bars, money.Int(collar))
	if err != nil || !r.Locked || r.Floor.String() != "0.000207247" {
		t.Fatal(err, r)
	}
	for i, tier := range r.Tiers {
		if tier.Stress != i+1 || len(tier.Bars) != len(bars) || tier.Total != tier.Fees.Add(tier.Spread) {
			t.Fatal("invalid tier", tier)
		}
		// Reconcile signed cash flows without using the simulator's ledger.
		cash := money.Int(500)
		for j, b := range tier.Bars {
			for _, fill := range []DragTrade{b.ETF, b.Crypto} {
				gross := fill.Qty.Mul(fill.Price)
				if fill.Side == "buy" {
					cash = cash.Sub(gross)
				} else {
					cash = cash.Add(gross)
				}
				cash = cash.Sub(fill.Fee)
			}
			equity := cash.Add(b.ETF.Units.Mul(bars[j].ETF.Mid)).Add(b.Crypto.Units.Mul(bars[j].Crypto.Mid))
			if cash != b.Cash || cash.Cmp(money.Int(50)) < 0 || equity != b.Equity ||
				b.BTC.Sub(b.Crypto.Units) != r.Floor || b.Crypto.Units.Sign() < 0 || b.ETF.Units.Sign() < 0 {
				t.Fatalf("tier %d bar %d: %+v", i+1, j, b)
			}
		}
	}
	return r.Tiers
}

func TestDragRoundTripFeesAndMedian(t *testing.T) {
	bars := dragBars(2)
	bars[0].ETF.TargetUSD = money.Int(100)
	for i := range bars {
		bars[i].ETF.SpreadBPS = money.Int(10)
		bars[i].ETF.FeeBPS = money.Int(5)
	}
	for i, v := range dragRun(t, bars, 30) {
		buy, sell := v.Bars[0].ETF, v.Bars[1].ETF
		if v.Fills != 2 || v.Partial+v.Deferred+v.Trips != 0 || buy.Side != "buy" || sell.Side != "sell" ||
			buy.Qty != unit || sell.Qty != unit || !sell.Units.IsZero() || v.Fees.String() != "0.1" ||
			v.Total.String() != []string{"0.2", "0.3", "0.4"}[i] || v.Median.String() != []string{"10", "15", "20"}[i] ||
			*v.P95 != buy.Drift || *v.Max != buy.Drift || v.Within != (i == 0) ||
			v.Bars[1].Cash.Add(v.Total) != money.Int(500) {
			t.Fatal(v)
		}
		if i == 0 && (buy.Drift.String() != "10.0025" || sell.Drift.String() != "9.9975") {
			t.Fatal(buy, sell)
		}
	}
	// An excess too small for ordinary display still fails the KPI.
	for i := range bars {
		bars[i].ETF.FeeBPS = money.MustParse("5.00000000000000000001")
	}
	v := dragRun(t, bars, 30)[0]
	if v.Within || v.Median.String() != "10.00000000000000000001" {
		t.Fatal(v)
	}
}

func TestDragNearestRankAndNoSamples(t *testing.T) {
	bars := dragBars(20)
	for i := range bars {
		bars[i].ETF.SpreadBPS = money.Int(int64(2 * (20 - i)))
		if i%2 == 0 {
			bars[i].ETF.TargetUSD = money.Int(100)
		}
	}
	for i, v := range dragRun(t, bars, 120) {
		if v.Fills != 20 || v.Median.String() != []string{"10.5", "21", "31.5"}[i] ||
			*v.P95 != money.Int(int64(19*(i+1))) || *v.Max != money.Int(int64(20*(i+1))) {
			t.Fatal(i, v)
		}
	}
	for _, v := range dragRun(t, bars, 1) {
		if v.Fills != 0 || v.Within || v.Median != nil || v.P95 != nil || v.Max != nil || v.Deferred != 10 ||
			v.Bars[0].ETF.Reason != "COLLAR" || !v.Total.IsZero() {
			t.Fatal(v)
		}
	}
}

func TestDragFractionalSpikeAndSessions(t *testing.T) {
	bars := dragBars(6)
	for i, stamp := range []string{"2025-07-03T13:29:59Z", "2025-07-03T13:30:00Z", "2025-07-03T17:00:00Z",
		"2025-07-04T14:00:00Z", "2025-07-05T14:00:00Z", "2025-07-07T14:00:00Z"} {
		bars[i].At, _ = time.Parse(time.RFC3339, stamp)
		bars[i].ETF.TargetUSD = money.Int(125)
		bars[i].Crypto.TargetUSD = money.Int(int64(20 * (i + 1)))
	}
	bars[1].ETF.SpreadBPS = money.Int(20)
	bars[1].ETF.Size = money.MustParse("0.25")
	for i, v := range dragRun(t, bars, 20) {
		for _, j := range []int{0, 2, 3, 4} {
			if v.Bars[j].ETF.Reason != "NYSE_CLOSED" || v.Bars[j].Crypto.Status != "FILLED" {
				t.Fatal(i, j, v)
			}
		}
		etf := v.Bars[1].ETF
		if i == 0 && (etf.Status != "PARTIAL" || etf.Qty.String() != "0.25") ||
			i > 0 && etf.Reason != "COLLAR" || v.Bars[5].ETF.Units.String() != "1.25" {
			t.Fatal(i, v)
		}
	}
}

func TestDragCryptoPartialDustAndInventory(t *testing.T) {
	bars := dragBars(6)
	for i := range bars {
		bars[i].At = time.Date(2025, 7, 5, 0, i, 0, 0, time.UTC)
		bars[i].Crypto.TargetUSD = money.Int(100)
	}
	bars[0].Crypto.Size = money.MustParse("0.0004")
	bars[2].Crypto.TargetUSD = money.Int(0)
	bars[2].Crypto.Size = money.MustParse("0.000900001")
	bars[3].Crypto.TargetUSD = money.Int(0)
	bars[4].Crypto.TargetUSD = money.Int(0)
	bars[4].Crypto.Mid = money.Int(101000)
	bars[5].Crypto.TargetUSD = money.Int(10)
	for _, v := range dragRun(t, bars, 30) {
		b := v.Bars
		if v.Partial != 2 || v.Fills != 5 || v.Deferred != 1 || b[0].Crypto.Qty.String() != "0.0004" ||
			b[1].Crypto.Qty.String() != "0.0006" || b[2].Crypto.Units.String() != "0.000099999" ||
			b[3].Crypto.Reason != "CRYPTO_MINIMUM" || b[3].BTC != b[2].BTC || b[4].BTC.String() != "0.000207247" ||
			b[5].Crypto.Price.Mul(b[5].Crypto.Qty) != money.Int(10) {
			t.Fatal(v)
		}
	}
}

func TestDragDustAfterSpreadAndDepth(t *testing.T) {
	bars := dragBars(4)
	bars[0].Crypto.TargetUSD = money.MustParse("9.9999")
	bars[0].Crypto.SpreadBPS = money.Int(10)
	bars[1].Crypto.TargetUSD = money.Int(50)
	bars[1].Crypto.Size = money.MustParse("0.00009")
	bars[2].Crypto.TargetUSD = money.Int(10)
	bars[3].Crypto.SpreadBPS = money.Int(10)
	for _, v := range dragRun(t, bars, 30) {
		if v.Fills != 1 || v.Deferred != 3 || v.Bars[2].Crypto.Qty.String() != "0.0001" {
			t.Fatal(v)
		}
		for _, i := range []int{0, 1, 3} {
			if v.Bars[i].Crypto.Reason != "CRYPTO_MINIMUM" || !v.Bars[i].Crypto.Qty.IsZero() {
				t.Fatal(i, v)
			}
		}
	}
}

func TestDragReserveCapsAndDepth(t *testing.T) {
	bars := dragBars(3)
	for i := range bars {
		for _, q := range []*DragQuote{&bars[i].ETF, &bars[i].Crypto} {
			q.TargetUSD = money.Int(225)
			q.SpreadBPS = money.Int(10)
			q.FeeBPS = money.Int(25)
		}
	}
	bars[0].Crypto.Size = money.Int(0)
	bars[0].ETF.Size = money.Int(0)
	for _, v := range dragRun(t, bars, 30) {
		if v.Bars[0].Crypto.Reason != "NO_DEPTH" || v.Bars[0].ETF.Reason != "NO_DEPTH" || v.Fills != 2 {
			t.Fatal(v)
		}
		for _, leg := range []DragTrade{v.Bars[1].ETF, v.Bars[1].Crypto} {
			cost := leg.Qty.Mul(leg.Price).Add(leg.Fee)
			if cost.Cmp(money.Int(225)) > 0 || cost.Cmp(money.MustParse("224.999")) < 0 {
				t.Fatal(leg, cost)
			}
		}
	}
}

func TestDragBreakerExactLatchedPartialExit(t *testing.T) {
	bars := dragBars(4)
	for i := range bars {
		bars[i].ETF.TargetUSD = money.Int(150)
		bars[i].Crypto.TargetUSD = money.Int(100)
	}
	bars[1].ETF.Mid = money.Int(50)
	bars[1].ETF.SpreadBPS = money.Int(50)
	bars[1].ETF.Size = unit
	bars[1].Crypto.Size = money.MustParse("0.0005")
	for _, v := range dragRun(t, bars, 20) {
		b := v.Bars
		if v.Trips != 1 || b[0].Halted || !b[1].Halted || b[1].ETF.Status != "PARTIAL" ||
			b[1].Crypto.Status != "PARTIAL" || b[1].ETF.Side != "sell" || b[1].Crypto.Side != "sell" ||
			!b[2].ETF.Units.IsZero() || b[2].BTC.String() != "0.000207247" ||
			!b[3].Halted || b[3].ETF.Status != "HOLD" || b[3].Crypto.Status != "HOLD" {
			t.Fatal(v)
		}
	}
	bars[1].ETF.Mid = money.MustParse("50.000000000000000001")
	if v := dragRun(t, bars, 20)[0]; v.Trips != 0 || v.Bars[1].ETF.Reason != "COLLAR" {
		t.Fatal(v)
	}
}

func TestDragIntrabarTripBlocksSecondBuy(t *testing.T) {
	bars := dragBars(2)
	bars[0].ETF.TargetUSD = money.Int(100)
	bars[1].ETF.Mid = money.Int(26)
	bars[1].ETF.FeeBPS = money.Int(500)
	bars[1].Crypto.TargetUSD = money.Int(100)
	v := dragRun(t, bars, 0)[0]
	if v.Trips != 1 || v.Bars[1].Equity.String() != "424.7" || v.Bars[1].Crypto.Status != "HOLD" {
		t.Fatal(v)
	}
}

func TestDragRejectsInvalidTape(t *testing.T) {
	for _, change := range []func(*DragBar){
		func(b *DragBar) { b.At = dragBars(1)[0].At },
		func(b *DragBar) { b.At = b.At.AddDate(3, 0, 0) },
		func(b *DragBar) { b.ETF.Mid = money.Int(0) },
		func(b *DragBar) { b.Crypto.Size = money.Int(-1) },
		func(b *DragBar) { b.Crypto.Size = money.MustParse("0.0000000001") },
		func(b *DragBar) { b.Crypto.FeeBPS = scale },
		func(b *DragBar) { b.ETF.TargetUSD = money.MustParse("225.0000000001") },
		func(b *DragBar) { b.Crypto.SpreadBPS = money.Int(6667) },
		func(b *DragBar) { b.ETF.Mid = money.MustParse("1e308").Mul(money.Int(10)) },
	} {
		bars := dragBars(2)
		change(&bars[1])
		got, err := SimulateBarbellDrag(bars, money.Int(20))
		if err == nil || got.Schema != "" {
			t.Fatal("invalid tape accepted", got)
		}
	}
	for _, bars := range [][]DragBar{nil, dragBars(1), make([]DragBar, MaxDragBars+1)} {
		if _, err := SimulateBarbellDrag(bars, unit); err == nil {
			t.Fatal("bad bar count")
		}
	}
	r := dragRun(t, dragBars(2), 20)
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}
