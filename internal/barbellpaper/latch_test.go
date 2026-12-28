package barbellpaper

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
	"time"
)

func overnight(t *testing.T) (forward, snapshot) {
	t.Helper()
	f, s := sample(t, "2025-07-02T20:00:00Z")
	s.Equity, s.Cash = "425.00", "250.00"
	s.Positions = []position{
		{"GLD", "1.000000000", "1.000000000", "175.000000000"},
		{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "90000.000000000"},
	}
	return f, s
}

func nextOpen(t *testing.T) (forward, snapshot) {
	t.Helper()
	f, s := sample(t, "2025-07-03T13:30:00Z")
	s.Equity, s.Cash = "460.00", "250.00"
	s.Positions = []position{
		{"GLD", "1.000000000", "1.000000000", "210.000000000"},
		{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"},
	}
	return f, s
}

func checkLatch(t *testing.T, root *os.Root, want bool) []byte {
	t.Helper()
	info, err := root.Lstat("breaker-latch.json")
	if !want {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unexpected latch", err)
		}
		return nil
	}
	if err != nil || info.Mode() != 0600 {
		t.Fatal("missing or incorrectly protected latch", info, err)
	}
	raw, err := root.ReadFile("breaker-latch.json")
	var envelope struct {
		Trigger json.RawMessage `json:"trigger"`
		Digest  string          `json:"sha256"`
	}
	if err != nil || json.Unmarshal(raw, &envelope) != nil ||
		envelope.Digest != fmt.Sprintf("%x", sha256.Sum256(envelope.Trigger)) ||
		!bytes.Equal(raw, encoded(t, envelope)) {
		t.Fatal("invalid trigger envelope", err, string(raw))
	}
	return raw
}

