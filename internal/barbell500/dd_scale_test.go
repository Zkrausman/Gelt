//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

// Enter the test with one unit at the previous $240 high. A concurrent
// account high allows the real InvVol control to seek $300 of crypto.
func ddFixture(t *testing.T) (*ddAccount, overlayMarket) {
	t.Helper()
	etf, crypto := conjunctionFixture()
	e, err := parse(etf, false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := parse(crypto, true)
	if err != nil {
		t.Fatal(err)
	}
	c.volCap = true
	j := e.index[start+day]
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(etf.Sessions))}
	for k := j; k < j+10; k++ {
		plan.symbols[k] = "GLD"
	}
	m := overlayMarket{first: -1, e: e, c: c, dates: crypto.Sessions, policy: pathPolicy{defense: &plan, window: 20}}
	a := newDDAccount(m, ddRules[2], 1)
	a.peak = money.Int(240)
	b := a.lead[0]
	b.held, b.units, b.entered, b.mark, b.cash = "GLD", one, j-1, a.peak, money.Decimal{}
	b.rows["GLD"][j-1].open = a.peak
	b.rows["GLD"][j].open = money.MustParse("225.60")
	a.audit.Final = a.audit.high
	for k := range 21 {
		a.ctrl.marks[0] = append(a.ctrl.marks[0], money.Int(int64(225+k)))
		a.ctrl.marks[1] = append(a.ctrl.marks[1], capUSD)
	}
	return a, m
}

func TestDDScaleExactTrim(t *testing.T) {
	t.Parallel()
	a, m := ddFixture(t)
	j := m.e.index[start+day]
	if err := a.advanceDD(m, 1, [2]int{j, 1}); err != nil {
		t.Fatal(err)
	}
	b, c := a.lead[0], a.lead[1]
	sale := money.MustParse("113.10")
	fee := sale.Mul(money.MustParse("0.0005"))
	if !a.reduced || a.episodes != 1 || a.trims != 1 || a.restores != 0 || b.held != "GLD" ||
		b.switches != 0 || b.sides != 1 || b.units.Mul(b.rows["GLD"][j].open) != money.MustParse("112.50") ||
		b.fees != fee || b.cash != sale.Sub(fee) || b.mark != money.MustParse("225.60").Sub(fee) {
		t.Fatal("continuing ETF did not trim exactly", b.units, b.cash, b.mark, b.fees)
	}
	if a.limits[1] != money.Int(300) || c.cash != capUSD || c.mark != capUSD || c.held != "" ||
		a.audit.Final != money.Int(50).Add(b.mark).Add(c.mark) || a.peak != money.Int(240) {
		t.Fatal("proceeds escaped the ETF sleeve", a.limits, c.cash, a.audit.Final)
	}
	// Another eligible resize during the episode must still leave the
	// released cash alone, even with a fresh crypto target.
	b.rows["GLD"][j+1].open = b.rows["GLD"][j].open
	books, down, err := a.project([2]int{j + 1, 2}, [2]string{"GLD", "BTC/USD"}, true)
	if err != nil || !down || books[0].cash != b.cash || books[1].held != "BTC/USD" ||
		books[1].mark.Add(books[1].fees) != capUSD {
		t.Fatal("later transfer", err)
	}
}

func TestDDScaleThresholds(t *testing.T) {
	t.Parallel()
	if ddRules != [4]ddRule{{"control_capped_core", 0}, {"dd_04", 4}, {"dd_06", 6}, {"dd_08", 8}} {
		t.Fatal(ddRules)
	}
	a, m := ddFixture(t)
	j := m.e.index[start+day]
	for _, r := range ddRules {
		a.rule = r
		boundary := a.peak.Mul(money.Int(100 - r.Percent)).Quo(money.Int(100))
		for _, extra := range []money.Decimal{{}, money.MustParse("0.000000000000000001")} {
			m.e.rows["GLD"][j].open = boundary.Add(extra)
			_, down, err := a.project([2]int{j, 1}, [2]string{"GLD", ""}, false)
			if err != nil || down != (r.Percent > 0 && extra.IsZero()) {
				t.Fatal(r, extra, down, err)
			}
		}
	}
}

func TestDDScaleFloorAndIdle(t *testing.T) {
	t.Parallel()
	a, m := ddFixture(t)
	j := m.e.index[start+day]
	b, c := a.lead[0], a.lead[1]
	b.cash = money.MustParse("100.049999999999999999")
	b.held, b.units, b.mark = "", money.Decimal{}, b.cash
	c.cash, c.mark = money.Int(360), money.Int(360)
	m.e.rows["SPY"][j-1].close = money.Int(150)
	m.e.rows["GLD"][j].open = money.Int(999)
	m.e.rows["GLD"][j+1].open = money.Int(9999)
	for k := range 2 {
		if err := a.advanceDD(m, 1+k, [2]int{j + k, 1 + k}); err != nil {
			t.Fatal(err)
		}
		if !a.reduced || a.episodes != 1 || a.restores != 0 || a.refused != k+1 ||
			a.peak != money.Int(240) || a.lead[0].mark != b.cash || a.lead[0].sides != 0 || a.lead[0].held != "" {
			t.Fatal("idle cash changed or restored", a.lead[0].mark, a.peak)
		}
	}
	a.lead[0].cash = money.MustParse("100.05")
	books, down, err := a.project([2]int{j + 2, 3}, [2]string{"GLD", ""}, false)
	if err != nil || !down || books[0].mark != money.Int(100) || books[0].held != "GLD" {
		t.Fatal("exact funded floor", err)
	}
}

