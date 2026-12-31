package etfshadow

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func expandedFixture(n int) ExpandedFixture {
	f := ExpandedFixture{Source: "synthetic", Route: Route, Tier3Locked: true, Bars: map[string][]ExpandedBar{}}
	for _, s := range ExpandedGICSSymbols() {
		day := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
		for len(f.Bars[s]) < n {
			if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
				f.Bars[s] = append(f.Bars[s], ExpandedBar{
					Bar:  Bar{At: day, Open: money.Int(100), Close: money.Int(100)},
					High: money.Int(300), Low: money.Int(1),
				})
			}
			day = day.AddDate(0, 0, 1)
		}
	}
	return f
}

func runExpanded(t *testing.T, f ExpandedFixture) ExpandedBook {
	t.Helper()
	b, err := SimulateExpandedLowVol(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Decisions) != len(f.Bars["SPY"])-199 || b.Sleeve != money.Int(225) ||
		b.Reserve != money.Int(50) || b.Breaker != money.Int(425) || b.BPS != 10 ||
		!b.Tier3Locked || b.Route != Route || b.Status != "NOT_QUALIFIED" {
		t.Fatal(b)
	}
	cash := b.Sleeve
	for _, d := range b.Decisions {
		if d.Bought.Cmp(b.Sleeve) > 0 || d.Cash.Sign() < 0 || d.Shares.Sign() < 0 ||
			cash.Add(d.Sold).Sub(d.Bought).Sub(d.Fees) != d.Cash ||
			d.Fees.Mul(money.Int(1000)) != d.Sold.Add(d.Bought) {
			t.Fatalf("unfunded or mispriced fill: %+v", d)
		}
		cash = d.Cash
	}
	return b
}

func TestExpandedCausal(t *testing.T) {
	want := []string{"XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY", "GLD", "IEF", "TLT", "BIL", "SGOV", "SPY"}
	if !slices.Equal(ExpandedGICSSymbols(), want) || !slices.Equal(Symbols(), []string{"GLD", "QQQ", "SMH", "TLT", "XLE", "SPY"}) {
		t.Fatal("universe changed")
	}
	f := expandedFixture(204)
	for _, s := range []string{"SPY", "XLK", "IEF", "SGOV", "BIL"} {
		f.Bars[s][199].Close = money.Int(110)
	}
	f.Bars["IEF"][200].Open = money.Int(90)
	b := runExpanded(t, f)
	d := b.Decisions[0]
	if d.Target != "IEF" || d.Held != "IEF" || d.Veto || d.Signal != f.Bars["SPY"][199].At ||
		d.Execution == nil || *d.Execution != f.Bars["SPY"][200].At || d.Shares.Mul(money.Int(90)) != d.Bought ||
		d.Bought.Add(d.Fees) != b.Sleeve || !reflect.DeepEqual(b, runExpanded(t, f)) {
		t.Fatal(d)
	}
	// At i+1 only the open can affect the fill. Change the next close
	// and everything later, even on the reference series.
	for _, rows := range f.Bars {
		rows[200].Close = money.Int(101)
		for j := 201; j < len(rows); j++ {
			rows[j].Open, rows[j].Close = money.Int(111), money.Int(112)
		}
	}
	if !reflect.DeepEqual(d, runExpanded(t, f).Decisions[0]) {
		t.Fatal("future close changed an earlier fill")
	}
	f.Bars["IEF"][200].Open = money.Int(99)
	if next := runExpanded(t, f).Decisions[0]; next.Target != d.Target || next.Shares == d.Shares {
		t.Fatal("open must change shares only", next)
	}
	for s, rows := range f.Bars {
		f.Bars[s] = rows[:200]
	}
	if pending := runExpanded(t, f).Decisions[0]; pending.Execution != nil || pending.Target != d.Target ||
		!pending.Bought.IsZero() || !pending.Fees.IsZero() || pending.Held != "" {
		t.Fatal(pending)
	}
}

func TestExpandedMinHoldAndVeto(t *testing.T) {
	f := expandedFixture(204)
	f.MinHold = 2
	for j := 199; j <= 201; j++ {
		f.Bars["SPY"][j].Close = money.Int(110)
	}
	f.Bars["XLB"][199].Close = money.Int(105)
	for j := 200; j <= 201; j++ {
		f.Bars["XLV"][j].Close = money.Int(110)
	}
	d := runExpanded(t, f).Decisions
	if d[0].Held != "XLB" || d[1].Held != "XLB" || !d[1].Fees.IsZero() || d[2].Held != "XLV" || d[2].Sold.IsZero() {
		t.Fatal(d)
	}
	f.Bars["SPY"][200].Close = money.Int(100)
	for _, park := range []string{"", "BIL", "SGOV"} {
		f.CashPark = park
		exit := runExpanded(t, f).Decisions[1]
		if !exit.Veto || exit.Held != park || exit.Target != park || exit.Sold != d[0].Bought ||
			exit.Bought.IsZero() != (park == "") || exit.Execution == nil || *exit.Execution != f.Bars["SPY"][201].At {
			t.Fatal(exit)
		}
	}
}

