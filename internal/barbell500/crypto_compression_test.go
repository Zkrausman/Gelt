//go:build legacy_batches

package barbell500

import (
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"testing"

	"gelt/internal/money"
)

func compressionBars(n int) []bar {
	rows := make([]bar, n)
	for i := range rows {
		rows[i] = bar{money.Int(100), money.Int(100)}
	}
	return rows
}

func TestCompressionSqueeze(t *testing.T) {
	t.Parallel()
	// Matched positive and negative returns have zero mean in both
	// samples. At 9%, the sums of squared percentage moves are 18 and
	// 192, so (18/10)/(192/60) is exactly 9/16.
	for _, v := range []string{"8.999999999999999", "9", "9.000000000000001"} {
		rows := compressionBars(61)
		for k, x := range []string{v, "2", "1", "1", "3"} {
			j := 1 + 2*k
			if k == 4 {
				j = 59
			}
			move := money.MustParse(x).Quo(money.Int(100))
			rows[j].close = rows[j-1].close.Mul(one.Add(move))
			for i := j + 1; i < len(rows); i++ {
				rows[i].close = rows[j].close.Mul(one.Sub(move))
			}
		}
		if compressed(rows) != (v == "9.000000000000001") {
			t.Fatal("strict volatility threshold", v)
		}
	}
	rows := compressionBars(61)
	rows[0].close = money.Int(50)
	rows[60].close = money.Int(101)
	if !squeezeBreakout.score(rows[:60]).IsZero() || squeezeBreakout.score(rows) != money.MustParse("1.01") {
		t.Fatal("first valid squeeze")
	}
	rows[40].close = money.Int(101)
	if !squeezeBreakout.score(rows).IsZero() {
		t.Fatal("tied high")
	}
	rows[40].close, rows[0].close = money.Int(100), money.Int(100)
	if !squeezeBreakout.score(rows).IsZero() {
		t.Fatal("breakout without compression")
	}
}

func TestCompressionTrendAndConfirmation(t *testing.T) {
	t.Parallel()
	rows := compressionBars(200)
	rows[0].close = money.Int(299)
	rows[199].close = money.Int(101)
	if !trendBreakout.score(rows).IsZero() || !trendBreakout.score(rows[1:]).IsZero() {
		t.Fatal("SMA equality or missing history")
	}
	rows[0].close = money.MustParse("298.999999999999999999")
	if trendBreakout.score(rows) != money.MustParse("1.01") {
		t.Fatal("strictly over mean")
	}
	rows[179].close = money.Int(101)
	rows[0].close = money.Int(100)
	if !trendBreakout.score(rows).IsZero() {
		t.Fatal("SMA alone is insufficient")
	}
	btc, eth := compressionBars(24), compressionBars(24)
	c := panel{rows: map[string][]bar{"BTC/USD": btc, "ETH/USD": eth}}
	for _, rows := range c.rows {
		rows[20].close, rows[21].close = money.Int(105), money.Int(102)
		rows[22].close = money.Int(1)
	}
	p := pathPolicy{}
	if dualConfirm.choose(p, c, 21, "") != "" || dualConfirm.choose(p, c, 22, "") != "BTC/USD" {
		t.Fatal("confirmation level, tie or future close")
	}
	eth[21].close = money.Int(103)
	if dualConfirm.choose(p, c, 22, "") != "ETH/USD" {
		t.Fatal("strongest eligible breakout")
	}
	for _, i := range []int{20, 21} {
		old := btc[i].close
		btc[i].close = money.Int(100)
		if !dualConfirm.score(btc[:22]).IsZero() {
			t.Fatal("confirmation tied", i)
		}
		btc[i].close = old
	}
	for _, r := range compressionRules[1:] {
		btc[22].close = money.Int(100)
		if r.choose(p, c, 23, "BTC/USD") != "BTC/USD" {
			t.Fatal("low equality", r)
		}
		btc[22].close = money.MustParse("99.999999999999999999")
		if r.choose(p, c, 23, "BTC/USD") != "" {
			t.Fatal("breakdown", r)
		}
	}
}

func TestCompressionPreemption(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ gross, high string }{
		{"150", "500"},    // exactly $425
		{"150.10", "500"}, // next ETF entry fee would breach
		{"235", "600"},    // exactly 15% off peak
	} {
		c := panel{spot: true, rows: map[string][]bar{"BTC/USD": compressionBars(3)}}
		e := panel{rows: map[string][]bar{"GLD": compressionBars(3)}}
		books := invPair(e, c, 1)
		b := books[1]
		invBuy(b, 0, "BTC/USD", capUSD)
		gross := money.MustParse(test.gross)
		c.rows["BTC/USD"][1].open = gross.Quo(b.units)
		a := audit{high: money.MustParse(test.high)}
		targets := [2]string{"GLD", "BTC/USD"}
		for i := 1; i <= 2; i++ {
			err := compressionOpen(books, &a, start+int64(i)*day, [2]int{i, i}, targets)
			want := money.Int(275).Add(gross.Mul(money.MustParse("0.9975")))
			if err != nil || !a.Halted || a.Final != want || books[0].sides != 0 || b.sides != 2 || b.held != "" {
				t.Fatal(test, i, a.Final, err)
			}
		}
	}
}

