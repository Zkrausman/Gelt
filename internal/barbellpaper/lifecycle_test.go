package barbellpaper

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const uuid = "01234567-89ab-cdef-8123-456789abcdef"

func TestCappedCore(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	for _, tc := range []struct {
		strategy, etf, crypto string
		ok                    bool
	}{
		{f.Strategy, "300.00", "150.00", true}, {f.Strategy, "225.00", "150.00", false},
		{cappedCore, "225.00", "150.00", true}, {cappedCore, "150.00", "300.00", true},
		{cappedCore, "175.00", "200.00", true}, {cappedCore, "225.01", "150.00", false},
		{cappedCore, "150.00", "300.01", false}, {cappedCore, "149.99", "225.00", false},
		{cappedCore, "210.00", "149.99", false}, {cappedCore, "200.00", "250.01", false},
		{"unknown", "225.00", "225.00", false},
	} {
		a := f
		a.Strategy, a.ETF, a.Crypto = tc.strategy, tc.etf, tc.crypto
		if _, err := Reconcile(encoded(t, a), encoded(t, s)); (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
	dates, err := sessions(f.AsOf)
	if err != nil || len(dates) < 121 {
		t.Fatal(err)
	}
	f.ETFBars, f.Bars = 121, 1
	f.ETFFirst, f.CryptoFirst = dates[len(dates)-121].Truncate(24*time.Hour), f.AsOf.AddDate(0, 0, -1)
	if f.valid() {
		t.Fatal("v1 pre-roll")
	}
	f.Strategy = cappedCore
	if !f.valid() {
		t.Fatal("capped core pre-roll")
	}
	f.Mode = "fixed"
	if f.valid() {
		t.Fatal("fixed mode")
	}
}

func query(o Order) string { return origin + "/v2/orders:by_client_order_id?client_order_id=" + o.ID }
func placement(t *testing.T, o Order) script {
	t.Helper()
	miss := absent()
	miss.URL = query(o)
	return script{miss, {URL: origin + "/v2/orders", Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "new"})}}
}

func report(t *testing.T, o Order, status, qty, price, fee string) reply {
	t.Helper()
	a := observation{acknowledgement{o.ID, o.Symbol, o.Side, status}, uuid, qty, price, fee, false}
	return reply{URL: query(o), Code: 200, Body: encoded(t, a)}
}

func replay(t *testing.T, dir string, f forward, s snapshot, rt script) error {
	t.Helper()
	return Simulate(t.Context(), encoded(t, f), encoded(t, s), encoded(t, rt), dir, io.Discard)
}

func seed(t *testing.T) (string, forward, snapshot, Order) {
	t.Helper()
	f, s := sample(t, openTime)
	f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
	o := *plan(t, f, s).Intents[0].Order
	dir := t.TempDir()
	if err := replay(t, dir, f, s, placement(t, o)); err != nil {
		t.Fatal(err)
	}
	s.At = s.At.Add(time.Hour)
	return dir, f, s, o
}

func checkClaim(t *testing.T, dir string, want bool) {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, "crypto-buy.json"))
	if want && err != nil || !want && !errors.Is(err, os.ErrNotExist) {
		t.Fatal("claim", want, err)
	}
}

func TestOrderStates(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"accepted", "new", "pending_new", "pending_cancel", "pending_replace", "accepted_for_bidding", "partially_filled", "mystery", "canceled", "expired", "rejected", "filled", "closed-partial"} {
		t.Run(status, func(t *testing.T) {
			dir, f, s, o := seed(t)
			r := report(t, o, status, "0", "0", "0")
			settled := status == "canceled" || status == "expired" || status == "rejected"
			if status == "filled" || status == "partially_filled" || status == "closed-partial" {
				qty := "1.000000000"
				s.Cash = "400.00"
				if status == "filled" {
					qty, s.Cash = "2.250000000", "275.00"
				}
				s.Positions = []position{{o.Symbol, qty, qty, "100.000000000"}}
				r = report(t, o, status, qty, "100", "0")
				if status == "closed-partial" {
					r.Body = encoded(t, observation{acknowledgement{o.ID, o.Symbol, o.Side, "partially_filled"}, uuid, qty, "100", "0", true})
				}
				settled = status != "partially_filled"
			}
			if err := replay(t, dir, f, s, script{r}); (err == nil) != settled {
				t.Fatal(status, err)
			}
			checkClaim(t, dir, !settled)
		})
	}
}

