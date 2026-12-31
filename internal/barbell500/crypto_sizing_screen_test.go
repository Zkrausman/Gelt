//go:build legacy_batches

package barbell500

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"testing"

	"gelt/internal/money"
)

func TestSizingRVBoundary(t *testing.T) {
	// Four paired moves have zero mean. 365 * 2 * (44² + 20²)
	// divided by (20 * 365²) equals 0.64 exactly.
	for _, v := range []string{"43.999999999999999999", "44", "44.000000000000000001"} {
		rows := compressionBars(22)
		a, b := money.MustParse(v).Quo(money.Int(365)), money.Int(20).Quo(money.Int(365))
		moves := [20]money.Decimal{0: a, 1: money.Int(0).Sub(a), 18: b, 19: money.Int(0).Sub(b)}
		for i, m := range moves {
			rows[i+1].close = rows[i].close.Mul(one.Add(m))
		}
		rows[21].close = money.Int(900)
		if sizingHigh(rows, 20) || sizingHigh(rows, 21) != (a.Cmp(money.Int(44).Quo(money.Int(365))) > 0) || !sizingHigh(rows, 22) {
			t.Fatal("wrong boundary or current close leaked", v)
		}
	}
}

func TestSizingRatioTiming(t *testing.T) {
	btc, eth := compressionBars(57), compressionBars(57)
	c := panel{spot: true, volCap: true, symbols: pair, rows: map[string][]bar{"BTC/USD": btc, "ETH/USD": eth}}
	// ETH wins the breakout but the ratio is exactly unchanged.
	btc[35].close = money.Int(101).Mul(money.Int(100)).Quo(money.Int(105))
	btc[55].close, eth[55].close = money.Int(101), money.Int(105)
	eth[56].close = money.Int(999)
	p := pathPolicy{gate: make([]bool, 57)}
	p.gate[56] = true
	for _, r := range sizingRules {
		want := "ETH/USD"
		if r.ratio {
			want = ""
		}
		if got, veto := r.target(p, c, 56, ""); got != want || veto != r.ratio {
			t.Fatal(r, got, veto)
		}
		for _, held := range pair {
			if got, veto := r.target(p, c, 56, held); got != held || veto {
				t.Fatal("forced exit", held)
			}
		}
	}
	btc[35].close = btc[35].close.Add(money.MustParse("0.000000000000000001"))
	r := sizingRules[3]
	if got, veto := r.target(p, c, 56, ""); got != "ETH/USD" || veto {
		t.Fatal("lost positive ratio")
	}
	p.gate[56] = false
	if got, veto := r.target(p, c, 56, "ETH/USD"); got != "" || veto {
		t.Fatal("signed gate bypass")
	}
}

