package barbellpaper

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func replayBar(t *testing.T, at, target, cash, units string) collarSession {
	t.Helper()
	f, s := sample(t, at)
	f.ETFHeld, f.CryptoHeld = target, ""
	s.Cash = cash
	s.Positions = []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"}}
	if units != "" {
		s.Positions = append(s.Positions, position{"GLD", units, units, "100.000000000"})
	}
	book := collars{MaxAgeMS: 1000, Quotes: []quote{{"GLD", at, "99.9", "100", "5", "5"}}}
	after := s
	after.At = s.At.Add(time.Second)
	after.Positions = append([]position(nil), s.Positions...)
	return collarSession{f, s, book, []observation{}, after}
}

func replayResult(t *testing.T, s *collarSession, force bool, status, qty, price string) {
	t.Helper()
	p, err := planAccount(s.Forward, s.Before, force, &s.Book, nil)
	if err != nil || len(p.Intents) != 1 || p.Intents[0].Order == nil {
		t.Fatal(p, err)
	}
	o := p.Intents[0].Order
	s.Results = []observation{{
		acknowledgement: acknowledgement{o.ID, o.Symbol, o.Side, status},
		Broker:          fmt.Sprintf("12345678-1234-1234-1234-%012d", s.Before.At.Day()),
		Qty:             qty, Price: price, Fee: "0", Closed: status == "partially_filled",
	}}
}

func partialBundle(t *testing.T) collarBundle {
	t.Helper()
	a := replayBar(t, openTime, "GLD", "500.00", "")
	b := replayBar(t, "2025-07-03T13:30:00Z", "GLD", "387.6125", "1.125000000")
	replayResult(t, &a, false, "partially_filled", "1.125", "99.9")
	a.After.Cash = b.Before.Cash
	a.After.Positions = append([]position(nil), b.Before.Positions...)
	replayResult(t, &b, false, "filled", "1.125", "100")
	b.After.Cash = "275.1125"
	b.After.Positions[1].Qty, b.After.Positions[1].Available = "2.250000000", "2.250000000"
	return collarBundle{"gelt.synthetic.collar_replay.v1", true, []collarSession{a, b}}
}

func TestCollarReplayPartial(t *testing.T) {
	b := partialBundle(t)
	r, err := AuditCollarReplay(encoded(t, b))
	if err != nil || r.Sessions != 2 || r.Fills != 2 || r.MedianDrift.String() != "5.000000000000" ||
		r.P95Drift.String() != "10.000000000000" || r.MedianCompletion.String() != "7500.000000000000" ||
		r.MaxUnfinished != "112.50" || !r.Locked || !r.FloorIntact || !r.LatchPreserved {
		t.Fatal(r, err)
	}
	// A zero fill contributes exposure, never a zero price drift.
	s := &b.Sessions[1]
	replayResult(t, s, false, "expired", "0", "0")
	s.After.Positions = s.Before.Positions
	s.After.Cash = s.Before.Cash
	r, err = AuditCollarReplay(encoded(t, b))
	if err != nil || r.Fills != 1 || r.MedianDrift.String() != "10.000000000000" ||
		r.MedianCompletion.String() != "2500.000000000000" {
		t.Fatal(r, err)
	}
}

func TestCollarReplayPriority(t *testing.T) {
	for _, breaker := range []bool{false, true} {
		a := replayBar(t, openTime, "QQQ", "275.00", "2.250000000")
		a.Book.Quotes[0].Bid = "90"
		a.Book.Quotes = append(a.Book.Quotes, touch("QQQ", "99.9", "100"))
		closed := replayBar(t, "2025-07-03T18:00:00Z", "", "275.00", "2.250000000")
		exit := replayBar(t, "2025-07-07T13:30:00Z", "", "275.00", "2.250000000")
		if breaker {
			closed.Before.Equity = "425.00"
			closed.Forward.ETFHeld, exit.Forward.ETFHeld = "GLD", "GLD"
		}
		closed.Book.Quotes[0].Bid, exit.Book.Quotes[0].Bid = "90", "90"
		replayResult(t, &exit, breaker, "filled", "2.25", "99")
		exit.After.Cash = "497.75"
		exit.After.Positions = exit.After.Positions[:1]
		next := replayBar(t, "2025-07-08T13:30:00Z", "GLD", "497.75", "")
		next.Book.Quotes[0].At = "2025-07-08T13:29:58.999999999Z"
		b := collarBundle{"gelt.synthetic.collar_replay.v1", true, []collarSession{a, closed, exit, next}}
		r, err := AuditCollarReplay(encoded(t, b))
		if err != nil || r.Fills != 1 || r.Wide != 1 || r.Stale != 1 || !r.LatchPreserved ||
			r.MedianDrift.String() != "100.000000000000" || r.MaxUnfinished != "0.00" {
			t.Fatal(breaker, r, err)
		}
	}
}