func TestNetCryptoPrecision(t *testing.T) {
	t.Parallel()
	dir, f, s, o := seed(t)
	s.Cash = "399.9999999"
	s.Positions = []position{{o.Symbol, "0.9975000009975", "0.9975000009975", "100.000000000"}}
	if err := replay(t, dir, f, s, script{report(t, o, "canceled", "1.000000001", "100", "25")}); err != nil {
		t.Fatal(err)
	}
	checkClaim(t, dir, false)
	if data, err := journal(t, dir).ReadFile("paper.jsonl"); err != nil || !bytes.Contains(data, []byte(o.ID)) {
		t.Fatal("missing fill", err)
	}
}

func TestContradictoryAcknowledgement(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f, s := sample(t, openTime)
	f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
	o := *plan(t, f, s).Intents[0].Order
	rt := placement(t, o)
	rt[1].Body = encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "filled"})
	if err := replay(t, dir, f, s, rt); err != nil {
		t.Fatal(err)
	}
	s.At = s.At.Add(time.Hour)
	if replay(t, dir, f, s, script{report(t, o, "canceled", "0", "0", "0")}) == nil {
		t.Fatal("lost fill acknowledgement")
	}
	checkClaim(t, dir, true)
}

func TestReconcileAndReenter(t *testing.T) {
	t.Parallel()
	dir, _, _, o := seed(t)
	f, s := sample(t, "2025-07-03T15:00:00Z")
	f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
	s.Positions = []position{{o.Symbol, "0.997500000", "0.997500000", "100.000000000"}}
	s.Cash = "400.00"
	r := report(t, o, "canceled", "1", "100", "25")
	for _, bad := range []snapshot{{At: s.At, Cash: "399.99", Equity: s.Equity, Positions: s.Positions}, {At: s.At, Cash: s.Cash, Equity: s.Equity, Positions: []position{}}} {
		if replay(t, dir, f, bad, script{r}) == nil {
			t.Fatal("balance mismatch")
		}
		checkClaim(t, dir, true)
	}
	next := *plan(t, f, s).Intents[0].Order
	if err := replay(t, dir, f, s, append(script{r}, placement(t, next)...)); err != nil {
		t.Fatal(err)
	}
	root := journal(t, dir)
	marker, err := root.ReadFile("crypto-buy.json")
	if err != nil || !bytes.Equal(marker, encoded(t, next)) || next.ID == o.ID {
		t.Fatal("new claim", err)
	}
	data, err := root.ReadFile("paper.jsonl")
	var line fill
	if err != nil || json.Unmarshal(data, &line) != nil || line.Key != o.ID || line.Fee != "25" || line.Bar != f.AsOf.AddDate(0, 0, -1) {
		t.Fatal(err, string(data))
	}
	if appendFills(root, []fill{line}) != nil {
		t.Fatal("fill recovery")
	}
	again, err := root.ReadFile("paper.jsonl")
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("duplicate fill")
	}
}

func TestTornOrAmbiguous(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"cycle.json", "crypto-buy.json", "order", "missing", "redirect", "wrong-origin"} {
		dir, f, s, o := seed(t)
		r := report(t, o, "canceled", "0", "0", "0")
		switch name {
		case "missing":
			r.Body = encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "canceled"})
		case "redirect":
			r.Code = 307
		case "wrong-origin":
			r.URL = "https://wrong.invalid/v2/orders"
		default:
			if name == "order" {
				name = o.ID + ".json"
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if replay(t, dir, f, s, script{r}) == nil {
			t.Fatal(name)
		}
		checkClaim(t, dir, true)
	}
}

