package options_test

import (
	"testing"

	"gelt/internal/money"
	"gelt/pkg/options"
	"gelt/pkg/pricing"
)

// Use the same synthetic chain for calibration and pricing. Independently
// exercise each leg at intrinsic value to check the spread bounds.
func TestDebitVerticalCalibrationAndPayoff(t *testing.T) {
	for _, right := range []pricing.OptionType{pricing.Call, pricing.Put} {
		long := options.CalibrationQuote{Strike: money.Int(100), Bid: money.MustParse("2.45"), Ask: money.MustParse("2.50")}
		short := options.CalibrationQuote{Strike: money.Int(105), Bid: money.MustParse("1.30"), Ask: money.MustParse("1.35")}
		chain := []options.CalibrationQuote{long, short}
		if right == pricing.Put {
			short.Strike = money.Int(95)
			chain = []options.CalibrationQuote{short, long}
		}
		var calibration options.SpreadCalibration
		calibration.ObserveChain(chain, right == pricing.Put, 45, 2, money.Int(25), money.MustParse("0.50"))
		if calibration.EntryDebit == nil {
			t.Fatal("expected an eligible synthetic pair")
		}

		for _, multiplier := range []int64{3, 100} {
			for _, n := range []int64{1, 7, 100} {
				leg := func(q options.CalibrationQuote, qty int64) pricing.DebitVerticalLeg {
					return pricing.DebitVerticalLeg{
						Root: "DEMO", Option: right, Expiry: "2024-02-15", Quantity: qty,
						Multiplier: multiplier, Strike: q.Strike, Bid: q.Bid, Ask: q.Ask,
					}
				}
				v := pricing.DebitVertical{
					Long: leg(long, n), Short: leg(short, -n), EntryDate: "2024-01-01",
					FeePerLeg: money.MustParse("0.10"), CloseDTE: 2,
				}
				b, err := pricing.VerifyDebitVertical(v)
				if err != nil {
					t.Fatal(err)
				}
				shares := money.Int(n * multiplier)
				if b.NaturalDebit != calibration.EntryDebit.Mul(shares) || b.EntryDTE != 45 ||
					b.MaxLoss != b.NaturalDebit.Add(money.MustParse("0.20").Mul(money.Int(n))) ||
					b.TotalFees != money.MustParse("0.40").Mul(money.Int(n)) {
					t.Fatalf("debit or fee scaling %+v", b)
				}
				if !b.Tier3Locked || b.LiveAllocated || b.OptionsLiveUnlockUSD != "2500.00" ||
					b.Route != "ROUTE_SHADOW_ONLY" || b.MustFlatten(3, false) ||
					!b.MustFlatten(2, false) || !b.MustFlatten(1, false) || !b.MustFlatten(5, true) {
					t.Fatalf("shadow guard %+v", b)
				}

				intrinsic := func(spot, strike money.Decimal) money.Decimal {
					value := spot.Sub(strike)
					if right == pricing.Put {
						value = strike.Sub(spot)
					}
					if value.Sign() < 0 {
						return money.Int(0)
					}
					return value
				}
				net := func(spot money.Decimal) money.Decimal {
					gross := intrinsic(spot, long.Strike).Sub(intrinsic(spot, short.Strike)).Mul(shares)
					return gross.Sub(b.NaturalDebit).Sub(b.TotalFees)
				}
				if !net(b.BreakEven).IsZero() || net(short.Strike) != b.MaxGain ||
					net(long.Strike) != money.Int(0).Sub(b.RoundTripCost) {
					t.Fatalf("%s intrinsic endpoints %+v", right, b)
				}
				for _, spot := range []money.Decimal{money.Int(0), money.Int(98), money.Int(102), money.Int(200)} {
					if p := net(spot); p.Cmp(b.MaxGain) > 0 || p.Add(b.RoundTripCost).Sign() < 0 {
						t.Fatalf("%s payoff %s outside bounds at %s", right, p, spot)
					}
				}
				v.LiveAllocated = true
				if _, err := pricing.VerifyDebitVertical(v); err == nil {
					t.Fatal("live allocation bypassed the shadow lock")
				}
			}
		}
	}
}
