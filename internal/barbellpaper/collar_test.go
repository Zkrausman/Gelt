package barbellpaper

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"

	"testing"
	"time"
)

func touch(symbol, bid, ask string) quote {
	return quote{symbol, openTime, bid, ask, "5", "5"}
}

func prices(t *testing.T, rows ...quote) Pricing {
	t.Helper()
	return Pricing{Quotes: encoded(t, collars{MaxAgeMS: 1000, Quotes: append([]quote{}, rows...)})}
}

func priced(t *testing.T, px Pricing, f forward, s snapshot) Plan {
	t.Helper()
	p, err := px.Reconcile(encoded(t, f), encoded(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func recommendations() floorReport {
	r := floorReport{Schema: "gelt.execsim.spread_floors.v1", Max: "200"}
	for _, name := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD"} {
		base := "35"
		if isCrypto(name) {
			base = "20"
		}
		r.Floors = append(r.Floors, floorRow{name, 0, "", base, base, "HOLD_INSUFFICIENT_SAMPLES"})
	}
	r.Floors[0] = floorRow{"BTC/USD", 15, "11.2500000000000", "20", "32", "RAISED_FLOOR"}
	return r
}

func TestLimitBudgetAndIdentity(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	gld, btc := touch("GLD", "99.9", "100"), touch("BTC/USD", "99990", "100000")
	px := prices(t, gld, btc)
	p := priced(t, px, f, s)
	if !p.Locked || p.Origin != origin || p.Remaining.String() != "50.00" || len(p.Intents) != 2 {
		t.Fatal(p)
	}
	for j, item := range p.Intents {
		o := item.Order
		if item.Priority || o == nil || o.Side != "buy" || o.Notional != nil || o.Type != "limit" ||
			o.LimitPrice.String() != []string{"100.000000000", "100000.000000000"}[j] ||
			o.Qty.String() != []string{"2.250000000", "0.002250000"}[j] || !o.validShape() {
			t.Fatal(item)
		}
	}
	id := p.Intents[0].Order.ID
	if id == plan(t, f, s).Intents[0].Order.ID || id != priced(t, px, f, s).Intents[0].Order.ID {
		t.Fatal("unstable limit identity")
	}
	s.Cash = "250.00"
	if id == priced(t, px, f, s).Intents[0].Order.ID {
		t.Fatal("quantity absent from client ID")
	}
	s.Cash = "500.00"
	gld.Ask = "100.000000001"
	p = priced(t, prices(t, gld, btc), f, s)
	if p.Intents[0].Order.ID == id || p.Intents[0].Order.Qty.String() != "2.249999999" ||
		p.Remaining.String() != "50.000000097750000001" {
		t.Fatal(p)
	}
	// A veto releases the whole budget to the second sleeve. Never count sale proceeds.
	s.Cash = "275.00"
	p = priced(t, prices(t, btc), f, s)
	if p.Intents[0].Order != nil || p.Intents[1].Order.Qty.String() != "0.002250000" || p.Remaining.String() != "50.00" {
		t.Fatal(p)
	}
}

func TestQuoteWindowAndFloor(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	f.ETFHeld = ""
	q := touch("BTC/USD", "99.9", "100.1") // exactly 20 bps
	for _, change := range []func(*quote){
		func(q *quote) { q.At = "" },
		func(q *quote) { q.At = "2025-07-02T13:30:00.000000001Z" },
		func(q *quote) { q.At = "2025-07-02T13:29:58.999999999Z" },
		func(q *quote) { q.At = "2025-07-02T13:30:00+00:00" },
		func(q *quote) { q.Ask = q.Bid }, func(q *quote) { q.Bid = "101" },
		func(q *quote) { q.Bid = "-1" }, func(q *quote) { q.Ask = "0" },
		func(q *quote) { q.BidSize = "0" }, func(q *quote) { q.AskSize = "1/2" },
		func(q *quote) { q.Ask = "100.1000000001" }, func(q *quote) { q.Symbol = "ETH/USD" },
	} {
		bad := q
		change(&bad)
		i := priced(t, prices(t, bad), f, s).Intents[0]
		if i.Order != nil || i.Deferred != "STALE_OR_MISSING_QUOTE" {
			t.Fatal(bad, i)
		}
	}
	q.At = "2025-07-02T13:29:59Z"
	if priced(t, prices(t, q), f, s).Intents[0].Order == nil {
		t.Fatal("inclusive freshness or spread edge")
	}
	q.Bid = "99.899999999"
	px := prices(t, q)
	if i := priced(t, px, f, s).Intents[0]; i.Order != nil || i.Deferred != "SPREAD_SPIKE_VETO" {
		t.Fatal(i)
	}
	r := recommendations()
	px.Floors = encoded(t, r)
	if priced(t, px, f, s).Intents[0].Order == nil {
		t.Fatal("raised floor did not apply")
	}
	r.Floors[0] = floorRow{"BTC/USD", 15, "180.0000000000000", "20", "200", "CAPPED_HALT_RECOMMENDED"}
	px.Floors = encoded(t, r)
	if priced(t, px, f, s).Intents[0].Deferred != "SPREAD_SPIKE_VETO" {
		t.Fatal("cap halt ignored")
	}
}

func TestInvalidPricingEnvelope(t *testing.T) {
	t.Parallel()
	q := touch("ETH/USD", "99.9", "100")
	for _, px := range []Pricing{
		{Floors: encoded(t, recommendations())}, {Quotes: []byte("null")}, prices(t, q, q),
		{Quotes: []byte(`{"max_age_ms":2,"max_age_ms":4,"quotes":[]}`)},
		{Quotes: encoded(t, collars{MaxAgeMS: 60001, Quotes: []quote{}})},
		prices(t, touch("SPY", "1", "2")),
	} {
		if _, err := px.parse(); err == nil {
			t.Fatal("invalid book accepted")
		}
	}
	for _, change := range []func(*floorRow){
		func(r *floorRow) { r.Current = "19" }, func(r *floorRow) { r.New = "19" },
		func(r *floorRow) { r.New = "31.5" }, func(r *floorRow) { r.New = "201" },
		func(r *floorRow) { r.Matched = 14 }, func(r *floorRow) { r.Symbol = "ETH/USD" },
		func(r *floorRow) { r.Median = "10.0000000000000" },
	} {
		r := recommendations()
		change(&r.Floors[0])
		px := prices(t, q)
		px.Floors = encoded(t, r)
		if _, err := px.parse(); err == nil {
			t.Fatal(r)
		}
	}
}

func TestCollaredRotationAndImmediateExit(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
	s.Positions = []position{{"BTC/USD", "0.003207247", "0.003207247", "100000.000000000"}}
	tight := prices(t, touch("BTC/USD", "99990", "100000"))
	p := priced(t, tight, f, s)
	o := p.Intents[0].Order
	if p.Intents[0].Priority || o.Side != "sell" || o.Type != "limit" || o.Qty.String() != "0.003000000" ||
		o.LimitPrice.String() != "99990.000000000" || p.Intents[1].Deferred != "AWAIT_EXIT" {
		t.Fatal(p)
	}
	f.CryptoHeld = "BTC/USD"
	if i := priced(t, tight, f, s).Intents[0]; i.Order.Qty.String() != "0.000750000" || i.Priority {
		t.Fatal(i)
	}
	f.CryptoHeld = "ETH/USD"
	for _, px := range []Pricing{prices(t), prices(t, touch("BTC/USD", "10", "500000")),
		prices(t, quote{"BTC/USD", "2025-07-01T00:00:00Z", "1", "2", "1", "1"})} {
		if i := priced(t, px, f, s).Intents[0]; i.Order != nil || i.Priority || i.Deferred == "" {
			t.Fatal(i)
		}
		for _, breaker := range []bool{false, true} {
			a, b := f, s
			if breaker {
				b.Equity = "425.00"
			} else {
				a.CryptoHeld = ""
			}
			p = priced(t, px, a, b)
			exit := p.Intents[0]
			if p.Breaker != breaker || !exit.Priority || exit.Order.Type != "market" || exit.Order.LimitPrice != nil ||
				exit.Order.Qty.String() != "0.003000000" || exit.Order.ID != plan(t, a, b).Intents[0].Order.ID {
				t.Fatal(p)
			}
		}
	}
}

func TestReplayLimitGuards(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	f.ETFHeld = ""
	px := prices(t, touch("BTC/USD", "99990", "100000"))
	buy := *priced(t, px, f, s).Intents[0].Order
	for _, bad := range []struct{ qty, price string }{
		{"0.00225", "100001"}, {"0.002250001", "90000"}, {"0.002", "99999"},
	} {
		dir := t.TempDir()
		if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), nil,
			encoded(t, placement(t, buy)), dir, io.Discard); err != nil {
			t.Fatal(err)
		}
		s2 := s
		s2.At = s.At.Add(time.Minute)
		rt := script{report(t, buy, "filled", bad.qty, bad.price, "0")}
		if err := replay(t, dir, f, s2, rt); err == nil {
			t.Fatal(bad)
		}
		checkClaim(t, dir, true)
	}
	for _, bad := range []Order{
		{ID: buy.ID, Symbol: buy.Symbol, Side: "buy", Type: "limit", TIF: "gtc", Qty: buy.Qty},
		{ID: buy.ID, Symbol: buy.Symbol, Side: "buy", Type: "limit", TIF: "gtc", Qty: buy.Qty,
			Notional: buy.Qty, LimitPrice: buy.LimitPrice},
	} {
		rt := placement(t, buy)[1:]
		if _, err := rt.next(t.Context(), http.MethodPost, buy.ID, encoded(t, bad)); err == nil || len(rt) != 1 {
			t.Fatal("invalid request consumed")
		}
	}
}