func TestReplaySellLookupOnly(t *testing.T) {
	t.Parallel()
	f, s := sample(t, openTime)
	s.Equity = "425.00"
	s.Positions = []position{{"BTC/USD", "0.002707247", "0.002707247", "100000.000000000"}}
	o := *plan(t, f, s).Intents[0].Order
	accepted := reply{URL: query(o), Code: 200, Body: encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, "accepted"})}
	for _, name := range []string{"active", "legacy", "torn", "empty"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root := journal(t, dir)
			path := o.ID + ".json"
			marker := encoded(t, o)
			if name == "active" {
				if err := replay(t, dir, f, s, placement(t, o)); err != nil {
					t.Fatal(err)
				}
			} else {
				switch name {
				case "torn":
					marker = marker[:len(marker)/2]
				case "empty":
					marker = nil
				}
				if err := root.WriteFile(path, marker, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := root.ReadFile(cycleFile)
			for _, status := range []string{"filled", "partially_filled", "pending_replace", "pending_cancel"} {
				short := accepted
				short.Body = encoded(t, acknowledgement{o.ID, o.Symbol, o.Side, status})
				if err := replay(t, dir, f, s, script{short}); err != nil {
					t.Error(status, err)
				}
			}
			wrong := o
			wrong.Symbol = "ETH/USD"
			for _, tc := range []struct {
				rt     script
				want   error
				status string
			}{
				{placement(t, o)[:1], errHold, "hold"},
				{placement(t, o), errInput, "hold"},
				{script{accepted}, nil, "existing"},
				{script{report(t, o, "accepted", "0", "0", "0")}, nil, "existing"},
				{script{report(t, wrong, "accepted", "0", "0", "0")}, errHold, "hold"},
				{script{report(t, o, "accepted", "1", "100000", "0")}, errHold, "hold"},
				{script{report(t, o, "filled", "0.0025", "100000", "0")}, errHold, "hold"},
			} {
				var out bytes.Buffer
				err := Simulate(t.Context(), encoded(t, f), encoded(t, s), encoded(t, tc.rt), dir, &out)
				if !errors.Is(err, tc.want) || !bytes.Contains(out.Bytes(), []byte(`"`+o.ID+`":"`+tc.status+`"`)) {
					t.Fatal(err, out.String())
				}
			}
			after, _ := root.ReadFile(cycleFile)
			raw, err := root.ReadFile(path)
			if err != nil || !bytes.Equal(marker, raw) || !bytes.Equal(before, after) {
				t.Fatal("replay changed evidence", err)
			}
			if _, err = root.Stat("paper.jsonl"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("replay emitted fill")
			}
			if name == "active" {
				if err := root.WriteFile(path, marker[:len(marker)/2], 0600); err != nil {
					t.Fatal(err)
				}
				if !errors.Is(replay(t, dir, f, s, script{accepted}), errHold) {
					t.Fatal("accepted a torn active cycle")
				}
			}
		})
	}
}

func TestPendingBuyRejectsNextScript(t *testing.T) {
	t.Parallel()
	dir, _, _, prior := seed(t)
	f, s := sample(t, "2025-07-03T15:00:00Z")
	f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
	next := *plan(t, f, s).Intents[0].Order
	root := journal(t, dir)
	before, err := root.ReadFile(cycleFile)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = Simulate(t.Context(), encoded(t, f), encoded(t, s), encoded(t, placement(t, next)), dir, &out)
	if !errors.Is(err, errInput) || !bytes.Contains(out.Bytes(), []byte(`"`+next.ID+`":"hold"`)) {
		t.Fatal(err, out.String())
	}
	after, err := root.ReadFile(cycleFile)
	claim, readErr := root.ReadFile("crypto-buy.json")
	if err != nil || readErr != nil || !bytes.Equal(before, after) || !bytes.Equal(claim, encoded(t, prior)) {
		t.Fatal("prior claim changed")
	}
	if _, err = root.Stat(next.ID + ".json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reserved another buy")
	}
}