func breakerReplay(t *testing.T, dir string, px Pricing, f forward, s snapshot, post []byte, rt script) Plan {
	t.Helper()
	var out bytes.Buffer
	if err := px.SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), post, encoded(t, rt), dir, &out); err != nil {
		t.Fatal(err, out.String())
	}
	var result struct {
		Plan Plan              `json:"plan"`
		Mock map[string]string `json:"mock_results"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	p := result.Plan
	if !p.Breaker || !p.Locked || p.Origin != "https://paper-api.alpaca.markets" {
		t.Fatal("lost breaker or Paper boundary", p)
	}
	for _, i := range p.Intents {
		if !i.Priority || i.Target.String() != "0.00" {
			t.Fatal("nonzero target during flatten", i)
		}
		if o := i.Order; o != nil {
			if o.Side != "sell" || o.Type != "market" || o.Notional != nil || o.Qty == nil ||
				result.Mock[o.ID] != "submitted" && result.Mock[o.ID] != "existing" {
				t.Fatal("unexpected breaker order", o, result.Mock)
			}
		}
	}
	return p
}

func deferETF(t *testing.T, dir string, f forward, s snapshot) []byte {
	t.Helper()
	p := breakerReplay(t, dir, Pricing{}, f, s, nil, script{})
	if len(p.Intents) != 1 || p.Intents[0].Symbol != "GLD" ||
		p.Intents[0].Deferred != "NYSE_CLOSED" || p.Intents[0].Order != nil {
		t.Fatal("expected closed ETF exit", p)
	}
	root := journal(t, dir)
	if _, err := root.Lstat(cycleFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("zero-order breach relied on a cycle", err)
	}
	return checkLatch(t, root, true)
}

func TestBreakerLatchOvernight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, equity, reason string
	}{
		{"touch", "425.00", "account_equity"},
		{"below", "424.99", "account_equity"},
		{"receipt", "460.00", "receipt_halted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			root := journal(t, dir)
			f, s := overnight(t)
			s.Equity = tc.equity
			if tc.name == "receipt" {
				f.State, f.Trips = "breaker_halted", 1
			}
			raw := deferETF(t, dir, f, s)
			var record latchEnvelope
			want := breakerLatch{"gelt.barbell.paper.breaker-latch.v1", s.At, tc.reason, s.Equity, f.AsOf, f.State}
			if err := json.Unmarshal(raw, &record); err != nil || record.Trigger != want {
				t.Fatal("lost trigger evidence", err, record)
			}
			next, open := nextOpen(t)
			pre := open
			pre.At = open.At.Add(-time.Nanosecond)
			if !bytes.Equal(raw, deferETF(t, dir, next, pre)) {
				t.Fatal("replaced original breach")
			}
			// A later, apparently flat fixture alone proves no sale.
			flat := pre
			flat.Positions = open.Positions[1:]
			breakerReplay(t, dir, Pricing{}, next, flat, nil, script{})
			checkLatch(t, root, true)

			forced, err := reconcile(next, open, true)
			if err != nil {
				t.Fatal(err)
			}
			sell := *forced.Intents[0].Order
			px := prices(t) // No quote can downgrade or reprice a priority exit.
			p := breakerReplay(t, dir, px, next, open, nil, placement(t, sell))
			if len(p.Intents) != 1 || p.Intents[0].Order.ID != sell.ID ||
				sell.Qty.String() != "1.000000000" || sell.TIF != "day" {
				t.Fatal("wrong opening order", p)
			}
			existing := report(t, sell, "new", "0", "0", "0")
			breakerReplay(t, dir, px, next, open, nil, script{existing})
			if !bytes.Equal(raw, checkLatch(t, root, true)) {
				t.Fatal("acknowledgement changed latch")
			}
			flat.At = open.At.Add(time.Minute)
			flat.Cash = "459.99"
			filled := script{report(t, sell, "filled", "1", "210", "0")}
			if !errors.Is(replay(t, dir, next, flat, filled), errHold) {
				t.Fatal("accepted unexplained cash")
			}
			checkLatch(t, root, true)
			flat.Cash = "460.00"
			breakerReplay(t, dir, Pricing{}, next, flat, nil, filled)
			checkLatch(t, root, false)
			// Model a crash between durable settlement and latch unlink.
			if err := root.WriteFile(latchFile, raw, 0600); err != nil {
				t.Fatal(err)
			}
			flat.At = flat.At.Add(time.Minute)
			breakerReplay(t, dir, Pricing{}, next, flat, nil, script{})
			checkLatch(t, root, false)
			fills, err := root.ReadFile("paper.jsonl")
			if err != nil || bytes.Count(fills, []byte{'\n'}) != 1 {
				t.Fatal("duplicate or lost fill", err)
			}
			// Only a subsequent invocation can resume ordinary buying.
			flat.At = flat.At.Add(time.Minute)
			regular := plan(t, next, flat)
			first, second := regular.Intents[0].Order, regular.Intents[1].Order
			if first.Side != "buy" || second.Side != "buy" || regular.Remaining.String() != "50.00" {
				t.Fatal(regular)
			}
			if err := replay(t, dir, next, flat, append(placement(t, *first), placement(t, *second)...)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBreakerLatchEqualConfirmation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := journal(t, dir)
	f, breach := overnight(t)
	opening := breach
	opening.At = breach.At.Add(-time.Hour)
	sell := *plan(t, f, opening).Intents[0].Order
	breakerReplay(t, dir, Pricing{}, f, opening, nil, placement(t, sell))
	flat := breach
	flat.Equity, flat.Cash, flat.Positions = "460.00", "460.00", breach.Positions[1:]
	breakerReplay(t, dir, Pricing{}, f, flat, nil, script{report(t, sell, "filled", "1", "210", "0")})
	checkLatch(t, root, false)

	// A new $425 breach at the exact confirmation time reports GLD again.
	// Returning to the earlier $460 balances proves no second sale.
	if err := replay(t, dir, f, breach, script{}); !errors.Is(err, errHold) {
		t.Fatal("conflicting close accepted", err)
	}
	raw := checkLatch(t, root, true)
	flat.At = flat.At.Add(time.Second)
	breakerReplay(t, dir, Pricing{}, f, flat, nil, script{})
	if !bytes.Equal(raw, checkLatch(t, root, true)) {
		t.Fatal("equal-time confirmation changed the new latch")
	}

	next, open := nextOpen(t)
	forced, err := reconcile(next, open, true)
	if err != nil {
		t.Fatal(err)
	}
	exit := *forced.Intents[0].Order
	breakerReplay(t, dir, Pricing{}, next, open, nil, placement(t, exit))
	checkLatch(t, root, true)
	flat.At = open.At.Add(time.Second)
	breakerReplay(t, dir, Pricing{}, next, flat, nil, script{report(t, exit, "filled", "1", "210", "0")})
	checkLatch(t, root, false)
}

func TestBreakerLatchLaterPostInSameInvocation(t *testing.T) {
	t.Parallel()
	dir, f, trigger, buy := seed(t)
	post := trigger
	trigger.Equity, trigger.PendingBuys = "425.00", []string{buy.Symbol}
	post.At = trigger.At.Add(time.Second)
	rt := script{
		report(t, buy, "new", "0", "0", "0"),
		{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")},
		report(t, buy, "canceled", "0", "0", "0"),
	}
	p := breakerReplay(t, dir, Pricing{}, f, trigger, encoded(t, post), rt)
	if len(p.Intents) != 0 {
		t.Fatal("reentered during settlement", p)
	}
	checkClaim(t, dir, false)
	checkLatch(t, journal(t, dir), false)
}

func TestBreakerLatchCryptoRebound(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := journal(t, dir)
	f, s := overnight(t)
	s.Cash = "241.00"
	s.Positions[1].Qty, s.Positions[1].Available = "0.000307247", "0.000307247"
	p := breakerReplay(t, dir, Pricing{}, f, s, nil, script{})
	if len(p.Intents) != 2 || p.Intents[0].Deferred != "CRYPTO_MINIMUM" || p.Intents[1].Deferred != "NYSE_CLOSED" {
		t.Fatal(p)
	}
	raw := checkLatch(t, root, true)
	next, open := nextOpen(t)
	open.Positions, open.Cash = s.Positions, s.Cash
	open.Positions[0].Price = "199.000000000"
	open.Positions[1].Price = "200000.000000000"
	forced, err := reconcile(next, open, true)
	if err != nil {
		t.Fatal(err)
	}
	btc, etf := *forced.Intents[0].Order, *forced.Intents[1].Order
	p = breakerReplay(t, dir, Pricing{}, next, open, nil, append(placement(t, btc), placement(t, etf)...))
	if len(p.Intents) != 2 || p.Intents[0].Order.Qty.String() != "0.000100000" ||
		btc.Symbol != "BTC/USD" || btc.TIF != "gtc" || etf.Symbol != "GLD" {
		t.Fatal("BTC floor or dual exit violated", p)
	}
	sold := report(t, btc, "filled", "0.0001", "200000", "25")
	stock := report(t, etf, "filled", "1", "199", "0")
	stock.Body = bytes.Replace(stock.Body, []byte(uuid), []byte("12345678-1234-1234-1234-123456789abc"), 1)
	after := open
	after.At, after.Cash = open.At.Add(time.Minute), "459.95"
	after.Positions = []position{}
	if !errors.Is(replay(t, dir, next, after, script{sold, stock}), errHold) {
		t.Fatal("accepted missing owner BTC")
	}
	if !bytes.Equal(raw, checkLatch(t, root, true)) {
		t.Fatal("balance mismatch dropped latch")
	}
	after.Positions = []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "200000.000000000"}}
	breakerReplay(t, dir, Pricing{}, next, after, nil, script{sold, stock})
	checkLatch(t, root, false)
}

func TestBreakerLatchCancelBeforeExit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := journal(t, dir)
	f, breach := overnight(t)
	raw := deferETF(t, dir, f, breach)
	sourceReceipt, opening := sample(t, openTime)
	opening.Positions, opening.Cash = breach.Positions, breach.Cash
	opening.Positions[0].Price = "225.000000000"
	buy := *plan(t, sourceReceipt, opening).Intents[0].Order
	next, trigger := nextOpen(t)
	trigger.PendingBuys = []string{"BTC/USD"}
	trigger.PendingSource = &source{sourceReceipt, opening}
	after := trigger
	after.At = trigger.At.Add(time.Second)
	after.PendingBuys, after.PendingSource = nil, nil
	forced, err := reconcile(next, after, true)
	if err != nil {
		t.Fatal(err)
	}
	sell := *forced.Intents[0].Order
	cancel := reply{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")}
	pending := script{report(t, buy, "new", "0", "0", "0"), cancel, report(t, buy, "pending_cancel", "0", "0", "0")}
	err = SimulateWithPost(t.Context(), encoded(t, next), encoded(t, trigger), encoded(t, after), encoded(t, pending), dir, io.Discard)
	if !errors.Is(err, errHold) {
		t.Fatal("nonterminal cancel released exit", err)
	}
	checkClaim(t, dir, true)
	if _, err = root.Lstat(sell.ID + ".json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("flatten preceded terminal GET", err)
	}
	if !bytes.Equal(raw, checkLatch(t, root, true)) {
		t.Fatal("cancel changed latch")
	}
	terminal := script{report(t, buy, "canceled", "0", "0", "0")}
	p := breakerReplay(t, dir, Pricing{}, next, trigger, encoded(t, after), append(terminal, placement(t, sell)...))
	if len(p.Intents) != 1 || p.Intents[0].Order.ID != sell.ID {
		t.Fatal(p)
	}
	checkClaim(t, dir, false)
	checkLatch(t, root, true)
	flat := after
	flat.At, flat.Cash, flat.Positions = after.At.Add(time.Second), "460.00", after.Positions[1:]
	breakerReplay(t, dir, Pricing{}, next, flat, nil, script{report(t, sell, "filled", "1", "210", "0")})
	checkLatch(t, root, false)
}

func TestBreakerLatchIntegrity(t *testing.T) {
	t.Parallel()
	f, s := overnight(t)
	raw := deferETF(t, t.TempDir(), f, s)
	next, open := nextOpen(t)
	for _, mode := range []string{
		"empty", "torn", "garbage", "extra", "duplicate", "whitespace", "digest",
		"schema", "reason", "equity", "state", "future-bar", "permissions", "symlink", "dangling", "directory",
	} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			root := journal(t, dir)
			bad := raw
			var err error
			switch mode {
			case "empty":
				bad = []byte{}
			case "torn":
				bad = raw[:len(raw)/2]
			case "garbage":
				bad = []byte("not JSON")
			case "extra", "duplicate":
				key := "other"
				if mode == "duplicate" {
					key = "sha256"
				}
				bad = append([]byte(`{"`+key+`":"",`), raw[1:]...)
			case "whitespace":
				bad = append([]byte(" "), raw...)
			case "digest":
				bad = bytes.Replace(raw, []byte("425.00"), []byte("424.00"), 1)
			case "schema", "reason", "equity", "state", "future-bar":
				var record latchEnvelope
				if err = json.Unmarshal(raw, &record); err != nil {
					t.Fatal(err)
				}
				switch mode {
				case "schema":
					record.Trigger.Schema += ".unknown"
				case "reason":
					record.Trigger.Reason = "receipt_halted"
				case "equity":
					record.Trigger.Equity = "425.01"
				case "state":
					record.Trigger.State = "unknown"
				case "future-bar":
					record.Trigger.Bar = next.AsOf
				}
				bad, err = record.Trigger.encode()
			case "directory":
				bad, err = nil, root.Mkdir(latchFile, 0700)
			case "symlink", "dangling":
				if mode == "symlink" {
					if err = root.WriteFile("target", raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
				bad, err = nil, root.Symlink("target", latchFile)
			}
			if err != nil {
				t.Fatal(err)
			}
			if bad != nil {
				if err = root.WriteFile(latchFile, bad, 0600); err != nil {
					t.Fatal(err)
				}
				if mode == "permissions" {
					if err = root.Chmod(latchFile, 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, err := root.Lstat(latchFile)
			if err != nil {
				t.Fatal(err)
			}
			for _, pair := range []struct {
				f forward
				s snapshot
			}{{next, open}, {f, s}} {
				var out bytes.Buffer
				err = Simulate(t.Context(), encoded(t, pair.f), encoded(t, pair.s), []byte("[]"), dir, &out)
				if !errors.Is(err, errHold) || out.Len() != 0 {
					t.Fatal("planned against invalid latch", err, out.String())
				}
			}
			info, err := root.Lstat(latchFile)
			if err != nil || !os.SameFile(info, before) || info.Mode() != before.Mode() {
				t.Fatal("replaced or removed suspect marker", err)
			}
			if bad != nil {
				if data, err := root.ReadFile(latchFile); err != nil || !bytes.Equal(bad, data) {
					t.Fatal("modified corrupt evidence", err)
				}
			}
		})
	}
}

func TestBreakerLatchBoundaryAndFailures(t *testing.T) {
	t.Parallel()
	f, s := overnight(t)
	f.CryptoHeld = ""
	s.Equity = "425.000001"
	dir := t.TempDir()
	root := journal(t, dir)
	// The CLI contract rejects sub-cent Paper balances. In particular,
	// never round an invalid input to a valid breaker touch.
	if !errors.Is(replay(t, dir, f, s, script{}), errInput) {
		t.Fatal("accepted sub-cent equity")
	}
	checkLatch(t, root, false)
	s.Equity = "425.01"
	if plan(t, f, s).Breaker || replay(t, dir, f, s, script{}) != nil {
		t.Fatal("premature breaker")
	}
	checkLatch(t, root, false)
	after := s
	after.Equity, after.At = "425.00", s.At.Add(time.Minute)
	err := SimulateWithPost(t.Context(), encoded(t, f), encoded(t, s), encoded(t, after), []byte("[]"), dir, io.Discard)
	if !errors.Is(err, errHold) {
		t.Fatal("unbound post accepted", err)
	}
	raw := checkLatch(t, root, true)
	if !bytes.Contains(raw, []byte(after.At.Format(time.RFC3339))) {
		t.Fatal("wrong trigger clock")
	}
	if !errors.Is(replay(t, dir, f, s, script{}), errHold) {
		t.Fatal("accepted stale pre-breach account")
	}
	for _, mode := range []string{"bad-post", "bad-script", "torn-cycle", "orphan-claim"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			root := journal(t, dir)
			var post []byte
			replies := []byte("[]")
			want := errInput
			switch mode {
			case "bad-post":
				post = []byte("{")
			case "bad-script":
				replies = nil
			default:
				name := cycleFile
				if mode == "orphan-claim" {
					name = "etf-buy.json"
				}
				if err := root.WriteFile(name, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
				want = errHold
			}
			err := SimulateWithPost(t.Context(), encoded(t, f), encoded(t, after), post, replies, dir, io.Discard)
			if !errors.Is(err, want) {
				t.Fatal(err)
			}
			checkLatch(t, root, true)
		})
	}
}

func TestBreakerLatchConcurrentDeferral(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f, s := overnight(t)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, equity := range []string{"425.00", "424.99", "424.50"} {
		trigger := s
		trigger.Equity = equity
		wg.Go(func() {
			<-start
			if err := replay(t, dir, f, trigger, script{}); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	raw := checkLatch(t, journal(t, dir), true)
	s.At, s.Equity = s.At.Add(time.Minute), "410.00"
	if !bytes.Equal(raw, deferETF(t, dir, f, s)) {
		t.Fatal("later breach changed original trigger")
	}
}

func TestBreakerLatchPartialExitAcrossHoliday(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := journal(t, dir)
	f, s := overnight(t)
	raw := deferETF(t, dir, f, s)
	next, open := nextOpen(t)
	forced, err := reconcile(next, open, true)
	if err != nil {
		t.Fatal(err)
	}
	first := *forced.Intents[0].Order
	breakerReplay(t, dir, Pricing{}, next, open, nil, placement(t, first))

	// A terminal partial fill at the July 3 early close releases the order,
	// but the remaining half share has no executable order until July 7.
	closeTime := open
	closeTime.At = open.At.Add(3*time.Hour + 30*time.Minute)
	closeTime.Positions[0].Qty, closeTime.Positions[0].Available = "0.500000000", "0.500000000"
	closeTime.Cash = "355.00"
	partial := report(t, first, "expired", "0.5", "210", "0")
	p := breakerReplay(t, dir, Pricing{}, next, closeTime, nil, script{partial})
	if len(p.Intents) != 1 || p.Intents[0].Deferred != "NYSE_CLOSED" {
		t.Fatal("lost residual after early close", p)
	}
	holiday := closeTime
	holiday.At = holiday.At.Add(24 * time.Hour)
	// An expired active receipt cannot authorize an entry. It can still
	// express the latched priority exit on a closed session.
	p = breakerReplay(t, dir, Pricing{}, next, holiday, nil, script{})
	if len(p.Intents) != 1 || p.Intents[0].Deferred != "NYSE_CLOSED" || !bytes.Equal(raw, checkLatch(t, root, true)) {
		t.Fatal("lost breaker on holiday", p)
	}

	monday, reopen := sample(t, "2025-07-07T13:30:00Z")
	reopen.Cash, reopen.Positions = closeTime.Cash, closeTime.Positions
	forced, err = reconcile(monday, reopen, true)
	if err != nil {
		t.Fatal(err)
	}
	last := *forced.Intents[0].Order
	if last.ID == first.ID || last.Qty.String() != "0.500000000" {
		t.Fatal(last)
	}
	breakerReplay(t, dir, Pricing{}, monday, reopen, nil, placement(t, last))
	checkLatch(t, root, true)
	flat := reopen
	flat.At, flat.Cash, flat.Positions = reopen.At.Add(time.Minute), "460.00", reopen.Positions[1:]
	breakerReplay(t, dir, Pricing{}, monday, flat, nil, script{report(t, last, "filled", "0.5", "210", "0")})
	checkLatch(t, root, false)

	// A fresh, orderless breach must outlive that older flat confirmation.
	flat.At, flat.Equity = flat.At.Add(time.Minute), "425.00"
	breakerReplay(t, dir, Pricing{}, monday, flat, nil, script{})
	checkLatch(t, root, true)
	flat.At, flat.Equity = flat.At.Add(time.Minute), "460.00"
	breakerReplay(t, dir, Pricing{}, monday, flat, nil, script{})
	checkLatch(t, root, true)
}