func TestExpandedParkRoundTrip(t *testing.T) {
	f := expandedFixture(203)
	f.Bars["SPY"][201].Close = money.Int(101)
	idle := runExpanded(t, f)
	if idle.Equity != money.Int(225) || !idle.Decisions[0].Veto {
		t.Fatal(idle)
	}
	for _, park := range []string{"BIL", "SGOV"} {
		f.CashPark = park
		b := runExpanded(t, f)
		open, stay, exit := b.Decisions[0], b.Decisions[1], b.Decisions[2]
		if open.Held != park || open.Fees.Sign() <= 0 || !stay.Fees.IsZero() ||
			exit.Veto || exit.Held != "" || exit.Fees != open.Fees || exit.Sold != open.Bought ||
			b.Equity != idle.Equity.Sub(open.Fees).Sub(exit.Fees) {
			t.Fatal(b)
		}
	}
}

func TestExpandedCapAndHalt(t *testing.T) {
	f := expandedFixture(204)
	f.CashPark = "BIL"
	f.Bars["XLC"][199].Close = money.Int(105)
	f.Bars["SPY"][199].Close = money.Int(110)
	f.Bars["XLC"][201].Open = money.Int(120)
	gain := runExpanded(t, f).Decisions[1]
	if gain.Held != "BIL" || gain.Cash.Sign() <= 0 || gain.Bought.Add(gain.Bought.Quo(money.Int(1000))) != money.Int(225) {
		t.Fatal(gain)
	}
	// The exit leaves just over $150 in the sleeve. A park buy fee
	// would push the account through $425, so only the sale can fill.
	f.Bars["XLC"][201].Open = money.MustParse("66.85")
	guard := runExpanded(t, f).Decisions[1]
	if !guard.Halted || !guard.Bought.IsZero() || guard.Sold.IsZero() || guard.Cash.Cmp(money.Int(150)) <= 0 || guard.Held != "" {
		t.Fatal(guard)
	}
	for _, tc := range []struct{ close, open int64 }{{100, 60}, {60, 100}, {150, 100}} {
		f.Bars["XLC"][200].Close = money.Int(tc.close)
		f.Bars["XLC"][201].Open = money.Int(tc.open)
		d := runExpanded(t, f).Decisions
		if d[1].Sold.Sign() <= 0 || d[1].Held != "" || !d[1].Halted || !d[1].Bought.IsZero() ||
			!d[2].Halted || d[2].Held != "" || !d[2].Fees.IsZero() {
			t.Fatal(tc, d)
		}
	}
}

func TestExpandedRejectsInvalidPanel(t *testing.T) {
	for name, corrupt := range map[string]func(*ExpandedFixture){
		"source":  func(f *ExpandedFixture) { f.Source = "history" },
		"route":   func(f *ExpandedFixture) { f.Route = "" },
		"lock":    func(f *ExpandedFixture) { f.Tier3Locked = false },
		"park":    func(f *ExpandedFixture) { f.CashPark = "SPY" },
		"hold":    func(f *ExpandedFixture) { f.MinHold = -1 },
		"missing": func(f *ExpandedFixture) { delete(f.Bars, "XLY") },
		"extra":   func(f *ExpandedFixture) { f.Bars["QQQ"] = f.Bars["SPY"] },
		"short":   func(f *ExpandedFixture) { f.Bars["SGOV"] = f.Bars["SGOV"][:199] },
		"warmup": func(f *ExpandedFixture) {
			for s, rows := range f.Bars {
				f.Bars[s] = rows[:199]
			}
		},
		"duplicate": func(f *ExpandedFixture) { f.Bars["XLRE"][50] = f.Bars["XLRE"][49] },
		"unordered": func(f *ExpandedFixture) { r := f.Bars["XLK"]; r[3], r[4] = r[4], r[3] },
		"gap": func(f *ExpandedFixture) {
			for s, r := range f.Bars {
				f.Bars[s] = slices.Delete(r, 100, 101)
			}
		},
		"cutoff": func(f *ExpandedFixture) {
			for _, r := range f.Bars {
				for i := range r {
					r[i].At = r[i].At.AddDate(0, 0, 48*7)
				}
			}
		},
		"open":  func(f *ExpandedFixture) { f.Bars["XLK"][0].Open = money.Int(0) },
		"high":  func(f *ExpandedFixture) { f.Bars["BIL"][1].High = money.Int(-1) },
		"low":   func(f *ExpandedFixture) { f.Bars["SPY"][0].Low = money.Int(0) },
		"close": func(f *ExpandedFixture) { f.Bars["XLE"][201].Close = money.Int(-1) },
		"range": func(f *ExpandedFixture) { f.Bars["GLD"][1].High = money.Int(90) },
	} {
		t.Run(name, func(t *testing.T) {
			f := expandedFixture(204)
			corrupt(&f)
			if got, err := SimulateExpandedLowVol(f); err == nil || len(got.Decisions) != 0 {
				t.Fatal("accepted invalid fixture")
			}
		})
	}
}