func TestCancelBeforeFlatten(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"pending", "redirect", "wrong-id", "wrong-host", "torn", "filled", "canceled", "external", "lost-sell"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			f, before := sample(t, openTime)
			f.ETFHeld = ""
			before.Positions = []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"}}
			buy := *plan(t, f, before).Intents[0].Order
			trigger := before
			trigger.At = before.At.Add(time.Hour)
			trigger.PendingBuys = []string{"BTC/USD"}
			trigger.Equity = "425.00"
			if mode == "external" {
				trigger.PendingSource = &source{f, before}
				trigger.Equity = "500.00"
				f.State, f.Trips = "breaker_halted", 1
			} else if err := replay(t, dir, f, before, placement(t, buy)); err != nil {
				t.Fatal(err)
			}
			after := before
			after.At = trigger.At.Add(time.Minute)
			after.Cash = "400.00"
			qty := "0.001204747"
			final := report(t, buy, "canceled", "0.001", "100000", "25")
			cancel := reply{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")}
			switch mode {
			case "pending":
				final = report(t, buy, "pending_cancel", "0.001", "100000", "25")
			case "redirect":
				cancel.Code = 307
			case "wrong-id":
				cancel.URL += "1"
			case "wrong-host":
				cancel.URL = "https://wrong.invalid/v2/orders/" + uuid
			case "torn":
				final.Body = json.RawMessage("{}")
			case "filled":
				after.Cash = "275.00"
				qty = "0.002451622"
				final = report(t, buy, "filled", "0.00225", "100000", "25")
			}
			after.Positions = []position{{"BTC/USD", qty, qty, "100000.000000000"}}
			p, err := reconcile(f, after, true)
			if err != nil {
				t.Fatal(err)
			}
			sell := *p.Intents[0].Order
			rt := append(script{report(t, buy, "partially_filled", "0.001", "100000", "25"), cancel, final}, placement(t, sell)...)
			if mode == "lost-sell" {
				rt = rt[:3]
			}
			err = SimulateWithPost(t.Context(), encoded(t, f), encoded(t, trigger), encoded(t, after), encoded(t, rt), dir, io.Discard)
			if mode == "lost-sell" {
				if err == nil {
					t.Fatal("missing sell lookup")
				}
				next, fresh := sample(t, "2025-07-03T15:00:00Z")
				next.ETFHeld = ""
				fresh.Positions, fresh.Cash = after.Positions, after.Cash
				flat, err := reconcile(next, fresh, true)
				if err != nil {
					t.Fatal(err)
				}
				if err = replay(t, dir, next, fresh, placement(t, *flat.Intents[0].Order)); err != nil {
					t.Fatal("lost breaker before flatten", err)
				}
				return
			}
			success := mode == "filled" || mode == "canceled" || mode == "external"
			if (err == nil) != success {
				t.Fatal(mode, err)
			}
			checkClaim(t, dir, !success)
			_, stat := os.Stat(filepath.Join(dir, sell.ID+".json"))
			if success != (stat == nil) {
				t.Fatal("sell sequence", stat)
			}
			if mode == "redirect" {
				rt[1].Code = 204
				if err = SimulateWithPost(t.Context(), encoded(t, f), encoded(t, trigger), encoded(t, after), encoded(t, rt), dir, io.Discard); err != nil {
					t.Fatal("cancel replay", err)
				}
				checkClaim(t, dir, false)
			}
			if success && mode != "filled" && sell.Qty.String() != "0.000997500" {
				t.Fatal("owner floor")
			}
			if mode == "canceled" {
				after.At = after.At.Add(time.Minute)
				after.Equity, after.Cash = "425.00", "499.500625"
				after.Positions = before.Positions
				if err := replay(t, dir, f, after, script{report(t, sell, "filled", "0.0009975", "100000", "25")}); err != nil {
					t.Fatal(err)
				}
				data, err := journal(t, dir).ReadFile("paper.jsonl")
				if err != nil || bytes.Count(data, []byte{'\n'}) != 2 || !bytes.Contains(data, []byte(`"side":"sell"`)) {
					t.Fatal(string(data), err)
				}
			}
		})
	}
}

