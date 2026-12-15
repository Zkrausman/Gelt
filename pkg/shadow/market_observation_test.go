package shadow

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/pkg/broker"
)

func marketOptions() (OptionWatch, broker.IndicativeChain) {
	at := time.Date(2026, 12, 15, 15, 10, 0, 0, time.UTC)
	w := OptionWatch{Underlying: "DEMO", Expiry: "2027-01-15", LongPut: "DEMO270115P00090000", ShortPut: "DEMO270115P00095000",
		LCall: "DEMO270115C00100000", ShortCall: "DEMO270115C00105000", LongCall: "DEMO270115C00110000", MaxAge: 5 * time.Second, MaxSpreadCents: 5}
	data := broker.IndicativeChain{Underlying: w.Underlying, Expiry: w.Expiry, Feed: "indicative", Rows: map[string]broker.ChainQuote{},
		MarketRead: broker.MarketRead{Started: at.Add(-6 * time.Second), Receipts: []time.Time{at.Add(-4 * time.Second), at.Add(-time.Second)}, AsOf: at}}
	for i, symbol := range w.Symbols() {
		data.Rows[symbol] = broker.ChainQuote{Symbol: symbol, Page: 1 + i%2, QuotePresent: true, QuoteAt: at.Add(-5 * time.Second),
			TradeAt: at.Add(-time.Hour), Bid: "1.050", Ask: "1.10"}
	}
	return w, data
}

func TestMarketIndependentOptionReceipts(t *testing.T) {
	w, data := marketOptions()
	out, err := ObserveIndicative(w, data)
	if err != nil || out.Status != "diagnostic_only" || out.Rights != "unverified" || out.Feed != "indicative" || len(out.Candidates) != 3 {
		t.Fatalf("unexpected observation: %v %+v", err, out)
	}
	names := []string{"V", "L", "C"}
	want := [][]string{{w.LongPut, w.ShortPut}, {w.LCall}, {w.LongPut, w.ShortPut, w.ShortCall, w.LongCall}}
	for i, c := range out.Candidates {
		if c.Candidate != names[i] || c.Action != "skip" || c.Reason != "indicative_only" || len(c.Legs) != len(want[i]) {
			t.Fatalf("bad candidate %+v", c)
		}
		for j, l := range c.Legs {
			if l.Symbol != want[i][j] || l.Reason != "quote_only" || l.BidCents != 105 || l.AskCents != 110 || l.Page != data.Rows[l.Symbol].Page ||
				!l.QuoteAt.Equal(data.AsOf.Add(-w.MaxAge)) || !l.TradeAt.Equal(data.AsOf.Add(-time.Hour)) {
				t.Fatalf("wrong leg: %+v", l)
			}
		}
	}
	if !slices.Equal(out.Candidates[0].Legs, out.Candidates[2].Legs[:2]) {
		t.Fatal("C did not reuse V's exact put evidence")
	}
	delete(data.Rows, w.LCall)
	data.Rows["DEMO270115C00101000"] = data.Rows[w.LongCall]
	out, err = ObserveIndicative(w, data)
	if err != nil || out.Status != "incomplete" || out.Candidates[1].Reason != "missing_symbol" || out.Candidates[1].Action != "skip" ||
		out.Candidates[0].Reason != "indicative_only" || out.Candidates[2].Reason != "indicative_only" {
		t.Fatalf("a different strike replaced L or affected unrelated legs: %v %+v", err, out)
	}
}