func TestSizingResizeAndBreaker(t *testing.T) {
	c := panel{spot: true, rows: map[string][]bar{"BTC/USD": compressionBars(4)}}
	for stress := int64(1); stress <= 3; stress++ {
		books := invPair(panel{}, c, stress)
		b := books[1]
		invBuy(b, 0, "BTC/USD", capUSD)
		gross := capUSD.Quo(one.Add(b.buy))
		a := audit{high: money.Int(500)}
		var row sizingRow
		targets := [2]string{"", "BTC/USD"}
		if err := row.crossing(books, &a, start+day, [2]int{-1, 1}, targets, true); err != nil {
			t.Fatal(err)
		}
		expected := gross.Add(gross.Sub(money.Int(150))).Mul(b.buy)
		if b.units != money.MustParse("1.5") || b.fees != expected || a.Final.Add(expected) != money.Int(500) ||
			row.Trims != 1 || books[0].cash != capUSD {
			t.Fatal("trim accounting", stress)
		}
		if err := row.crossing(books, &a, start+2*day, [2]int{-1, 2}, targets, false); err != nil || row.BlockedAdds != 1 ||
			b.fees != expected || row.Adds != 0 {
			t.Fatal("unfunded restoration", err)
		}
	}
	// Only the proposed sale fee crosses the $425 boundary. Discard
	// that trim and pay exactly one liquidation fee on the original size.
	books := invPair(panel{}, c, 1)
	b := books[1]
	b.held, b.units, b.cash = "BTC/USD", money.Int(2), money.Int(0)
	books[0].mark, books[0].cash = money.MustParse("175.10"), money.MustParse("175.10")
	a := audit{high: money.Int(500)}
	var row sizingRow
	if err := row.crossing(books, &a, start+day, [2]int{-1, 1}, [2]string{"", "BTC/USD"}, true); err != nil ||
		!a.Halted || b.held != "" || b.fees != money.MustParse("0.5") || b.sides != 1 || row.Trims != 0 {
		t.Fatal("resize escaped breaker", err, b.fees, a.Halted)
	}
	// An unaffordable post-cost addition must not become a new lot
	// that cannot be liquidated on this same open.
	books = invPair(panel{}, c, 1)
	b = books[1]
	b.held, b.units, b.cash = "BTC/USD", money.MustParse("0.5"), money.Int(175)
	books[0].mark, books[0].cash = money.MustParse("150.10"), money.MustParse("150.10")
	a = audit{high: money.Int(500)}
	if err := row.crossing(books, &a, start+day, [2]int{-1, 1}, [2]string{"", "BTC/USD"}, false); err != nil ||
		!a.Halted || b.held != "" || b.fees != money.MustParse("0.125") || b.sides != 1 || row.Adds != 0 {
		t.Fatal("addition escaped breaker", err, b.fees, a.Halted)
	}
}

// Match the frozen Batch 42 audit at a new high. A $50 crypto trim
// and a $250 ETF liquidation both cost $0.125 at the base rates.
func TestSizingPostFeePeakParity(t *testing.T) {
	for _, trim := range []bool{false, true} {
		e := panel{rows: map[string][]bar{"GLD": compressionBars(4)}}
		c := panel{spot: true, rows: map[string][]bar{"BTC/USD": compressionBars(4)}}
		books := invPair(e, c, 1)
		left, right := books[0], books[1]
		right.held = "BTC/USD"
		a := audit{high: money.Int(500)}
		targets := [2]string{"", "BTC/USD"}
		if trim {
			right.units, right.cash = money.Int(2), money.Int(125)
		} else {
			left.held, left.units, left.cash = "GLD", money.MustParse("2.5"), money.Int(0)
			right.units, right.cash = money.Int(3), money.Int(0)
		}
		index := [2]int{1, 1}
		if books.equity(index) != money.Int(600) {
			t.Fatal("opening mark")
		}
		var err error
		if trim {
			var row sizingRow
			err = row.crossing(books, &a, start+day, index, targets, true)
		} else {
			err = compressionOpen(books, &a, start+day, index, targets)
		}
		if err != nil || a.high != money.MustParse("599.875") || a.Final != a.high {
			t.Fatal(trim, err, a.high)
		}
		// $509.95 is above the threshold. Exactly 85% of the recorded
		// peak is $509.89375, which must preempt and liquidate.
		for k, opening := range []string{"509.95", "509.89375"} {
			i := k + 2
			cash := left.mark.Add(right.cash).Add(money.Int(50))
			c.rows[right.held][i].open = money.MustParse(opening).Sub(cash).Quo(right.units)
			err := compressionOpen(books, &a, start+int64(i)*day, [2]int{-1, i}, targets)
			if err != nil || a.Halted != (k == 1) || (right.held == "") != a.Halted {
				t.Fatal(trim, opening, err, a.Halted)
			}
		}
	}
}

