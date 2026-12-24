package etfshadow

import (
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func TestLowVolFractionParity(t *testing.T) {
	// Same exact Fraction vectors as barbell500.TestLowVolFractionVectors.
	// The barbell decision open is one row after this signal close.
	for _, tc := range []struct {
		base, first, penultimate, last int64
		want                           string
	}{
		{100, 100, 100, 110, "400/19"},
		{100, 100, 80, 120, "1600/571"},
		{97, 101, 103, 117, "173155854400000000/3717842359505851"},
		{100, 101, 100, 110, "4080400/197739"},
	} {
		rows := history(t, 122).Bars["GLD"]
		rows[0].Close, rows[100].Close = money.Int(tc.base), money.Int(tc.first)
		rows[119].Close, rows[120].Close = money.Int(tc.penultimate), money.Int(tc.last)
		rows[121].Close = money.Int(9999)
		if got := lowVolScore(rows, 120).String(); got != tc.want {
			t.Fatalf("score %s, want %s", got, tc.want)
		}
	}
}

// Embed the same completed closes at the first eligible barbell open.
// Use constant exit opens from the next day through the weekly fill:
// both cadences must realize the same symbol-specific proceeds.
func sharedLowVolTape(v Tape, crypto bool) barbell500.Tape {
	tape := barbell500.Tape{Source: "synthetic", Tier3Locked: true, Route: Route, Bars: map[string][][]string{}}
	first, symbols := int64(1609718400), Symbols()
	if crypto {
		first, symbols = 1677974400, []string{"BTC/USD", "ETH/USD"}
	}
	for ts := first; ts < 1757548800; ts += 86400 {
		day := time.Unix(ts, 0).UTC().Weekday()
		if !crypto && (day == time.Saturday || day == time.Sunday) {
			continue
		}
		tape.Sessions = append(tape.Sessions, ts)
		for _, s := range symbols {
			tape.Bars[s] = append(tape.Bars[s], []string{"100", "100"})
		}
	}
	if !crypto {
		for i, ts := range tape.Sessions {
			if ts != 1678060800 {
				continue
			} // first execution, Monday 2023-03-06
			for s, rows := range v.Bars {
				for j, b := range rows {
					tape.Bars[s][i-121+j] = []string{b.Open.String(), b.Close.String()}
				}
			}
			break
		}
	}
	return tape
}

func TestLowVolBarbellParity(t *testing.T) {
	for _, winner := range []string{"GLD", "SMH"} {
		v := history(t, 127)
		v.Bars["GLD"][120].Close = money.Int(110)
		v.Bars["SMH"][120].Close = money.Int(110)
		v.Bars["QQQ"][119].Close = money.Int(80)
		v.Bars["QQQ"][120].Close = money.Int(120)
		v.Bars["SPY"][0].Close = money.Int(1)
		v.Bars["SPY"][120].Close = money.Int(130)
		if winner == "SMH" {
			v.Bars["SMH"][0].Close = money.MustParse("99.999999999999999999")
		}
		for i := 122; i <= 126; i++ {
			v.Bars["GLD"][i].Open = money.Int(113)
			v.Bars["SMH"][i].Open = money.Int(89)
		}
		books, err := SimulateLowVol(v, v.AsOf)
		if err != nil || len(books) != 6 {
			t.Fatal(err)
		}
		replay, err := barbell500.ReplayWithLowVol(sharedLowVolTape(v, false), sharedLowVolTape(v, true), barbell500.Audit)
		if err != nil || len(replay.Runs) != 3 {
			t.Fatal(err)
		}
		for j, run := range replay.Runs {
			b := books[j]
			buy, sell := b.Decisions[0], b.Decisions[1]
			if buy.Target != winner || buy.Held != winner || sell.Held != "" || run.Sides != [2]int{2, 0} || run.Fees[0] != buy.Fees.Add(sell.Fees) {
				t.Fatalf("%s tier %d: %+v %+v", winner, j, b, run)
			}
			// Inactive crypto and the reserve retain exactly $275.
			drift := run.Final.Sub(money.Int(275)).Sub(b.Equity)
			if !drift.IsZero() || drift.Fixed(6) != "0.000000" {
				t.Fatalf("%s drift %s", winner, drift)
			}
		}
	}
}

func TestLowVolAccounting(t *testing.T) {
	v := history(t, 137)
	v.Bars["GLD"][120].Close = money.Int(110)
	v.Bars["GLD"][121].Open = money.Int(127)
	v.Bars["GLD"][125].Close = money.Int(108)
	v.Bars["GLD"][130].Close = money.Int(95)
	v.Bars["GLD"][131].Open = money.Int(151)
	v.Bars["XLE"][130].Close = money.Int(123)
	v.Bars["XLE"][131].Open = money.Int(90)
	v.Bars["XLE"][136].Open = money.Int(112)
	books, err := SimulateLowVol(v, v.AsOf)
	if err != nil || len(books) != 6 {
		t.Fatal(err)
	}
	for i, b := range books {
		if b.Sleeve != money.Int(int64(225*(i/3+1))) || b.BPS != int64(5*(i%3+1)) || len(b.Decisions) != 4 {
			t.Fatal(b)
		}
		a, hold, rotate, exit := b.Decisions[0], b.Decisions[1], b.Decisions[2], b.Decisions[3]
		if a.Held != "GLD" || a.Bought != a.Shares.Mul(money.Int(127)) || hold.Shares != a.Shares || !hold.Bought.IsZero() || !hold.Sold.IsZero() ||
			rotate.Held != "XLE" || rotate.Sold != a.Shares.Mul(money.Int(151)) || rotate.Bought != rotate.Shares.Mul(money.Int(90)) || rotate.Cash.Sign() <= 0 ||
			exit.Held != "" || !exit.Shares.IsZero() || exit.Sold != rotate.Shares.Mul(money.Int(112)) || b.Equity != exit.Cash {
			t.Fatal(b)
		}
		cash := b.Sleeve
		for j, d := range b.Decisions {
			signal := 120 + 5*j
			if d.Signal != v.Bars["SPY"][signal].At || d.Execution == nil || *d.Execution != v.Bars["SPY"][signal+1].At ||
				d.Fees != d.Sold.Add(d.Bought).Mul(money.Int(b.BPS)).Quo(money.Int(10000)) ||
				cash.Add(d.Sold) != d.Cash.Add(d.Bought).Add(d.Fees) || d.Cash.Sign() < 0 {
				t.Fatal(d)
			}
			cash = d.Cash
		}
	}
	// A small sale must still liquidate. Only the larger sleeve can re-enter.
	v.Bars["GLD"][131].Open = money.Int(40)
	books, err = SimulateLowVol(v, v.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range books {
		d := b.Decisions[2]
		if d.Sold.Sign() <= 0 || d.Target != "XLE" || b.Sleeve == money.Int(225) && (d.Held != "" || !d.Bought.IsZero() || d.Cash.Sign() <= 0) ||
			b.Sleeve == money.Int(450) && d.Held != "XLE" {
			t.Fatal(d)
		}
	}
}

func TestLowVolPendingAndValidation(t *testing.T) {
	for _, n := range []int{120, 121, 122} {
		v := history(t, n)
		v.Bars["QQQ"][0].Close = money.Int(90) // gain with zero variance
		if n >= 121 {
			v.Bars["TLT"][120].Close = money.Int(105)
		}
		books, err := SimulateLowVol(v, v.AsOf)
		if err != nil || len(books) != 6 {
			t.Fatal(err)
		}
		for _, b := range books {
			if n == 120 {
				if len(b.Decisions) != 0 || b.Equity != b.Sleeve {
					t.Fatal(b)
				}
				continue
			}
			d := b.Decisions[0]
			if d.Target != "TLT" || n == 121 && (d.Execution != nil || d.Held != "" || b.Equity != b.Sleeve) || n == 122 && (d.Held != "TLT" || d.Execution == nil || b.Equity != d.Shares.Mul(money.Int(100))) {
				t.Fatal(d)
			}
		}
	}
	for _, mutate := range []func(*Tape){
		func(v *Tape) { v.Tier3Locked = false },
		func(v *Tape) { v.Route = "other" },
		func(v *Tape) { v.Calendar = "other" },
		func(v *Tape) { v.AsOf = v.AsOf.Add(time.Second) },
		func(v *Tape) { delete(v.Bars, "SPY") },
		func(v *Tape) { v.Bars["GLD"][99].Close = money.Int(0) },
		func(v *Tape) { v.Bars["XLE"][121].Open = money.Int(-1) },
		func(v *Tape) { v.Bars["SMH"][50].At = v.Bars["SMH"][49].At },
	} {
		v := history(t, 122)
		now := v.AsOf
		mutate(&v)
		if b, err := SimulateLowVol(v, now); err == nil || b != nil {
			t.Fatal("invalid tape produced books")
		}
	}
}