func TestCompressionFloorAndDust(t *testing.T) {
	t.Parallel()
	c := panel{spot: true, rows: map[string][]bar{"BTC/USD": compressionBars(2)}}
	for _, gross := range []string{"9.999999999999999999", "10"} {
		books := invPair(panel{}, c, 1)
		b := books[1]
		limit := money.Int(150).Mul(one.Add(b.buy))
		invBuy(b, 0, "BTC/USD", limit.Sub(money.MustParse("0.000000000000000001")))
		if b.sides != 0 {
			t.Fatal("accepted sub-floor entry")
		}
		invBuy(b, 0, "BTC/USD", limit)
		if b.units != money.MustParse("1.5") || b.fees != money.MustParse("0.375") {
			t.Fatal("funded entry at floor", b.units, b.fees)
		}
		c.rows["BTC/USD"][1].open = money.MustParse(gross).Quo(b.units)
		err := compressionOpen(books, &audit{high: money.Int(500)}, end-day, [2]int{-1, 1}, [2]string{})
		if (err == nil) != (gross == "10") {
			t.Fatal(gross, err)
		}
	}
}

func TestCompressionControlAndScreen(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	j := slices.Index(e.Sessions, int64(start+65*day))
	e.Bars["QQQ"][j-1][1] = "110" // veto at equality
	e.Bars["QQQ"][j+1][1], e.Bars["SPY"][j+1][1] = "111", "101"
	e.Bars["QQQ"][j+3][0] = "105"
	want, err := defenseReplay(cappedCore, "fixed_25bp")(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	report, err := compressionScreen([3]Tape{e, c, c}, nil)
	if err != nil || report.Width != 4 || len(report.Rows) != 24 || !report.Synthetic || report.Holdout ||
		!report.Locked || !report.EnforceBreaker || report.Status != "NOT_QUALIFIED" || report.Route != Route {
		t.Fatal("invalid screen", err)
	}
	for k, x := range report.Rows {
		tier := k / 4 % 3
		if x.ID != compressionRules[k%4] || x.Stress != int64(tier+1) || x.Days != 921 || x.Venue != [2]string{"coinbase", "alpaca"}[k/12] {
			t.Fatal("unexpected row", k, x)
		}
		if x.ID != compressionControl {
			continue
		}
		r := want.Runs[tier]
		if r.Sides != [2]int{2, 2} || x.RoundTrips != 1 || x.Trips != 0 || x.Pearson == nil || *x.Pearson != "1.000000000" ||
			x.DSR == nil || x.Calmar == nil {
			t.Fatal("control mismatch", k, x, r)
		}
		calmar, _ := overlayCalmar(r.Final, r.MaxDD, 921)
		checkCompressionWire(t, x, map[string]money.Decimal{
			"crypto_fees_usd": r.Fees[1], "etf_fees_usd": r.Fees[0],
			"net_pct":    r.Final.Quo(money.Int(500)).Sub(one).Mul(money.Int(100)),
			"max_dd_pct": r.MaxDD.Mul(money.Int(100)), "calmar": calmar,
		})
	}
}

func TestCompressionCutoffAndGaps(t *testing.T) {
	t.Parallel()
	for k := range 3 {
		e, c := signedFixture()
		tapes := [3]Tape{e, c, synthetic(true)}
		ts := tapes[k].Sessions
		last := len(ts) - 1
		for _, v := range []int64{end, end + day, ts[last-1], ts[last-2]} {
			ts[last] = v
			got, err := compressionScreen(tapes, nil)
			if err == nil || len(got.Rows) != 0 || v >= end && !errors.Is(err, errCutoff) {
				t.Fatal(k, v, err)
			}
		}
		ts[last] = end - day
		for s, rows := range tapes[k].Bars {
			tapes[k].Bars[s] = rows[:len(rows)-1]
			break
		}
		if _, err := compressionScreen(tapes, nil); err == nil {
			t.Fatal("missing bar", k)
		}
	}
}

func TestCompressionLocalDSR(t *testing.T) {
	t.Parallel()
	m := &crisisMoments{kurtosis: 3}
	got := compressionDSR([4]*crisisMoments{m, m, m, nil}, 921)
	if got[0] == nil || *got[0] != "0.146371601" || got[3] != nil {
		t.Fatal("N must include the unscorable fourth rule", got)
	}
}

func checkCompressionWire(t *testing.T, x compressionRow, want map[string]money.Decimal) {
	t.Helper()
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(x.Exact) != len(want) {
		t.Fatal("missing metrics")
	}
	for key, d := range want {
		var field money.WireDecimal
		q, ok := new(big.Rat).SetString(d.String())
		if !ok || json.Unmarshal(fields[key], &field) != nil || field.String() != q.FloatString(12) ||
			x.Exact[key] != [2]string{q.Num().String(), q.Denom().String()} {
			t.Fatal("decimal or exact value mismatch", key, field, x.Exact[key])
		}
	}
}

func TestCompressionWire(t *testing.T) {
	t.Parallel()
	x := compressionRow{Days: 921}
	third := one.Quo(money.Int(3))
	if err := x.display(Run{Final: money.Int(500), Fees: [2]money.Decimal{one, third}}); err != nil || x.Calmar != nil {
		t.Fatal("zero drawdown", err)
	}
	checkCompressionWire(t, x, map[string]money.Decimal{"crypto_fees_usd": third, "etf_fees_usd": one, "net_pct": {}, "max_dd_pct": {}})
}