func TestLimitObservationBounds(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	px := prices(t, touch("GLD", "99.9", "100"))
	o := *priced(t, px, f, s).Intents[0].Order
	for _, side := range []string{"buy", "sell"} {
		o.Side = side
		var a observation
		if err := json.Unmarshal(report(t, o, "filled", "2.25", "100", "0").Body, &a); err != nil || !a.valid(o) {
			t.Fatal(err, a)
		}
		bad, improvement := "100.000000001", "99"
		if side == "sell" {
			bad, improvement = "99.999999999", "101"
		}
		for _, value := range []string{"2.250000001", "2.249999999"} {
			a.Qty = value
			if a.valid(o) {
				t.Fatal(value)
			}
		}
		a.Qty, a.Price = "2.25", bad
		if a.valid(o) {
			t.Fatal("violated price bound")
		}
		a.Price = improvement
		if !a.valid(o) {
			t.Fatal("rejected price improvement")
		}
		prev := a
		prev.Qty, prev.Status = "1", "partially_filled"
		a.Price = "100"
		if incrementWithinLimit(o, prev, a) {
			t.Fatal("averaging hid worse fill")
		}
	}
}

func TestLimitBreakerRecovery(t *testing.T) {
	t.Parallel()
	for _, external := range []bool{false, true} {
		dir := t.TempDir()
		f, s := sample(t, openTime)
		f.ETFHeld = ""
		s.Positions = []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"}}
		px := prices(t, touch("BTC/USD", "99990", "100000"))
		px.Floors = encoded(t, recommendations())
		o := *priced(t, px, f, s).Intents[0].Order
		trigger := s
		trigger.Equity, trigger.At, trigger.PendingBuys = "425.00", s.At.Add(time.Minute), []string{"BTC/USD"}
		if external {
			trigger.PendingSource = &source{f, s}
			trigger.PendingPricing, _ = px.parse()
		} else {
			if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), nil,
				encoded(t, placement(t, o)), dir, io.Discard); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			marker, err := root.ReadFile(o.ID + ".json")
			_ = root.Close()
			if err != nil || !bytes.Equal(marker, encoded(t, o)) {
				t.Fatal(err, string(marker))
			}
		}
		after := s
		after.At, after.Cash = trigger.At.Add(time.Minute), "400.00"
		after.Positions = []position{{"BTC/USD", "0.001204747", "0.001204747", "100000.000000000"}}
		flat, err := reconcile(f, after, true)
		if err != nil {
			t.Fatal(err)
		}
		exit := *flat.Intents[0].Order
		if exit.Type != "market" || exit.Qty.String() != "0.000997500" {
			t.Fatal(exit)
		}
		rt := script{report(t, o, "partially_filled", "0.001", "100000", "25"),
			{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")},
			report(t, o, "canceled", "0.001", "100000", "25")}
		rt = append(rt, placement(t, exit)...)
		if err := prices(t).SimulateWithPost(t.Context(), encoded(t, f), encoded(t, trigger),
			encoded(t, after), encoded(t, rt), dir, io.Discard); err != nil {
			t.Fatal(external, err)
		}
		checkClaim(t, dir, false)
	}
}

