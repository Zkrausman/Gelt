package execsim

import (
	"errors"
	"testing"

	"gelt/internal/money"
)

func collarExample() (Quote, Decision, CollarPolicy) {
	d := example()
	d.Qty = dec("2.25")
	q := d.Quotes[0]
	q.Bid, q.Ask, q.BidSize, q.AskSize = dec("99.90"), dec("100.10"), dec("3"), dec("4")
	return q, d, CollarPolicy{MaxSpreadBPS: dec("20"), CollarOffsetBPS: dec("5"), MakerFeeBPS: dec("5"), TakerFeeBPS: dec("25")}
}

func TestCollarMatchedNotional(t *testing.T) {
	for _, tc := range []struct {
		side, price, fee, marketFee, cash, marketCash string
		saved                                         [3]string
	}{
		{"buy", "99.950000000000000000", "0.112443750000", "0.563062500000", "-224.999943750000", "-225.788062500000", [3]string{"35.027500", "55.055000", "75.082500"}},
		{"sell", "100.050000000000000000", "0.112556250000", "0.561937500000", "224.999943750000", "224.213062500000", [3]string{"34.972500", "54.945000", "74.917500"}},
	} {
		q, d, p := collarExample()
		d.Side = tc.side
		q.Spread = dec("1000") // Never trust a supplied derived field.
		r, err := EvaluateCollar(q, d, p)
		if err != nil || r.Action != "MAKER" || r.Reason != "PASSIVE_LIMIT" || r.SpreadBPS != dec("20.000000") ||
			r.FillPrice != dec(tc.price) || r.FillQty != dec("2.250000000000000000") || r.UnfilledQty.Sign() != 0 {
			t.Fatal(r, err)
		}
		base := r.Tiers[0]
		if base.FeeUSD != dec(tc.fee) || base.MarketFeeUSD != dec(tc.marketFee) || base.CashDeltaUSD != dec(tc.cash) || base.MarketCashDeltaUSD != dec(tc.marketCash) {
			t.Fatal(tc.side, base)
		}
		for i, tier := range r.Tiers {
			if tier.Stress != i+1 || tier.NetSavedBPS != dec(tc.saved[i]) ||
				tier.FeeUSD != dec(tc.fee).Mul(money.Int(int64(i+1))) ||
				tier.MarketFeeUSD != dec(tc.marketFee).Mul(money.Int(int64(i+1))) {
				t.Fatal(tc.side, tier)
			}
		}
	}
}

func TestCollarVetoAndEmergency(t *testing.T) {
	for _, side := range []string{"buy", "sell"} {
		q, d, p := collarExample()
		d.Side = side
		p.MaxSpreadBPS = dec("19.999999999999999999")
		q.Spread = money.Decimal{}
		r, err := EvaluateCollar(q, d, p)
		if err != nil || r.Action != "VETO_WIDE_SPREAD" || r.FillQty.Sign() != 0 || r.UnfilledQty != d.Qty || r.FillPrice.Sign() != 0 {
			t.Fatal(r, err)
		}
		for i, v := range r.Tiers {
			if v.Stress != i+1 || v.CashDeltaUSD != dec("0.000000000000") || v.FeeUSD != dec("0.000000000000") || v.MarketFeeUSD != v.FeeUSD || v.MarketCashDeltaUSD != v.CashDeltaUSD || v.NetSavedBPS != dec("0.000000") {
				t.Fatal(v)
			}
		}
		// Even a distant latency offset, thin depth and a normally invalid
		// maker setting cannot postpone flattening on the supplied quote.
		d.Offset = 999
		d.Participation = dec("0.01")
		q.BidSize, q.AskSize = dec("0.5"), dec("0.5")
		p.EmergencyFlatten = true
		p.MakerFeeBPS = dec("-1")
		r, err = EvaluateCollar(q, d, p)
		want := q.Ask
		if side == "sell" {
			want = q.Bid
		}
		if err != nil || r.Reason != "EMERGENCY_IMMEDIATE" || r.Action != "TAKER" || r.Time != q.Time.UTC() ||
			r.FillQty != d.Qty || r.FillPrice != want || r.MarketPrice != r.FillPrice {
			t.Fatal(r, err)
		}
		for i, v := range r.Tiers {
			fee := want.Mul(d.Qty).Mul(money.Int(int64((i + 1) * 25))).Quo(scale)
			if v.FeeUSD != fee || v.MarketFeeUSD != v.FeeUSD || v.NetSavedBPS != dec("0.000000") || v.MarketCashDeltaUSD != v.CashDeltaUSD {
				t.Fatal(v)
			}
		}
	}
}