func TestCollarReplayBTCFloor(t *testing.T) {
	a := replayBar(t, "2025-07-02T21:00:00Z", "", "275.00", "")
	a.Before.Positions[0].Qty, a.Before.Positions[0].Available = "0.002457247", "0.002457247"
	a.Book.Quotes = []quote{{"BTC/USD", "2025-07-02T21:00:00Z", "95000", "100000", "1", "1"}}
	replayResult(t, &a, false, "filled", "0.00225", "100000")
	a.Results[0].Fee = "25"
	a.After.Cash = "499.4375"
	b := replayBar(t, "2025-07-03T13:30:00Z", "", "499.4375", "")
	bundle := collarBundle{"gelt.synthetic.collar_replay.v1", true, []collarSession{a, b}}
	if r, err := AuditCollarReplay(encoded(t, bundle)); err != nil || !r.FloorIntact || r.Wide != 0 || r.Fills != 1 {
		t.Fatal(r, err)
	}
	bundle.Sessions[0].After.Positions[0].Qty = "0.000207246"
	if _, err := AuditCollarReplay(encoded(t, bundle)); err == nil {
		t.Fatal("lost protected BTC")
	}
}

func TestCollarReplayReject(t *testing.T) {
	for name, change := range map[string]func(*collarSession, *collarSession){
		"active after breach": func(a, b *collarSession) { a.Forward.MaxDD = "20.000000" },
		"duplicate bar":       func(a, b *collarSession) { b.Forward = a.Forward },
		"lock":                func(a, b *collarSession) { b.Forward.Locked = false },
		"broker replay":       func(a, b *collarSession) { b.Results[0].Broker = a.Results[0].Broker },
		"wrong order":         func(a, b *collarSession) { a.Results[0].ID = b.Results[0].ID },
		"open partial":        func(a, b *collarSession) { a.Results[0].Closed = false },
		"overfill":            func(a, b *collarSession) { a.Results[0].Qty = "2.251" },
		"limit":               func(a, b *collarSession) { a.Results[0].Price = "100.000000001" },
		"cash discontinuity":  func(a, b *collarSession) { b.Before.Cash = "400.00"; b.After.Cash = "287.50" },
		"unsettled":           func(a, b *collarSession) { b.After.Cash = "275.11" },
		"future":              func(a, b *collarSession) { a.Book.Quotes[0].At = a.After.At.Format(time.RFC3339) },
		"stale sibling": func(a, b *collarSession) {
			a.Book.Quotes = append(a.Book.Quotes, quote{"QQQ", "2025-07-02T13:29:58Z", "1", "2", "1", "1"})
		},
		"after breach":  func(a, b *collarSession) { a.After.Equity = "425.00" },
		"bad book":      func(a, b *collarSession) { a.Book.Quotes[0].Ask = "99" },
		"missing floor": func(a, b *collarSession) { a.Before.Positions = []position{} },
	} {
		t.Run(name, func(t *testing.T) {
			b := partialBundle(t)
			change(&b.Sessions[0], &b.Sessions[1])
			if r, err := AuditCollarReplay(encoded(t, b)); err == nil || r != (CollarAudit{}) {
				t.Fatal(r, err)
			}
		})
	}
}

func TestCollarReplayPartialFlatten(t *testing.T) {
	a := replayBar(t, openTime, "GLD", "275.00", "2.250000000")
	a.Before.Equity = "424.99"
	replayResult(t, &a, false, "partially_filled", "1", "100")
	b := replayBar(t, "2025-07-03T13:30:00Z", "GLD", "375.00", "1.250000000")
	a.After.Cash = b.Before.Cash
	a.After.Positions = b.Before.Positions
	b.Book.Quotes[0].Bid = "90"
	replayResult(t, &b, true, "filled", "1.25", "100")
	b.After.Cash = "500.00"
	b.After.Positions = b.After.Positions[:1]
	bundle := collarBundle{"gelt.synthetic.collar_replay.v1", true, []collarSession{a, b}}
	r, err := AuditCollarReplay(encoded(t, bundle))
	if err != nil || !r.LatchPreserved || r.Wide != 0 || r.Fills != 2 || r.MaxUnfinished != "125.00" ||
		r.MedianCompletion.String() != "7222.222222222222" {
		t.Fatal(r, err)
	}
}

func TestCollarReplayDrawdown(t *testing.T) {
	f, _ := sample(t, openTime)
	f.MaxDD = "15.000000"
	f.Equity = "425.00"
	episode := func(low, depth string) []json.RawMessage {
		return []json.RawMessage{json.RawMessage(fmt.Sprintf(`{"peak_date":"2025-06-30","trough_date":"2025-07-01","recovery_date":"","recovered":false,"peak_equity":"500","trough_equity":"%s","drawdown_pct":"%s","peak_to_trough_sessions":1,"duration_sessions":1}`, low, depth))}
	}
	f.Episodes = episode("425.000002", "0.149999996")
	if !replayDrawdownValid(f) {
		t.Fatal("rounded display triggered breaker")
	}
	f.Episodes = episode("425", "0.15")
	if replayDrawdownValid(f) {
		t.Fatal("accepted exact breach without trip")
	}
	f.Trips, f.State = 1, "breaker_halted"
	if !replayDrawdownValid(f) {
		t.Fatal("refused valid trip")
	}
	f.Episodes = episode("425.000002", "0.15")
	if replayDrawdownValid(f) {
		t.Fatal("forged depth")
	}
	f.Episodes = nil
	if !replayDrawdownValid(f) {
		t.Fatal("refused legacy trip")
	}
	f.Trips, f.State = 0, "active"
	if replayDrawdownValid(f) {
		t.Fatal("legacy receipt lacks exact evidence")
	}
}