func TestEmergencyReplacesOpenRotationLimit(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"breaker", "empty", "partial", "pending", "bad-cash"} {
		t.Run(mode, func(t *testing.T) {
			f, s := sample(t, openTime)
			f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
			s.Positions = []position{{"BTC/USD", "0.003207247", "0.003207247", "100000.000000000"}}
			dir := t.TempDir()
			px := prices(t, touch("BTC/USD", "99990", "100000"))
			sell := *priced(t, px, f, s).Intents[0].Order
			if sell.Type != "limit" || sell.Side != "sell" || sell.Qty.String() != "0.003000000" {
				t.Fatal(sell)
			}
			if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), nil,
				encoded(t, placement(t, sell)), dir, io.Discard); err != nil {
				t.Fatal(err)
			}
			trigger, after := s, s
			trigger.At, after.At = s.At.Add(time.Minute), s.At.Add(2*time.Minute)
			trigger.Positions = []position{{"BTC/USD", "0.003207247", OwnerBTCFloor, "90000.000000000"}}
			if mode == "empty" {
				f.CryptoHeld = ""
			} else {
				trigger.Equity = "425.00"
			}
			last, remaining := report(t, sell, "canceled", "0", "0", "0"), "0.003000000"
			switch mode {
			case "partial":
				last = report(t, sell, "canceled", "0.001", "100000", "25")
				after.Cash, remaining = "599.75", "0.002000000"
				after.Positions = []position{{"BTC/USD", "0.002207247", "0.002207247", "90000.000000000"}}
			case "pending":
				last = report(t, sell, "pending_cancel", "0", "0", "0")
			case "bad-cash":
				after.Cash = "500.01"
			}
			p, err := reconcile(f, after, mode != "empty")
			if err != nil {
				t.Fatal(err)
			}
			exit := *p.Intents[0].Order
			if exit.Type != "market" || exit.Qty.String() != remaining {
				t.Fatal(exit)
			}
			rt := script{report(t, sell, "new", "0", "0", "0"),
				{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")}, last}
			block := mode == "pending" || mode == "bad-cash"
			if !block {
				rt = append(rt, placement(t, exit)...)
			}
			var out bytes.Buffer
			err = prices(t).SimulateWithPost(t.Context(), encoded(t, f), encoded(t, trigger),
				encoded(t, after), encoded(t, rt), dir, &out)
			if (err != nil) != block || !bytes.Contains(out.Bytes(), []byte(exit.ID)) ||
				bytes.Contains(out.Bytes(), []byte(`"submitted"`)) == block {
				t.Fatal(err, out.String())
			}
		})
	}
}