func TestCollarLimitsAndLiquidity(t *testing.T) {
	q, d, p := collarExample()
	d.Participation = dec("0.5")
	for _, side := range []string{"sell", "buy"} {
		d.Side = side
		touch, cross, size := q.Ask, q.Bid, q.BidSize
		if side == "buy" {
			touch, cross, size = q.Bid, q.Ask, q.AskSize
		}
		p.CollarOffsetBPS = money.Decimal{}
		r, err := EvaluateCollar(q, d, p)
		if err != nil || r.Action != "MAKER" || r.FillPrice != touch || r.FillQty != dec("1.5") || r.UnfilledQty != dec("0.75") {
			t.Fatal(r, err)
		}
		for _, offset := range []string{"20", "50000"} {
			p.CollarOffsetBPS = dec(offset)
			r, err = EvaluateCollar(q, d, p)
			if err != nil || r.Reason != "MARKETABLE_LIMIT" || r.Action != "TAKER" || r.FillPrice != cross || r.FillQty != size.Mul(d.Participation) {
				t.Fatal(r, err)
			}
			for _, v := range r.Tiers {
				if v.NetSavedBPS != dec("0.000000") || v.FeeUSD != v.MarketFeeUSD {
					t.Fatal(v)
				}
			}
		}
	}
	q.Ask = q.Bid
	p.CollarOffsetBPS = money.Decimal{}
	if r, err := EvaluateCollar(q, d, p); err != nil || r.Action != "TAKER" {
		t.Fatal(r, err)
	}
}

func TestCollarRecurringAndNegativeSavings(t *testing.T) {
	q, d, p := collarExample()
	q.Bid, q.Ask = dec("10"), dec("11")
	d.Strategy, d.Symbol, q.Symbol = "macro", "GLD", "GLD"
	d.Qty = unit.Quo(dec("3"))
	p.MaxSpreadBPS, p.MakerFeeBPS, p.TakerFeeBPS = dec("1000"), dec("1100"), dec("0")
	p.CollarOffsetBPS = money.Decimal{}
	r, err := EvaluateCollar(q, d, p)
	if err != nil || r.SpreadBPS != money.Int(20000).Quo(money.Int(21)) || r.Tiers[0].NetSavedBPS != money.Int(-2000).Quo(money.Int(21)) || r.FillQty != d.Qty {
		t.Fatal(r, err)
	}
}

func TestCollarInvalid(t *testing.T) {
	invalid := dec("1e300").Mul(dec("1e30"))
	for _, mutate := range []func(*Quote, *Decision, *CollarPolicy){
		func(q *Quote, d *Decision, p *CollarPolicy) { q.Bid = q.Ask.Add(unit) },
		func(q *Quote, d *Decision, p *CollarPolicy) { q.AskSize = invalid },
		func(q *Quote, d *Decision, p *CollarPolicy) { d.Side = "hold" },
		func(q *Quote, d *Decision, p *CollarPolicy) { d.Qty = money.Decimal{} },
		func(q *Quote, d *Decision, p *CollarPolicy) { d.Participation = dec("2") },
		func(q *Quote, d *Decision, p *CollarPolicy) { p.MaxSpreadBPS = invalid },
		func(q *Quote, d *Decision, p *CollarPolicy) { p.CollarOffsetBPS = dec("-1") },
		func(q *Quote, d *Decision, p *CollarPolicy) { p.MakerFeeBPS = dec("-1") },
		func(q *Quote, d *Decision, p *CollarPolicy) { p.TakerFeeBPS = dec("-1"); p.EmergencyFlatten = true },
		func(q *Quote, d *Decision, p *CollarPolicy) {
			p.MakerFeeBPS = dec("1e308")
			d.Qty = dec("100")
			q.BidSize, q.AskSize = d.Qty, d.Qty
		},
	} {
		q, d, p := collarExample()
		mutate(&q, &d, &p)
		if r, err := EvaluateCollar(q, d, p); err == nil || r != (CollarReport{}) {
			t.Fatal(q, d, p, r, err)
		}
	}
	q, d, p := collarExample()
	p.EmergencyFlatten = true
	d.Symbol = "SPY"
	if _, err := EvaluateCollar(q, d, p); !errors.Is(err, ErrInvalidQuote) {
		t.Fatal(err)
	}
}
