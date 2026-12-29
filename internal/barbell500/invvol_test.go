package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestInvVolSplitFractionBoundaries(t *testing.T) {
	t.Parallel()
	d := money.MustParse
	for _, tc := range [][3]string{
		{"0", "0", "225"}, {"1", "0", "150"}, {"0", "1", "300"},
		{"4", "9", "270"}, {"4", "4", "225"}, {"1", "100", "300"}, {"100", "1", "150"},
		{"1", "2", "263.60"}, {"1.00000000000000000000000000000000000000000000000001", "1", "224.99"},
	} {
		got := invSplit(d(tc[0]), d(tc[1]))
		if got[0] != d(tc[2]) || got[0].Add(got[1]) != money.Int(450) {
			t.Fatal(tc, got)
		}
	}
	marks := make([]money.Decimal, 22)
	for i := range marks {
		marks[i] = capUSD
	}
	marks[20] = money.Int(300)
	marks[21] = money.Int(999)
	if invVariance(marks[:21]) != money.Int(19).Quo(money.Int(9)) ||
		invVariance(marks) == invVariance(marks[:21]) {
		t.Fatal("incorrect completed control returns")
	}
}

func invFixture() invBooks {
	p := func(name string, spot bool) panel {
		return panel{spot: spot, rows: map[string][]bar{name: {{open: one}, {open: one}, {open: one}}}}
	}
	return invPair(p("GLD", false), p("ETH/USD", true), 1)
}

func TestInvVolTransferAndBuyFloors(t *testing.T) {
	t.Parallel()
	ix := [2]int{1, 1}
	targets := [2]string{"GLD", "ETH/USD"}
	for _, etf := range []int64{150, 300} {
		books := invFixture()
		limits := invLimits{money.Int(etf), money.Int(450 - etf)}
		if err := books.execute(ix, targets, limits, true); err != nil {
			t.Fatal(err)
		}
		for i, b := range books {
			if b.mark.Add(b.fees) != limits[i] {
				t.Fatal("incorrect cash transfer", i, b.mark)
			}
			if i == 1 && etf == 300 {
				if b.held != "" || !b.units.IsZero() || b.sides != 0 || b.cash != money.Int(150) {
					t.Fatal("fee-inclusive $150 funded a crypto position")
				}
			} else if b.held != targets[i] || b.units != limits[i].Quo(one.Add(b.buy)) || !b.cash.IsZero() {
				t.Fatal("wrong fee-inclusive sizing", i, b.units)
			}
		}
		// A recovered cap does not retry a missed signal.
		if err := books.execute([2]int{2, 2}, [2]string{}, invLimits{capUSD, capUSD}, true); err != nil {
			t.Fatal(err)
		}
		if books[1].held != "" || etf == 300 && books[1].sides != 0 || books[0].held != "" ||
			books[0].cash.Add(books[1].cash).Add(books[0].fees).Add(books[1].fees) != money.Int(450) {
			t.Fatal("unfunded entry or cash leakage")
		}
	}
	books := invFixture()
	books[0].held, books[0].units, books[0].cash = "GLD", money.Int(170), money.Int(10)
	books[1].cash = money.Int(280)
	if err := books.execute(ix, targets, invLimits{money.Int(150), money.Int(300)}, true); err != nil {
		t.Fatal(err)
	}
	if !books[0].cash.IsZero() || !books[1].cash.IsZero() || books[0].units != money.Int(170) ||
		books[1].units != money.Int(290).Quo(one.Add(books[1].buy)) ||
		books.equity(ix).Add(books[1].fees) != money.Int(510) {
		t.Fatal("spent reserve or sold inside band")
	}
}

func TestInvVolDriftAndDeadbands(t *testing.T) {
	t.Parallel()
	targets := [2]string{"GLD", "ETH/USD"}
	equal := invLimits{capUSD, capUSD}
	for _, delta := range []int64{0, 1} {
		books := invFixture()
		for i, b := range books {
			b.held, b.units = targets[i], capUSD.Add(b.band).Add(money.Int(delta))
		}
		if err := books.execute([2]int{1, 1}, targets, equal, true); err != nil {
			t.Fatal(err)
		}
		for _, b := range books {
			if b.sides != int(delta) || delta == 1 && b.units != capUSD {
				t.Fatal("trim threshold", delta, b.units)
			}
			b.units = capUSD.Sub(b.floor).Sub(money.Int(delta))
		}
		if err := books.execute([2]int{2, 2}, targets, equal, true); err != nil {
			t.Fatal(err)
		}
		for _, b := range books {
			if b.sides != int(2*delta) || b.switches != 0 {
				t.Fatal("add floor", delta, b.sides)
			}
		}
	}
	books := invFixture()
	left := books[0]
	left.held, left.units = "GLD", money.Int(100)
	left.rows["GLD"][1].open = money.MustParse("2.10")
	left.rows["GLD"][2].open = money.MustParse("2.70")
	limits := invLimits{money.Int(150), money.Int(300)}
	for i := 1; i <= 2; i++ {
		if err := books.execute([2]int{i, i}, [2]string{"GLD", ""}, limits, true); err != nil {
			t.Fatal(err)
		}
	}
	trim := money.Int(60).Add(money.Int(300).Quo(money.Int(7)))
	if left.sides != 2 || left.fees != trim.Mul(left.sell) || left.value(2).Sub(left.cash) != money.Int(150) {
		t.Fatal("unchanged cap did not trim drift")
	}
}