func TestRestingBuyUsesOwnSleeveTarget(t *testing.T) {
	t.Parallel()
	for _, symbol := range []string{"BTC/USD", "GLD"} {
		for _, empty := range []string{"own", "sibling"} {
			t.Run(symbol+"/"+empty, func(t *testing.T) {
				f, s := sample(t, openTime)
				// The buying sleeve is flat. The sibling has an exact target
				// position so clearing only its target produces a sell intent.
				s.Cash = "275.00"
				s.Positions = []position{{"GLD", "2.250000000", "2.250000000", "100.000000000"}}
				if symbol == "GLD" {
					s.Positions = []position{{"BTC/USD", "0.002457247", "0.002457247", "100000.000000000"}}
				}
				dir := t.TempDir()
				px := prices(t, touch(symbol, "99.9", "100"))
				buy := *priced(t, px, f, s).Intents[0].Order
				if buy.Type != "limit" || buy.Side != "buy" || buy.Symbol != symbol {
					t.Fatal(buy)
				}
				if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), nil,
					encoded(t, placement(t, buy)), dir, io.Discard); err != nil {
					t.Fatal(err)
				}
				own := empty == "own"
				if (symbol == "GLD") == own {
					f.ETFHeld = ""
				} else {
					f.CryptoHeld = ""
				}
				trigger, after := s, s
				trigger.At, after.At = s.At.Add(time.Minute), s.At.Add(2*time.Minute)
				trigger.PendingBuys = []string{symbol}
				rt := script{report(t, buy, "new", "0", "0", "0")}
				if own {
					rt = append(rt, reply{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")},
						report(t, buy, "canceled", "0", "0", "0"))
				}
				err := prices(t).SimulateWithPost(t.Context(), encoded(t, f), encoded(t, trigger),
					encoded(t, after), encoded(t, rt), dir, io.Discard)
				if own && err != nil || !own && err != errHold {
					t.Fatal(err)
				}
				root, err := os.OpenRoot(dir)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = root.Close() }()
				c, err := loadCycle(root)
				if err != nil || len(c.Orders) != 1 || c.Orders[0].CancelRequested != own ||
					c.Confirmed.IsZero() == own || c.Orders[0].Last == nil || c.Orders[0].Last.terminal() != own {
					t.Fatal("wrong sleeve cancellation or release", err)
				}
			})
		}
	}
}