func TestMarketOptionBindingAndPageCutoff(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		edit       func(*broker.ChainQuote, broker.IndicativeChain)
	}{
		{"fresh trade stale quote", "stale_quote", func(q *broker.ChainQuote, c broker.IndicativeChain) {
			q.QuoteAt = q.QuoteAt.Add(-time.Nanosecond)
			q.TradeAt = c.Receipts[0]
		}},
		{"quote after own page", "quote_after_receipt", func(q *broker.ChainQuote, c broker.IndicativeChain) { q.QuoteAt = c.Receipts[0].Add(time.Nanosecond) }},
		{"trade after own page", "trade_after_receipt", func(q *broker.ChainQuote, c broker.IndicativeChain) { q.TradeAt = c.Receipts[0].Add(time.Nanosecond) }},
		{"future", "future_quote", func(q *broker.ChainQuote, c broker.IndicativeChain) { q.QuoteAt = c.AsOf.Add(time.Nanosecond) }},
		{"different event in same slot", "quote_skew", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.QuoteAt = q.QuoteAt.Add(time.Nanosecond) }},
		{"no quote", "missing_quote", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.QuotePresent = false }},
		{"no bid", "missing_quote", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.Bid = "" }},
		{"zero bid", "invalid_quote", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.Bid = "0" }},
		{"fractional cents", "invalid_price", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.Bid = "1.051" }},
		{"crossed", "crossed_market", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.Bid = "1.11" }},
		{"locked", "locked_market", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.Bid = q.Ask }},
		{"wide", "wide_spread", func(q *broker.ChainQuote, _ broker.IndicativeChain) { q.Ask = "1.11" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, chain := marketOptions()
			q := chain.Rows[w.LongPut]
			tc.edit(&q, chain)
			chain.Rows[w.LongPut] = q
			out, err := ObserveIndicative(w, chain)
			if err != nil || out.Status != "incomplete" || out.Candidates[0].Reason != tc.want || out.Candidates[2].Reason != tc.want || out.Candidates[1].Reason != "indicative_only" {
				t.Fatalf("bad evidence: %v %+v", err, out)
			}
		})
	}
}

func TestMarketEventCutoffsPrecedeQuoteChecks(t *testing.T) {
	for _, tc := range []struct{ name, reason string }{
		{"absent quote", "trade_after_receipt"},
		{"stale quote", "trade_after_receipt"},
		{"absent bid", "quote_after_receipt"},
		{"crossed quote", "quote_after_receipt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := marketOptions()
			q := c.Rows[w.LCall]
			late := c.Receipts[0].Add(time.Nanosecond)
			switch tc.name {
			case "absent quote":
				q.QuotePresent, q.QuoteAt, q.TradeAt = false, time.Time{}, late
				q.Bid, q.Ask = "", ""
			case "stale quote":
				q.QuoteAt, q.TradeAt = q.QuoteAt.Add(-time.Nanosecond), late
			case "absent bid":
				q.QuoteAt, q.Bid = late, ""
			case "crossed quote":
				q.QuoteAt, q.Bid = late, "2.00"
			}
			c.Rows[w.LCall] = q
			out, err := ObserveIndicative(w, c)
			if err != nil || out.Status != "incomplete" {
				t.Fatalf("invalid disposition: %v %+v", err, out)
			}
			leg := out.Candidates[1].Legs[0]
			if leg.Reason != tc.reason || !leg.QuoteAt.IsZero() || !leg.TradeAt.IsZero() || leg.BidCents != 0 || leg.AskCents != 0 {
				t.Fatalf("late event exposed: %+v", leg)
			}
		})
	}
}

func TestMarketOptionInvalidRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*broker.IndicativeChain, OptionWatch)
	}{
		{"unexpected source", func(c *broker.IndicativeChain, _ OptionWatch) { c.Feed = "opra" }},
		{"substituted put", func(c *broker.IndicativeChain, w OptionWatch) {
			q := c.Rows[w.LongPut]
			q.Symbol = "DEMO270115P00089000"
			c.Rows[w.LongPut] = q
		}},
		{"wrong expiry", func(c *broker.IndicativeChain, _ OptionWatch) { c.Expiry = "2027-01-22" }},
		{"wrong underlying", func(c *broker.IndicativeChain, _ OptionWatch) { c.Underlying = "OTHER" }},
		{"page zero", func(c *broker.IndicativeChain, w OptionWatch) { q := c.Rows[w.LCall]; q.Page = 0; c.Rows[w.LCall] = q }},
		{"missing page", func(c *broker.IndicativeChain, _ OptionWatch) { c.Receipts = c.Receipts[:1] }},
		{"clock reversal", func(c *broker.IndicativeChain, _ OptionWatch) { c.Receipts[1] = c.Receipts[0].Add(-time.Nanosecond) }},
		{"late page", func(c *broker.IndicativeChain, _ OptionWatch) { c.Receipts[1] = c.AsOf.Add(time.Nanosecond) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := marketOptions()
			tc.edit(&c, w)
			if out, err := ObserveIndicative(w, c); !errors.Is(err, ErrMarketEvidence) || !reflect.DeepEqual(out, MarketObservation{}) {
				t.Fatalf("bad read emitted: %v %+v", err, out)
			}
		})
	}
}