func TestSizingTradeMinima(t *testing.T) {
	c := panel{spot: true, rows: map[string][]bar{"ETH/USD": compressionBars(3)}}
	for _, gross := range []string{"159.999999999999999999", "160"} {
		b := invPair(panel{}, c, 1)[1]
		b.held, b.units = "ETH/USD", money.MustParse(gross).Quo(money.Int(100))
		if blocked, err := sizingResize(b, 1, true); err != nil || blocked != (gross != "160") {
			t.Fatal(gross, err)
		}
	}
	b := invPair(panel{}, c, 1)[1]
	b.held, b.units = "ETH/USD", money.MustParse("0.5")
	if blocked, err := sizingResize(b, 1, false); err != nil || blocked || b.sides != 1 ||
		b.units.Mul(money.Int(100)).Sub(money.Int(50)).Mul(one.Add(b.buy)) != money.Int(175) {
		t.Fatal("funded addition", err)
	}
}

func TestSizingScreen(t *testing.T) {
	t.Parallel()
	e, c := signedFixture()
	for i := 55; i < len(c.Sessions); i++ {
		c.Bars["BTC/USD"][i][1] = "101"
		c.Bars["ETH/USD"][i][1] = "150"
	}
	c.Bars["ETH/USD"][55][1] = "105"
	c.Bars["ETH/USD"][57][0] = "100"
	// The one ETH trade crosses both RV boundaries before the BTC
	// signed gate expires. A single high episode causes one sale.
	tapes := [3]Tape{e, c, c}
	report, err := sizingScreen(tapes, nil)
	if err != nil || !report.Synthetic || !report.Locked || !report.EnforceBreaker || report.Holdout ||
		report.Status != "NOT_QUALIFIED" || report.Route != Route || report.Width != 4 || len(report.Rows) != 24 {
		t.Fatal("screen", err)
	}
	want, err := defenseReplay(cappedCore, "fixed_25bp")(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range report.Rows {
		rule := sizingRules[i%4]
		if row.ID != rule.id || row.Stress != int64(i/4%3+1) || row.Venue != [2]string{"coinbase", "alpaca"}[i/12] ||
			row.Days != 921 || row.Trips != 0 || row.Exits != 1 || row.Vetoes != 0 || row.Adds != 0 ||
			row.Sides[1] != 2+row.Trims || row.Improved {
			t.Fatal(i, row)
		}
		if rule.scale {
			if row.Trims != 1 || row.High != 20 || row.BlockedAdds != 1 {
				t.Fatal("resize count", row)
			}
		} else if row.Trims != 0 || row.High != 0 || row.BlockedAdds != 0 ||
			row.Metrics["final_usd"].String() != want.Runs[row.Stress-1].Final.Fixed(12) {
			t.Fatal("control mismatch", row)
		}
		if len(row.Exact) != 9 || len(row.Metrics) != 9 {
			t.Fatal("metrics")
		}
		for key, pair := range row.Exact {
			q, ok := new(big.Rat).SetString(pair[0] + "/" + pair[1])
			if !ok || q.FloatString(12) != row.Metrics[key].String() || q.Num().String() != pair[0] || q.Denom().String() != pair[1] {
				t.Fatal("wire mismatch", key, pair)
			}
		}
	}
	again, err := sizingScreen(tapes, nil)
	first, a := json.Marshal(report)
	second, b := json.Marshal(again)
	if err != nil || a != nil || b != nil || !bytes.Equal(first, second) {
		t.Fatal("unstable replay", err, a, b)
	}
}

func TestSizingCutoff(t *testing.T) {
	e, c := signedFixture()
	for k := range 3 {
		tapes := [3]Tape{e, c, c}
		tape := &tapes[k]
		tape.Sessions = append([]int64(nil), tape.Sessions...)
		last := len(tape.Sessions) - 1
		for _, ts := range []int64{end, end + day, tape.Sessions[last-1]} {
			tape.Sessions[last] = ts
			got, err := sizingScreen(tapes, nil)
			if err == nil || len(got.Rows) != 0 || ts >= end && !errors.Is(err, errCutoff) {
				t.Fatal(k, ts, err)
			}
		}
		tape.Sessions[last] = end - day
		tape.Tier3Locked = false
		if _, err := sizingScreen(tapes, nil); err == nil {
			t.Fatal("unlocked tape", k)
		}
	}
}