func TestRestingTrimCannotBlockSiblingExit(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	s.Equity, s.Cash = "575.00", "50.00"
	s.Positions = []position{{"GLD", "2.250000000", "2.250000000", "100.000000000"},
		{"BTC/USD", "0.003207247", "0.003207247", "100000.000000000"}}
	dir := t.TempDir()
	px := prices(t, touch("BTC/USD", "99990", "100000"))
	trim := *priced(t, px, f, s).Intents[0].Order
	if trim.Type != "limit" || trim.Side != "sell" || trim.Qty.String() != "0.000750000" {
		t.Fatal(trim)
	}
	if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), nil,
		encoded(t, placement(t, trim)), dir, io.Discard); err != nil {
		t.Fatal(err)
	}
	f.ETFHeld = ""
	trigger, after := s, s
	trigger.At, after.At = s.At.Add(time.Minute), s.At.Add(2*time.Minute)
	trigger.Positions = append([]position(nil), s.Positions...)
	trigger.Positions[1].Available = "0.002457247"
	exit := *priced(t, prices(t), f, after).Intents[0].Order
	if exit.Symbol != "GLD" || exit.Type != "market" || exit.Side != "sell" {
		t.Fatal(exit)
	}
	rt := script{report(t, trim, "new", "0", "0", "0"),
		{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")},
		report(t, trim, "canceled", "0", "0", "0")}
	rt = append(rt, placement(t, exit)...)
	var out bytes.Buffer
	if err := prices(t).SimulateWithPost(t.Context(), encoded(t, f), encoded(t, trigger),
		encoded(t, after), encoded(t, rt), dir, &out); err != nil ||
		!bytes.Contains(out.Bytes(), []byte(`"`+exit.ID+`":"submitted"`)) {
		t.Fatal(err, out.String())
	}
}

func TestStrictBookPrecedesMockClaims(t *testing.T) {
	f, s := sample(t, openTime)
	gld := touch("GLD", "99.9", "100")
	btc := touch("BTC/USD", "99990", "100000")
	for _, tc := range []struct {
		name string
		px   Pricing
		post bool
	}{
		{"missing second sleeve", prices(t, gld), false},
		{"stale at post", prices(t, gld, btc), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.px.StrictQuotes = true
			var post []byte
			if tc.post {
				later := s
				later.At = s.At.Add(time.Second + time.Nanosecond)
				post = encoded(t, later)
			}
			var out bytes.Buffer
			err := tc.px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), post, []byte("[]"), dir, &out)
			entries, readErr := os.ReadDir(dir)
			if err != errInput || out.Len() != 0 || readErr != nil || len(entries) != 0 {
				t.Fatal(err, out.String(), entries, readErr)
			}
		})
	}
}

func TestStrictWideBookReplay(t *testing.T) {
	f, s := sample(t, openTime)
	f.ETFHeld = ""
	s.Positions = []position{{"BTC/USD", "0.003207247", "0.003207247", "100000.000000000"}}
	s.Cash = "200.00"
	px := prices(t, touch("BTC/USD", "99000", "101000"))
	px.StrictQuotes = true
	dir := t.TempDir()
	var out bytes.Buffer
	if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), nil, []byte("[]"), dir, &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Plan Plan `json:"plan"`
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || len(result.Plan.Intents) != 1 ||
		result.Plan.Intents[0].Deferred != "SPREAD_SPIKE_VETO" || result.Plan.Intents[0].Order != nil {
		t.Fatal(out.String())
	}
	s.Equity = "425.00"
	s.Cash = "125.00"
	exit := *plan(t, f, s).Intents[0].Order
	p := breakerReplay(t, dir, px, f, s, nil, placement(t, exit))
	if len(p.Intents) != 1 || p.Intents[0].Order == nil || p.Intents[0].Order.ID != exit.ID ||
		p.Intents[0].Order.Qty.String() != "0.003000000" || p.Intents[0].Order.LimitPrice != nil {
		t.Fatal(p)
	}
	checkLatch(t, journal(t, dir), true)
}