func TestMarketOptionSessions(t *testing.T) {
	for _, tc := range []struct{ at, closeAt string }{
		{"2026-03-06T14:29:59.999999999Z", ""},
		{"2026-03-06T14:30:00Z", "2026-03-06T21:00:00Z"},
		{"2026-03-09T13:30:00Z", "2026-03-09T20:00:00Z"},
		{"2026-07-03T15:00:00Z", ""},
		{"2026-11-27T18:00:00Z", ""},
		{"2026-12-19T15:00:00Z", ""},
		{"2026-12-24T17:59:59.999999999Z", "2026-12-24T18:00:00Z"},
		{"2026-12-24T18:00:00Z", ""},
		{"2026-12-25T15:00:00Z", ""},
		{"2026-12-31T21:00:00Z", ""},
		{"2027-03-26T15:00:00Z", ""},
		{"2027-11-26T14:30:00Z", "2027-11-26T18:00:00Z"},
		{"2027-12-24T15:00:00Z", ""},
		{"2028-01-03T15:00:00Z", ""},
	} {
		at, err := time.Parse(time.RFC3339Nano, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		_, end, err := optionSession(at)
		if tc.closeAt == "" && !errors.Is(err, ErrMarketSession) || tc.closeAt != "" && (err != nil || end.Format(time.RFC3339) != tc.closeAt) {
			t.Errorf("%s close=%v err=%v", tc.at, end, err)
		}
	}
	w, chain := marketOptions()
	chain.Started = time.Date(2026, 12, 15, 14, 30, 0, 0, time.UTC)
	chain.AsOf = chain.Started.Add(time.Second)
	chain.Receipts = []time.Time{chain.Started, chain.AsOf}
	for symbol, q := range chain.Rows {
		q.QuoteAt = chain.Started.Add(-time.Nanosecond)
		chain.Rows[symbol] = q
	}
	if out, err := ObserveIndicative(w, chain); err != nil || out.Candidates[0].Reason != "outside_session" {
		t.Fatalf("pre-open quote accepted: %v %+v", err, out)
	}
	chain.AsOf = time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)
	chain.Started = chain.AsOf.Add(-time.Second)
	chain.Receipts = []time.Time{chain.Started, chain.AsOf}
	if _, err := ObserveIndicative(w, chain); !errors.Is(err, ErrMarketSession) {
		t.Fatalf("terminal page at close: %v", err)
	}
}

func marketBars(pair string) broker.CryptoWindow {
	end := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	return broker.CryptoWindow{Pair: pair, MarketRead: broker.MarketRead{
		Started: end, Receipts: []time.Time{end, end.Add(time.Second)}, AsOf: end.Add(time.Second)},
		Bars: []broker.CryptoBar{
			{Start: end.Add(-10 * time.Minute), Page: 1, Open: "9", High: "11", Low: "9", Close: "10", Volume: "1"},
			{Start: end.Add(-5 * time.Minute), Page: 2, Open: "10", High: "11", Low: "9", Close: "11", Volume: "0"},
		}}
}

