package execsim

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
)

func TestEdgeQuoteRefusal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Decision)
	}{
		{"empty ask", func(d *Decision) { d.Quotes[0].AskSize = money.Int(0) }},
		{"empty bid", func(d *Decision) { d.Side = "sell"; d.Quotes[0].BidSize = money.Int(0) }},
		{"missing time", func(d *Decision) { d.Quotes[0].Time = time.Time{} }},
		{"stale crossing", func(d *Decision) {
			q := d.Quotes[0]
			q.Time = q.Time.Add(-time.Nanosecond)
			d.Quotes = append(d.Quotes, q)
			d.Offset = 1
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := example()
			tc.change(&d)
			if r, err := Simulate(d); !errors.Is(err, ErrInvalidQuote) || r != (Report{}) {
				t.Fatalf("expected invalid quote and empty report, got %+v, %v", r, err)
			}
		})
	}
}

func TestEdgeCostBounds(t *testing.T) {
	// At full participation, 10,000 bps of sell impact consumes the bid.
	d := example()
	d.Side = "sell"
	d.Qty = d.Quotes[0].BidSize
	d.Impact = dec("9999")
	d.Taker = dec("10000")
	r, err := Simulate(d)
	if err != nil || r.Fill.Price != dec("9.99") || r.Fill.Fee == nil || *r.Fill.Fee != dec("11.988") {
		t.Fatalf("unexpected boundary receipt: %+v, %v", r.Fill, err)
	}
	for _, tc := range []struct{ name, taker, impact string }{
		{"negative fee", "-0.01", "0"},
		{"negative impact", "0", "-0.01"},
		{"zero sell price", "0", "10000"},
		{"negative sell price", "0", "10001"},
		{"fee outside report range", "1e308", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.Taker, d.Impact = dec(tc.taker), dec(tc.impact)
			if got, err := Simulate(d); err == nil || got != (Report{}) {
				t.Fatal("expected refusal without a fill")
			}
		})
	}
}

func TestEdgeReceiptConservation(t *testing.T) {
	initial := money.Int(100000)
	cash := initial
	var fills []accounting.Fill
	for i, side := range []string{"buy", "sell"} {
		d := example()
		d.Side = side
		d.Impact = dec("7.25")
		d.Quotes[0].Time = d.Quotes[0].Time.Add(time.Duration(i) * time.Second)
		if side == "sell" {
			d.Qty = dec("0.2")
		}
		r, err := Simulate(d)
		if err != nil || r.Fill.Fee == nil {
			t.Fatalf("%s: %v", side, err)
		}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Simulate(d)
		if err != nil {
			t.Fatal(err)
		}
		repeated, err := json.Marshal(again)
		if err != nil || !bytes.Equal(raw, repeated) {
			t.Fatal("non-deterministic simulation")
		}
		f := accounting.Fill{ID: side, Asset: r.Symbol, Side: r.Side, At: r.FillTime, Price: r.Fill.Price, Quantity: r.Fill.Qty, Fee: *r.Fill.Fee}
		gross := f.Price.Mul(f.Quantity)
		cash = cash.Sub(f.Fee)
		if side == "buy" {
			cash = cash.Sub(gross)
		} else {
			cash = cash.Add(gross)
			f.Method = accounting.FIFO
		}
		fills = append(fills, f)
		ledger, err := accounting.Replay(d.Symbol, fills, f.Price, 0)
		if err != nil {
			t.Fatal(err)
		}
		if cash.Add(ledger.OpenBasis) != initial.Add(ledger.Realized) {
			t.Fatalf("%s failed exact cash and basis conservation", side)
		}
		if side == "sell" && (ledger.Position != dec("0.4") || ledger.Realized.Sign() >= 0) {
			t.Fatal("expected a partial sale with realized loss")
		}
	}
}
