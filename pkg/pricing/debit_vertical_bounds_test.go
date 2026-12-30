package pricing

import (
	"errors"
	"testing"
	"time"

	"gelt/internal/money"
)

func syntheticDebit(right OptionType) DebitVertical {
	long := DebitVerticalLeg{
		Root: "TEST", Expiry: "2024-03-01", Option: right, Quantity: 1, Multiplier: 100,
		Strike: money.Int(100), Bid: money.MustParse("2.90"), Ask: money.Int(3),
	}
	short := long
	short.Quantity = -1
	short.Bid, short.Ask = money.Int(1), money.MustParse("1.10")
	short.Strike = money.Int(105)
	if right == Put {
		short.Strike = money.Int(95)
	}
	return DebitVertical{Long: long, Short: short, EntryDate: "2024-02-16", CloseDTE: 2, FeePerLeg: money.MustParse("0.65")}
}

func TestDebitVerticalBounds(t *testing.T) {
	for right, want := range map[OptionType]string{Call: "102.026", Put: "97.974"} {
		b, err := VerifyDebitVertical(syntheticDebit(right))
		if err != nil || b.EntryDTE != 14 || b.Width != money.Int(500) || b.NaturalDebit != money.Int(200) ||
			b.EntryFees != money.MustParse("1.3") || b.TotalFees != money.MustParse("2.6") ||
			b.MaxLoss != money.MustParse("201.3") || b.MaxGain != money.MustParse("297.4") ||
			b.RoundTripCost != money.MustParse("202.6") || b.BreakEven != money.MustParse(want) {
			t.Fatalf("%s bounds %+v, error %v", right, b, err)
		}
	}
}

func TestDebitVerticalReject(t *testing.T) {
	zero := money.Int(0)
	for name, mutate := range map[string]func(*DebitVertical){
		"uncovered":              func(v *DebitVertical) { v.Long = DebitVerticalLeg{} },
		"missing wing":           func(v *DebitVertical) { v.Short = DebitVerticalLeg{} },
		"ratio":                  func(v *DebitVertical) { v.Short.Quantity = -2 },
		"two longs":              func(v *DebitVertical) { v.Short.Quantity = 1 },
		"two shorts":             func(v *DebitVertical) { v.Long.Quantity = -1 },
		"mismatched multiplier":  func(v *DebitVertical) { v.Short.Multiplier = 10 },
		"zero multiplier":        func(v *DebitVertical) { v.Long.Multiplier, v.Short.Multiplier = 0, 0 },
		"size overflow":          func(v *DebitVertical) { v.Long.Quantity, v.Short.Quantity = 1<<62, -1<<62 },
		"empty root":             func(v *DebitVertical) { v.Long.Root, v.Short.Root = "", "" },
		"different roots":        func(v *DebitVertical) { v.Short.Root = "OTHER" },
		"calendar":               func(v *DebitVertical) { v.Short.Expiry = "2024-03-02" },
		"invalid date":           func(v *DebitVertical) { v.Long.Expiry, v.Short.Expiry = "2024-02-30", "2024-02-30" },
		"mixed rights":           func(v *DebitVertical) { v.Short.Option = Put },
		"unknown rights":         func(v *DebitVertical) { v.Long.Option, v.Short.Option = "", "" },
		"wrong call wing":        func(v *DebitVertical) { v.Short.Strike = money.Int(95) },
		"wrong put wing":         func(v *DebitVertical) { v.Long.Option, v.Short.Option = Put, Put },
		"same strike":            func(v *DebitVertical) { v.Short.Strike = v.Long.Strike },
		"zero strike":            func(v *DebitVertical) { v.Long.Strike = zero },
		"zero long bid":          func(v *DebitVertical) { v.Long.Bid = zero },
		"zero short bid":         func(v *DebitVertical) { v.Short.Bid = zero },
		"crossed long":           func(v *DebitVertical) { v.Long.Bid = money.Int(4) },
		"crossed short":          func(v *DebitVertical) { v.Short.Ask = zero },
		"negative natural close": func(v *DebitVertical) { v.Short.Ask = money.Int(3) },
		"zero debit":             func(v *DebitVertical) { v.Long.Bid, v.Long.Ask, v.Short.Ask = money.Int(1), money.Int(1), money.Int(1) },
		"credit":                 func(v *DebitVertical) { v.Short.Bid, v.Short.Ask = money.Int(4), money.Int(4) },
		"at width":               func(v *DebitVertical) { v.Long.Ask, v.FeePerLeg = money.Int(6), zero },
		"over width":             func(v *DebitVertical) { v.Long.Ask = money.MustParse("6.00000000000000001") },
		"negative fee":           func(v *DebitVertical) { v.FeePerLeg = money.Int(-1) },
		"saturated":              func(v *DebitVertical) { v.FeePerLeg = money.Int(75) },
		"over saturation":        func(v *DebitVertical) { v.FeePerLeg = money.MustParse("75.00000000000000001") },
		"scaled overflow":        func(v *DebitVertical) { v.Short.Strike = money.MustParse("1e308") },
		"invalid decimal":        func(v *DebitVertical) { v.Long.Ask = money.MustParse("1e308").Mul(money.Int(2)) },
		"close too late":         func(v *DebitVertical) { v.CloseDTE = 1 },
		"close at entry":         func(v *DebitVertical) { v.CloseDTE = 14 },
		"close before entry":     func(v *DebitVertical) { v.CloseDTE = 15 },
		"live":                   func(v *DebitVertical) { v.LiveAllocated = true },
	} {
		t.Run(name, func(t *testing.T) {
			v := syntheticDebit(Call)
			mutate(&v)
			if b, err := VerifyDebitVertical(v); !errors.Is(err, ErrInvalidStructure) || b != (DebitVerticalBounds{}) {
				t.Fatalf("unsafe result %+v, error %v", b, err)
			}
		})
	}
}

