package wiring

import (
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
	"gelt/pkg/store"
)

func TestReconcileBeforeDisplay(t *testing.T) {
	initial := money.Int(100)
	step := store.BarStep{
		Initial: &initial,
		Bar:     store.MarketBar{Symbol: "BTC/USD", Close: money.Int(110)},
		Book:    store.VirtualBook{StrategyID: "btc", Qty: money.Int(1), Equity: money.Int(110), Fees: money.Int(1)},
	}
	h := fillHistory{fills: []accounting.Fill{{
		ID: "purchase", Asset: "BTC/USD", Side: "buy", At: time.Unix(1, 0),
		Quantity: money.Int(1), Price: money.Int(99), Fee: money.Int(1),
	}}}
	if _, err := h.reconcile(step, 1); err != nil {
		t.Fatal(err)
	}
	// A change smaller than half the wire scale must still fail.
	tiny := money.MustParse("0.0000000000000000001")
	for name, change := range map[string]func(*store.BarStep, *fillHistory){
		"mark":  func(s *store.BarStep, _ *fillHistory) { s.Bar.Close = s.Bar.Close.Add(tiny) },
		"fees":  func(s *store.BarStep, _ *fillHistory) { s.Book.Fees = s.Book.Fees.Add(tiny) },
		"dust":  func(_ *store.BarStep, h *fillHistory) { h.dust = tiny },
		"asset": func(s *store.BarStep, _ *fillHistory) { s.Bar.Symbol = "ETH/USD" },
		"quantity": func(s *store.BarStep, _ *fillHistory) {
			s.Book.Qty = s.Book.Qty.Sub(tiny)
			s.Book.Cash = tiny.Mul(s.Bar.Close)
		},
	} {
		s, history := step, h
		change(&s, &history)
		if _, err := history.reconcile(s, 1); err == nil {
			t.Errorf("accepted mismatched %s", name)
		}
	}
}