func TestInvVolFreezeCarriesAndExits(t *testing.T) {
	t.Parallel()
	books := invFixture()
	limits := invLimits{money.Int(150), money.Int(300)}
	left, right := books[0], books[1]
	left.held, left.units = "GLD", money.Int(200)
	left.mark = left.value(1)
	right.held, right.units = "ETH/USD", money.Int(100)
	if err := books.execute([2]int{-1, 1}, [2]string{"", "ETH/USD"}, limits, false); err != nil {
		t.Fatal(err)
	}
	if left.mark != money.Int(425) || left.held != "GLD" || right.units != money.Int(100) {
		t.Fatal("closed ETF or frozen add")
	}
	if err := books.execute([2]int{1, 2}, [2]string{"GLD", ""}, limits, false); err != nil {
		t.Fatal(err)
	}
	if left.units != money.Int(200) || left.cash != capUSD || right.held != "" || right.sides != 1 {
		t.Fatal("frozen resize blocked normal exit")
	}
}

func TestInvVolInvalidOrStranded(t *testing.T) {
	t.Parallel()
	e, c := synthetic(false), synthetic(true)
	reject := func(mode Mode) {
		t.Helper()
		if r, err := ReplayWithInvVol(e, c, mode); err == nil || len(r.Runs) != 0 {
			t.Fatal("partial result")
		}
	}
	reject(Mode(99))
	e.Tier3Locked = false
	reject(Audit)
	e.Tier3Locked = true
	c.Source = "coinbase"
	reject(Audit)
	c.Source = "synthetic"
	c.Sessions[1]++
	reject(Audit)
	c.Sessions[1]--
	i := slices.Index(e.Sessions, int64(start+day))
	e.Bars["GLD"][i+1][0] = "1"
	reject(Audit)
	reject(EnforceBreaker)
}

// Thursday is day 18. A Friday high is carried across the weekend.
// At Monday's common open the only nonzero control variance is GLD's.
// A drawdown on either side of the weekend must veto the $150 trim.
func TestInvVolControlWindowAndFreeze(t *testing.T) {
	t.Parallel()
	etf, crypto := synthetic(false), synthetic(true)
	for _, tape := range []Tape{etf, crypto} {
		for _, rows := range tape.Bars {
			for _, row := range rows {
				row[0], row[1] = "100", "100"
			}
		}
	}
	thu := slices.Index(etf.Sessions, int64(start+18*day))
	gld := etf.Bars["GLD"]
	gld[thu-1][1], gld[thu][1], gld[thu+1][1] = "101", "102", "102"
	gld[thu+2] = []string{"110", "99"}
	gld[thu+3][0] = "120"
	for _, friday := range []string{"110", "90", "120"} {
		gld[thu+1][0] = friday
		got, err := ReplayWithInvVol(etf, crypto, Audit)
		if err != nil || len(got.Runs) != 3 {
			t.Fatal(err)
		}
		for _, r := range got.Runs {
			rate := money.Int(5 * r.Stress).Quo(money.Int(10000))
			entry := capUSD.Quo(one.Add(rate))
			units := entry.Quo(money.Int(100))
			var trim money.Decimal
			sides := 2
			if friday == "110" {
				trim = units.Mul(money.Int(110)).Sub(money.Int(150))
				units = money.Int(150).Quo(money.Int(110))
				sides++
			}
			sold := trim.Add(units.Mul(money.Int(120)))
			want := money.Int(275).Add(sold.Mul(one.Sub(rate)))
			if r.Final != want || r.Fees[0] != entry.Add(sold).Mul(rate) || r.Sides != [2]int{sides, 0} ||
				r.Switches != [2]int{2, 0} || r.Halted || r.Dust != 0 {
				t.Fatal(friday, r)
			}
		}
	}
}