func TestMarketReceiptsAreIndependentSnapshots(t *testing.T) {
	w, chain := marketOptions()
	options, err := ObserveIndicative(w, chain)
	if err != nil {
		t.Fatal(err)
	}
	input := marketBars("BTC/USD")
	spot, err := ObserveCryptoBars(input.Pair, 2, time.Second, input)
	if err != nil {
		t.Fatal(err)
	}
	chain.Receipts[0] = time.Time{}
	input.Receipts[0] = time.Time{}
	input.Bars[0].Close = "999"
	if options.Receipts[0].IsZero() || spot.Receipts[0].IsZero() || spot.Bars[0].Close != "10" {
		t.Fatal("input reuse altered a completed observation")
	}
}

func TestMarketSpotEvidence(t *testing.T) {
	for _, pair := range []string{"BTC/USD", "ETH/USD"} {
		data := marketBars(pair)
		out, err := ObserveCryptoBars(pair, 2, time.Second, data)
		if err != nil || out.Status != "observed" || out.Source != "alpaca_us_5min" || out.Pair != pair ||
			!out.LastEnd.Equal(data.Started) || out.Rights != "unverified" || !slices.Equal(out.Bars, data.Bars) {
			t.Fatalf("missing or false bar evidence: %v %+v", err, out)
		}
	}
	for _, tc := range []struct {
		name, want string
		edit       func(*broker.CryptoWindow)
	}{
		{"stale by 1ns", "stale_bar", func(c *broker.CryptoWindow) { c.AsOf = c.AsOf.Add(time.Nanosecond); c.Receipts[1] = c.AsOf }},
		{"missing leading bar", "bar_window_mismatch", func(c *broker.CryptoWindow) { c.Bars[0] = c.Bars[1]; c.Bars[0].Page = 1 }},
		{"missing tail", "bar_count_mismatch", func(c *broker.CryptoWindow) { c.Bars = c.Bars[:1] }},
		{"empty", "bar_count_mismatch", func(c *broker.CryptoWindow) { c.Bars = nil }},
		{"duplicate", "bar_window_mismatch", func(c *broker.CryptoWindow) { c.Bars[1].Start = c.Bars[0].Start }},
		{"misaligned", "bar_window_mismatch", func(c *broker.CryptoWindow) { c.Bars[0].Start = c.Bars[0].Start.Add(time.Nanosecond) }},
		{"forming bar", "incomplete_bar", func(c *broker.CryptoWindow) { c.Bars[1].Start = c.Started }},
		{"float collision", "invalid_bar", func(c *broker.CryptoWindow) { c.Bars[1].Close = "11.000000000000000001" }},
		{"negative volume", "invalid_bar", func(c *broker.CryptoWindow) { c.Bars[0].Volume = "-1" }},
		{"missing price", "invalid_bar", func(c *broker.CryptoWindow) { c.Bars[1].Open = "" }},
		{"new interval during read", "boundary_changed", func(c *broker.CryptoWindow) {
			c.Started = c.Started.Add(5*time.Minute - time.Second)
			c.AsOf = c.Started.Add(time.Second)
			c.Receipts = []time.Time{c.Started, c.AsOf}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := marketBars("BTC/USD")
			tc.edit(&data)
			out, err := ObserveCryptoBars("BTC/USD", 2, time.Second, data)
			if err != nil || out.Status != "incomplete" || out.Reason != tc.want || out.Bars != nil || !out.LastEnd.IsZero() {
				t.Fatalf("partial data escaped: %v %+v", err, out)
			}
		})
	}
	for _, tc := range []string{"pair", "page", "late receipt"} {
		data := marketBars("BTC/USD")
		switch tc {
		case "pair":
			data.Pair = "ETH/USD"
		case "page":
			data.Bars[0].Page = 2
		case "late receipt":
			data.Receipts[1] = data.AsOf.Add(time.Nanosecond)
		}
		if _, err := ObserveCryptoBars("BTC/USD", 2, time.Second, data); !errors.Is(err, ErrMarketEvidence) {
			t.Fatalf("%s accepted: %v", tc, err)
		}
	}
}
