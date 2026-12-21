package execsim

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

var dec = money.MustParse

func example() Decision {
	q := Quote{Time: time.Unix(1, 0), Symbol: "BTC/USD", Bid: dec("99900"), Ask: dec("100100"), BidSize: dec("1.2"), AskSize: dec("0.6"), Source: "fixture"}
	return Decision{Strategy: "s", Symbol: q.Symbol, Side: "buy", Qty: unit, Ideal: dec("40"), Participation: unit, Taker: dec("25"), Quotes: []Quote{q}}
}

func TestSlice(t *testing.T) {
	d := example()
	q, err := d.Quotes[0].Snapshot()
	if err != nil || q.Mid != dec("100000") || q.Spread != dec("20") || q.Imbalance.String() != "1/3" {
		t.Fatal(q, err)
	}
	r, err := Simulate(d)
	if err != nil || r.Fill.Price != q.Ask || r.Fill.Qty != q.AskSize || r.Unfilled != dec("0.4") || *r.Fill.Fee != dec("150.15") || r.Spread != dec("10") || r.Fee != dec("25.025") || r.Sim != dec("4.975") {
		t.Fatal(r, err)
	}
	b, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(b), `"paper_actual_bps":null`) || !strings.Contains(string(b), `"slippage_drift_bps":null`) {
		t.Fatal(string(b), err)
	}
	q.Time = q.Time.Add(time.Second)
	q.Ask, q.Bid = dec("100300"), dec("100100")
	d.Quotes = append(d.Quotes, q)
	d.Offset = 1
	fee := dec("25.1")
	d.Paper = &Receipt{dec("100400"), dec("0.1"), &fee}
	r, err = Simulate(d)
	if err != nil || r.Delay != dec("20") || !r.Flipped || r.Sim != dec("-15.075") || *r.Retention != dec("-37.6875") || *r.Actual != dec("-25.1") || *r.Drift != dec("10.025") {
		t.Fatal(r, err)
	}
	d.Paper.Fee = nil
	if _, err = Simulate(d); err == nil {
		t.Fatal("invented Paper fee")
	}
}

func TestFlipAt55Bps(t *testing.T) {
	d := example()
	q := d.Quotes[0]
	q.Time = q.Time.Add(time.Second)
	q.Bid, q.Ask = dec("100350"), dec("100550")
	d.Quotes = append(d.Quotes, q)
	d.Offset = 1
	d.Taker = money.Int(0)
	r, err := Simulate(d)
	if err != nil || r.Delay != dec("45") || r.Spread != dec("10") || r.Sim != dec("-15") || !r.Flipped {
		t.Fatal(r, err)
	}
}

func TestSell(t *testing.T) {
	d := example()
	d.Side = "sell"
	d.Impact = dec("20")
	d.Participation = dec("0.5")
	r, err := Simulate(d)
	if err != nil || r.Fill.Price != dec("99800.1") || r.Impact != dec("9.99") || r.Unfilled != dec("0.4") || r.Spread != dec("10") {
		t.Fatal(r, err)
	}
	d.Offset = 1
	if _, err = Simulate(d); !errors.Is(err, ErrGap) {
		t.Fatal(err)
	}
	d.Quotes = append(d.Quotes, d.Quotes[0])
	if _, err = Simulate(d); !errors.Is(err, ErrInvalidQuote) {
		t.Fatal(err)
	}
}

func TestInvalid(t *testing.T) {
	for _, change := range []func(*Quote){
		func(q *Quote) { q.Bid = dec("100101") }, func(q *Quote) { q.AskSize = money.Int(-1) }, func(q *Quote) { q.BidSize = money.Decimal{} },
	} {
		d := example()
		change(&d.Quotes[0])
		if _, err := Simulate(d); !errors.Is(err, ErrInvalidQuote) {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"1/0", "1/2/3", "Inf", "0xdead", "1e9999999"} {
		if _, err := Parse(s); err == nil {
			t.Fatal(s)
		}
	}
}