func TestDDScaleRestore(t *testing.T) {
	t.Parallel()
	a, m := ddFixture(t)
	j := m.e.index[start+day]
	a.reduced = true
	b := a.lead[0]
	b.cash = money.Int(130)
	// Prior SPY equals its mean. Today's close cannot rescue the decision.
	m.e.rows["SPY"][j].close = money.Int(150)
	for _, tc := range []struct {
		offset int
		price  string
		down   bool
	}{
		{0, "111", true}, {1, "110", true}, {1, "110.01", true}, {1, "111", false},
	} {
		k := j + tc.offset
		m.e.rows["GLD"][k].open = money.MustParse(tc.price)
		next, down, err := a.project([2]int{k, 1}, [2]string{"GLD", ""}, false)
		if err != nil || down != tc.down || !down && (next[0].mark.Cmp(a.peak) <= 0 || next[0].mark.Sub(next[0].cash) != capUSD) {
			t.Fatal(tc, down, err)
		}
	}
	// A high while SPY is weak still ratchets the actual peak. A tie
	// when SPY clears cannot restore. A subsequent higher mark can.
	m.e.rows["SPY"][j+1].close = money.Int(151)
	for k, price := range []int64{111, 111, 112} {
		m.e.rows["GLD"][j+k].open = money.Int(price)
		if err := a.advanceDD(m, k+1, [2]int{j + k, k + 1}); err != nil {
			t.Fatal(err)
		}
		if a.reduced != (k < 2) || a.peak.Cmp(money.Int(241)) < 0 {
			t.Fatal(k, a.peak, a.reduced)
		}
	}
	if a.restores != 1 {
		t.Fatal(a.restores)
	}
}

func TestDDScaleCashExitAndBreaker(t *testing.T) {
	t.Parallel()
	for _, price := range []string{"225.60", "150", "150.01"} {
		a, m := ddFixture(t)
		j := m.e.index[start+day]
		m.e.rows["GLD"][j].open = money.MustParse(price)
		if price == "225.60" {
			m.policy.defense.symbols[j] = "" // mandatory SPY exit
		}
		if err := a.advanceDD(m, 1, [2]int{j, 1}); err != nil {
			t.Fatal(err)
		}
		if a.lead[0].held != "" || a.lead[0].sides != 1 || a.peak != money.Int(240) ||
			a.audit.Halted != (price != "225.60") || a.trims != 0 {
			t.Fatal(price, a.audit, a.trims)
		}
	}
}

func TestDDScaleScreen(t *testing.T) {
	t.Parallel()
	etf, crypto := conjunctionFixture()
	tapes := [3]Tape{etf, crypto, crypto}
	for k, tape := range tapes {
		for _, ts := range []int64{end, end + day} {
			bad := tapes
			bad[k].Sessions = slices.Clone(tape.Sessions)
			bad[k].Sessions[len(tape.Sessions)-1] = ts
			if out, err := ddScreen(bad, nil); err != errCutoff || len(out.Rows) != 0 {
				t.Fatal(k, err)
			}
		}
	}
	first, _ := slices.BinarySearch(etf.Sessions, int64(bearStart))
	for _, j := range []int{first, slices.Index(etf.Sessions, int64(start+day))} {
		etf.Bars["GLD"][j-1][1], etf.Bars["GLD"][j+1][0] = "110", "99"
	}
	report, err := ddScreen(tapes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Synthetic || !report.Locked || !report.EnforceBreaker || report.Holdout ||
		report.Route != Route || report.Status != "NOT_QUALIFIED" || report.Width != 4 ||
		len(report.Rows) != 36 || len(report.Concordance) != 9 {
		t.Fatal("incomplete or unsafe")
	}
	for i, row := range report.Rows {
		if row.ID != ddRules[i%4].ID || row.Stress != int64(i/4%3+1) ||
			row.Venue != []string{"etf_only", "coinbase", "alpaca"}[i/12] ||
			row.Episodes != 0 || row.Metrics.Switches != 2 || row.Delta.Net != "0" || row.Delta.DD != "0" ||
			row.Delta.Fees != "0" || row.Delta.Switches != 0 {
			t.Fatal(i, row)
		}
	}
	for _, p := range report.Concordance {
		if !p.Net || !p.DD {
			t.Fatal("identical venue disagreement", p)
		}
	}
}

func TestDDScaleDefense(t *testing.T) {
	t.Parallel()
	tape, _ := signedFixture()
	j, _ := slices.BinarySearch(tape.Sessions, int64(bearStart))
	for _, symbol := range []string{"QQQ", "SMH", "XLE", "GLD", "TLT"} {
		tape.Bars[symbol][j-1][1] = "110"
		e, err := parse(tape, false)
		if err != nil {
			t.Fatal(err)
		}
		plan := planDefense(e, tape.Sessions[:j+1], cappedCore)
		want := symbol
		if symbol != "GLD" && symbol != "TLT" {
			want = ""
		}
		if plan.symbols[j] != want {
			t.Fatal(symbol, plan.symbols[j])
		}
		tape.Bars[symbol][j-1][1] = "100"
	}
}