func TestBreakerCancelTerminalProof(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"expired", "rejected", "partially_filled"} {
		for _, phase := range []string{"after-delete", "restart"} {
			t.Run(status+"/"+phase, func(t *testing.T) {
				dir := t.TempDir()
				root := journal(t, dir)
				f, s := sample(t, openTime)
				f.ETFHeld, f.CryptoHeld = "", "ETH/USD"
				s.Cash = "475.00"
				s.Positions = []position{{"ETH/USD", "0.250000000", "0.250000000", "100.000000000"}}
				buy := *plan(t, f, s).Intents[0].Order
				if err := replay(t, dir, f, s, placement(t, buy)); err != nil {
					t.Fatal(err)
				}
				s.At, s.Equity = s.At.Add(time.Hour), "425.00"
				final := report(t, buy, status, "0", "0", "0")
				if status != "rejected" {
					final.Body = encoded(t, observation{acknowledgement{buy.ID, buy.Symbol, buy.Side, status}, uuid, "1", "100", "25", status == "partially_filled"})
					s.Cash = "375.00"
					s.Positions[0].Qty, s.Positions[0].Available = "1.247500000", "1.247500000"
				}
				sell := *plan(t, f, s).Intents[0].Order
				hold := func(account snapshot, rt script) {
					t.Helper()
					if replay(t, dir, f, account, rt) == nil {
						t.Fatal("unverified exit")
					}
					checkClaim(t, dir, true)
					for _, path := range []string{sell.ID + ".json", "paper.jsonl"} {
						if _, err := root.Stat(path); !errors.Is(err, os.ErrNotExist) {
							t.Fatal("premature exit or fill", path, err)
						}
					}
				}
				cancel := reply{URL: origin + "/v2/orders/" + uuid, Code: 204, Body: json.RawMessage("null")}
				start := script{report(t, buy, "new", "0", "0", "0"), cancel}
				if phase == "restart" {
					pending := report(t, buy, "pending_cancel", "0", "0", "0")
					hold(s, append(start, pending))
					hold(s, append(script{pending, cancel, final}, placement(t, sell)...))
					bad := s
					bad.Cash = "374.99"
					hold(bad, script{final})
					start = nil
				}
				if err := replay(t, dir, f, s, append(append(start, final), placement(t, sell)...)); err != nil {
					t.Fatal(err)
				}
				checkClaim(t, dir, false)
				if raw, err := root.ReadFile(sell.ID + ".json"); err != nil || !bytes.Equal(raw, encoded(t, sell)) {
					t.Fatal("missing flatten", err)
				}
				raw, err := root.ReadFile("paper.jsonl")
				if status == "rejected" {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatal("zero fill emitted", err)
					}
				} else if err != nil || bytes.Count(raw, []byte{'\n'}) != 1 || !bytes.Contains(raw, []byte(buy.ID)) {
					t.Fatal("missing terminal fill", err)
				}
			})
		}
	}
}

func TestCombinedCashAndRecovery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f, s := sample(t, openTime)
	f.Strategy = cappedCore
	f.CryptoHeld = "ETH/USD"
	p := plan(t, f, s)
	etf, crypto := *p.Intents[0].Order, *p.Intents[1].Order
	if err := replay(t, dir, f, s, append(placement(t, etf), placement(t, crypto)...)); err != nil {
		t.Fatal(err)
	}
	s.At = s.At.Add(time.Minute)
	s.Cash = "50.00"
	s.Positions = []position{{"GLD", "1.500000000", "1.500000000", "150.000000000"}, {"ETH/USD", "2.250000000", "2.250000000", "100.000000000"}}
	first := report(t, etf, "filled", "1.5", "150", "0")
	last := report(t, crypto, "filled", "2.25", "100", "0")
	pending := report(t, crypto, "new", "0", "0", "0")
	for _, r := range []*reply{&pending, &last} {
		r.Body = bytes.Replace(r.Body, []byte(uuid), []byte("12345678-1234-1234-1234-123456789abc"), 1)
	}
	if replay(t, dir, f, s, script{first, pending}) == nil {
		t.Fatal("released one leg early")
	}
	checkClaim(t, dir, true)
	root := journal(t, dir)
	if _, err := root.Stat("etf-buy.json"); err != nil {
		t.Fatal(err)
	}
	if err := replay(t, dir, f, s, script{first, last}); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("paper.jsonl")
	if err != nil || bytes.Count(data, []byte{'\n'}) != 2 || !bytes.Contains(data, []byte(`"fee_bps":"0"`)) || !bytes.Contains(data, []byte(cappedCore)) {
		t.Fatal(err, string(data))
	}
	// Crash after durable confirmation but before the final unlink.
	if err := claim(root, "etf-buy", encoded(t, etf)); err != nil {
		t.Fatal(err)
	}
	if err := replay(t, dir, f, s, script{}); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("etf-buy.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale claim", err)
	}
	if again, err := root.ReadFile("paper.jsonl"); err != nil || !bytes.Equal(data, again) {
		t.Fatal("fill replay")
	}
}
