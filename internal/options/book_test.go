package options

import (
	"testing"
	"time"

	"gelt/internal/money"
)

func TestOCC(t *testing.T) {
	a, e := ParseOCC("ABC   690228P00100250")
	b, err := ParseOCC("ABC690228P00100250")
	if err != nil || e != nil || a != b || a.Expiry.Year() != 2069 || a.Right != "P" || a.Root != "ABC" || a.Strike.String() != "100.25" {
		t.Fatal(a, b, e, err)
	}
	for _, s := range []string{"abc260109C00100000", "ABC 260109C00100000", "ABC260229C00100000", "ABC260109X00100000", "ABC260109P00000000", "ABC260109C0010000", "ABC260109C00100000 "} {
		if _, err := ParseOCC(s); err == nil {
			t.Fatal(s)
		}
	}
}
func example() Tape {
	d := money.MustParse
	day := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	return Tape{Cash: d("500"), Spot: d("101"), Fee: d("0.65"), Contracts: 2, CloseDTE: 2, Frames: []Frame{
		{At: day, Long: Quote{"ABC260109C00100000", d("2.90"), d("3.10"), 2}, Short: &Quote{"ABC260109C00105000", d("1.10"), d("1.20"), 2}},
		{At: day.AddDate(0, 0, 2), Long: Quote{"ABC260109C00100000", d("3.75"), d("4"), 2}, Short: &Quote{"ABC260109C00105000", d("1"), d("1.25"), 2}},
	}}
}
func play(t *testing.T, x Tape) Book {
	t.Helper()
	b, err := Replay(x, x.Frames[len(x.Frames)-1].At)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestNaturalAndDeadline(t *testing.T) {
	x := example()
	y := x
	y.Frames = x.Frames[:1]
	b := play(t, y)
	if b.MaxLoss.String() != "400" || b.Cash.String() != "97.4" || b.Basis.String() != "400" || b.Unrealized.String() != "-60" || b.Equity.String() != "437.4" {
		t.Fatal(b)
	}
	b = play(t, x)
	if b.Remaining != 0 || b.ExitPending || !b.Basis.IsZero() || !b.Unrealized.IsZero() || b.Fees.String() != "5.2" || b.Realized.String() != "94.8" || b.Cash.String() != "594.8" || b.Equity != b.Cash {
		t.Fatal(b)
	}
	for i := range x.Frames {
		x.Frames[i].Short = nil
	}
	x.Contracts = 1
	b = play(t, x)
	if b.MaxLoss.String() != "310" || b.Realized.String() != "63.7" || b.Cash.String() != "563.7" || b.Short != "" {
		t.Fatal(b)
	}
	x = example()
	for i := range x.Frames {
		x.Frames[i].Long.OCC = "ABC260109P00100000"
		x.Frames[i].Short.OCC = "ABC260109P00095000"
	}
	if play(t, x).Cash.String() != "594.8" {
		t.Fatal("put debit")
	}
}
func TestExitRequiresPairedLiquidity(t *testing.T) {
	x := example()
	x.Frames[1].Short.Available = 0
	b := play(t, x)
	if !b.ExitPending || b.Remaining != 2 || b.Cash.String() != "97.4" || b.Basis.String() != "400" {
		t.Fatal(b)
	}
	x.Frames[1].Short.Available = 1
	b = play(t, x)
	if !b.ExitPending || b.Remaining != 1 || b.Basis.String() != "200" || b.Realized.String() != "46.1" || b.Unrealized.String() != "50" || b.Cash.String() != "346.1" {
		t.Fatal(b)
	}
	next := x.Frames[1]
	next.At = next.At.AddDate(0, 0, 1)
	x.Frames = append(x.Frames, next)
	if b = play(t, x); b.ExitPending || b.Remaining != 0 || b.Cash.String() != "594.8" {
		t.Fatal(b)
	}
}
func TestInvalidBook(t *testing.T) {
	for name, change := range map[string]func(*Tape){
		"naked":        func(x *Tape) { x.Frames[0].Long = Quote{} },
		"credit":       func(x *Tape) { x.Frames[0].Short.Bid = money.Int(4); x.Frames[0].Short.Ask = money.Int(5) },
		"zero":         func(x *Tape) { x.Frames[1].Long.Bid = money.Int(0) },
		"negative":     func(x *Tape) { x.Frames[1].Short.Bid = money.Int(-1) },
		"cross":        func(x *Tape) { x.Frames[0].Long.Bid = money.Int(4) },
		"insufficient": func(x *Tape) { x.Cash = money.Int(400) },
		"quantity":     func(x *Tape) { x.Contracts = -1 },
		"fee":          func(x *Tape) { x.Fee = money.Int(-1) },
		"late":         func(x *Tape) { x.CloseDTE = 1 },
		"due entry":    func(x *Tape) { x.CloseDTE = 4 },
		"expired":      func(x *Tape) { x.Frames[1].At = x.Frames[1].At.AddDate(0, 0, 2) },
		"spot":         func(x *Tape) { x.Spot = money.Int(105) },
		"changed leg":  func(x *Tape) { x.Frames[1].Short = nil },
		"duplicate":    func(x *Tape) { x.Frames[1].At = x.Frames[0].At },
	} {
		x := example()
		change(&x)
		if _, err := Replay(x, x.Frames[1].At); err == nil {
			t.Error(name)
		}
	}
	for _, id := range []string{"XYZ260109C00105000", "ABC260110C00105000", "ABC260109P00105000", "ABC260109C00095000", "ABC260109C00100000", "ABC260109C00101000"} {
		x := example()
		for i := range x.Frames {
			x.Frames[i].Short.OCC = id
		}
		if _, err := Replay(x, x.Frames[1].At); err == nil {
			t.Error(id)
		}
	}
}

func TestClosedBookCarriesForward(t *testing.T) {
	for _, single := range []bool{true, false} {
		x := example()
		if single {
			x.Contracts = 1
			for i := range x.Frames {
				x.Frames[i].Short = nil
			}
		}
		closed := play(t, x)
		if closed.Remaining != 0 || closed.ExitPending || !closed.Basis.IsZero() {
			t.Fatal(closed)
		}
		next := x.Frames[1]
		next.At = next.At.AddDate(0, 0, 1)
		next.Long.Bid = money.Int(3)
		x.Frames = append(x.Frames, next)
		next.At = next.At.Add(time.Hour)
		next.Close = true
		x.Frames = append(x.Frames, next)
		if got := play(t, x); got != closed {
			t.Fatal("closed book changed", closed, got)
		}
		x.Frames[2].Long.Bid = money.Int(0)
		if _, err := Replay(x, next.At); err == nil {
			t.Fatal("ignored invalid post-close quote")
		}
	}
}