func TestDebitVerticalWindows(t *testing.T) {
	v := syntheticDebit(Call)
	expiry, err := time.Parse(time.DateOnly, v.Long.Expiry)
	if err != nil {
		t.Fatal(err)
	}
	for dte := 13; dte <= 46; dte++ {
		v.EntryDate = expiry.AddDate(0, 0, -dte).Format(time.DateOnly)
		v.CloseDTE = dte - 1
		b, err := VerifyDebitVertical(v)
		if dte < 14 || dte > 45 {
			if err == nil {
				t.Fatalf("accepted %d DTE", dte)
			}
			continue
		}
		if err != nil || b.EntryDTE != dte || b.MustFlatten(dte, false) || !b.MustFlatten(dte, true) ||
			!b.MustFlatten(dte-1, false) || !b.MustFlatten(dte-2, false) {
			t.Fatalf("DTE %d, bounds %+v, error %v", dte, b, err)
		}
	}
}

func TestDebitVerticalExactEdges(t *testing.T) {
	v := syntheticDebit(Call)
	v.FeePerLeg = money.MustParse("74.99999999999999999")
	b, err := VerifyDebitVertical(v)
	if err != nil || b.MaxGain != money.MustParse("0.00000000000000004") || b.BreakEven.Cmp(v.Short.Strike) >= 0 {
		t.Fatalf("lost positive residual %+v, error %v", b, err)
	}

	v.FeePerLeg = money.Int(0)
	v.Short.Strike = money.MustParse("100.00000000000000002")
	v.Short.Ask, v.Long.Bid = v.Short.Bid, v.Short.Bid
	v.Long.Ask = money.MustParse("1.00000000000000001")
	b, err = VerifyDebitVertical(v)
	if err != nil || b.BreakEven != money.MustParse("100.00000000000000001") ||
		b.MaxGain != money.MustParse("0.000000000000001") || b.MaxLoss != b.MaxGain {
		t.Fatalf("narrow vertical %+v, error %v", b, err)
	}
}
