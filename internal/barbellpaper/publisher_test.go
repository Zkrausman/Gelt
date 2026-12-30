package barbellpaper

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func putPublication(t *testing.T, root *os.Root, name string, v any) {
	t.Helper()
	if err := root.WriteFile(name, encoded(t, v), 0600); err != nil {
		t.Fatal(err)
	}
}

func publicationBytes(t *testing.T, root *os.Root, name string) []byte {
	t.Helper()
	raw, err := publicationFile(root, name)
	if err != nil || raw == nil {
		t.Fatal(name, err)
	}
	return raw
}

func stageBTC(t *testing.T) (*os.Root, snapshot, Order) {
	t.Helper()
	dir := t.TempDir()
	root := journal(t, dir)
	f, a := funded(t)
	f.ETFHeld = ""
	o := *previewSleeve(t, f, a, Pricing{}).Intents[0].Order
	simulateSleeve(t, dir, f, a, placement(t, o))
	putPublication(t, root, budgetFile, a.Budget)
	after := a.snapshot
	after.At = after.At.Add(time.Minute)
	after.Cash = "99755.00"
	after.Positions[0].Qty = "0.002451622"
	after.Positions[0].Available = "0.002451622"
	putPublication(t, root, "post.json", after)
	putPublication(t, root, "terminal.json", script{report(t, o, "filled", "0.00225", "100000", "25")})
	return root, after, o
}

func failAt(step string) func(string) error {
	return func(s string) error {
		if step == s {
			return errHold
		}
		return nil
	}
}

func TestPublishInterrupted(t *testing.T) {
	for _, step := range []string{"before-rename", "after-budget", "after-paper", "before-release"} {
		t.Run(step, func(t *testing.T) {
			root, after, _ := stageBTC(t)
			old := publicationBytes(t, root, budgetFile)
			if _, err := publishFills(t.Context(), root, failAt(step)); err == nil {
				t.Fatal("missed interruption")
			}
			if _, err := AuditConfirmedCycle(t.Context(), root); err == nil {
				t.Fatal("audited interrupted settlement")
			}
			publicationBytes(t, root, "crypto-buy.json")
			committed := publicationBytes(t, root, budgetFile)
			if bytes.Equal(old, committed) != (step == "before-rename") {
				t.Fatal("commit boundary")
			}
			if step == "after-budget" {
				for _, name := range []string{driftFile, safetyFile} {
					if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
						t.Fatal(name, err)
					}
				}
				altered := after
				altered.At = after.At.Add(time.Minute)
				putPublication(t, root, "post.json", altered)
				if _, err := PublishFills(t.Context(), root); err == nil {
					t.Fatal("changed evidence accepted")
				}
				publicationBytes(t, root, "crypto-buy.json")
				putPublication(t, root, "post.json", after)
			}
			var first []byte
			for range 2 {
				p, err := PublishFills(t.Context(), journal(t, root.Name()))
				if err != nil || p.FeesPaidUSD != "0.5625" || p.VirtualCash != "275.00" ||
					p.VirtualEquity != "499.4375" || p.CostBasisUSD != "224.4375" || !p.Locked {
					t.Fatal(p, err)
				}
				audit, err := AuditConfirmedCycle(t.Context(), root)
				if err != nil || audit.Exposure != (Exposure{"225.00", "225.00", "0.00", "10000.00", "0.00"}) ||
					!bytes.Equal(audit.Paper, publicationBytes(t, root, driftFile)) {
					t.Fatal(audit, err)
				}
				if first != nil && !bytes.Equal(first, encoded(t, p)) {
					t.Fatal("unstable summary")
				}
				first = encoded(t, p)
				var ev safetyEvidence
				if !canonical(publicationBytes(t, root, safetyFile), &ev) || len(ev.Orders) != 1 || len(ev.BTC) != 1 ||
					bytes.Count(publicationBytes(t, root, driftFile), []byte("\n")) != 1 {
					t.Fatal("duplicate evidence")
				}
				if _, err := root.Lstat("crypto-buy.json"); !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				if step != "before-rename" && !bytes.Equal(committed, publicationBytes(t, root, budgetFile)) {
					t.Fatal("double charge")
				}
			}
		})
	}
}

func TestPublishRefusals(t *testing.T) {
	for _, kind := range []string{"cash", "quantity", "floor", "missing", "open", "duplicate", "unbound", "corrupt", "claim", "evidence", "budget", "symlink", "available", "stale"} {
		t.Run(kind, func(t *testing.T) {
			root, after, o := stageBTC(t)
			switch kind {
			case "cash":
				after.Cash = "99755.000000000000000001"
			case "quantity":
				after.Positions[0].Qty = "0.002451623"
			case "floor":
				after.Positions[0].Qty, after.Positions[0].Available = "0.000207246", "0.000207246"
			case "available":
				after.Positions[0].Available = "0.000207246"
			case "stale":
				after.At = after.At.Add(-time.Minute)
			case "missing":
				if err := root.Remove("terminal.json"); err != nil {
					t.Fatal(err)
				}
			case "claim":
				putPublication(t, root, "crypto-buy.json", Order{})
			case "open":
				putPublication(t, root, "terminal.json", script{report(t, o, "partially_filled", "0.001", "100000", "0")})
			case "duplicate":
				r := report(t, o, "filled", "0.00225", "100000", "25")
				putPublication(t, root, "terminal.json", script{r, r})
			case "unbound":
				o.ID = "wrong"
				putPublication(t, root, "terminal.json", script{report(t, o, "filled", "0.00225", "100000", "25")})
			case "corrupt":
				putPublication(t, root, historyFile, "bad")
			case "evidence":
				putPublication(t, root, driftFile, "bad")
			case "budget":
				putPublication(t, root, budgetFile, SleeveBudget{RealizedPnLUSD: "1.00", FeesPaidUSD: "0.00", Positions: []SleevePosition{}})
			case "symlink":
				if err := root.Symlink("post.json", safetyFile); err != nil {
					t.Fatal(err)
				}
			}
			putPublication(t, root, "post.json", after)
			original := publicationBytes(t, root, budgetFile)
			if _, err := PublishFills(t.Context(), root); err == nil || !bytes.Equal(original, publicationBytes(t, root, budgetFile)) {
				t.Fatal("accepted invalid publication")
			}
			publicationBytes(t, root, "crypto-buy.json")
		})
	}
}

func TestPublishZeroFillAndBrokerCollision(t *testing.T) {
	for _, status := range []string{"expired", "canceled", "rejected"} {
		f, a := funded(t)
		dir := t.TempDir()
		root := journal(t, dir)
		p := previewSleeve(t, f, a, Pricing{})
		o1, o2 := *p.Intents[0].Order, *p.Intents[1].Order
		simulateSleeve(t, dir, f, a, append(placement(t, o1), placement(t, o2)...))
		putPublication(t, root, budgetFile, a.Budget)
		a.At = a.At.Add(time.Minute)
		putPublication(t, root, "post.json", a.snapshot)
		rt := script{report(t, o1, status, "0", "0", "0"), report(t, o2, status, "0", "0", "0")}
		putPublication(t, root, "terminal.json", rt)
		if _, err := PublishFills(t.Context(), root); err == nil {
			t.Fatal("duplicate broker")
		}
		for _, name := range []string{"crypto-buy.json", "etf-buy.json"} {
			publicationBytes(t, root, name)
		}
		var obs observation
		if json.Unmarshal(rt[1].Body, &obs) != nil {
			t.Fatal("fixture")
		}
		obs.Broker = "99999999-1111-2222-3333-444444444444"
		rt[1].Body = encoded(t, obs)
		putPublication(t, root, "terminal.json", rt)
		got, err := PublishFills(t.Context(), root)
		if err != nil || got.Fills != 0 || got.Orders != 2 || got.VirtualCash != "500.00" {
			t.Fatal(got, err)
		}
		audit, err := AuditConfirmedCycle(t.Context(), root)
		if err != nil || len(audit.Paper) != 0 || audit.Exposure != (Exposure{"450.00", "0.00", "450.00", "0.00", "10000.00"}) {
			t.Fatal(audit, err)
		}
		if _, err := root.Lstat(driftFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("invented fill")
		}
	}
}

func TestPublisherSaleBasis(t *testing.T) {
	b := SleeveBudget{RealizedPnLUSD: "-1.00", FeesPaidUSD: "0.10", Positions: []SleevePosition{{"BTC/USD", "0.002", "200.00"}}}
	a := observation{acknowledgement: acknowledgement{Side: "sell", Symbol: "BTC/USD"}, Qty: "0.001", Price: "110000", Fee: "25"}
	if applyTerminal(&b, a) != nil || b.RealizedPnLUSD != "9.00" || b.FeesPaidUSD != "0.375" ||
		b.Positions[0] != (SleevePosition{"BTC/USD", "0.001", "100.00"}) {
		t.Fatal(b)
	}
	b.Positions[0].Qty = "0.003"
	if applyTerminal(&b, a) == nil {
		t.Fatal("rounded recurring basis")
	}
}

func TestPublishBreakerBoundaryAndReserve(t *testing.T) {
	for _, tc := range []struct {
		pnl, mark, want string
		latch           bool
	}{
		{"0.00", "150.000000000", "425.00", true},
		{"0.000000000000000001", "150.000000000", "425.000000000000000001", false},
	} {
		dir := t.TempDir()
		root := journal(t, dir)
		f, a := funded(t)
		a.Budget.RealizedPnLUSD = tc.pnl
		p := previewSleeve(t, f, a, Pricing{})
		etf, btc := *p.Intents[0].Order, *p.Intents[1].Order
		simulateSleeve(t, dir, f, a, append(placement(t, etf), placement(t, btc)...))
		putPublication(t, root, budgetFile, a.Budget)
		a.At = a.At.Add(time.Minute)
		a.Cash = "99530.00"
		a.Positions[0].Qty, a.Positions[0].Available = "0.002457247", "0.002457247"
		a.Positions = append(a.Positions, position{"GLD", "1.000000000", "1.000000000", tc.mark})
		putPublication(t, root, "post.json", a.snapshot)
		rt := script{report(t, etf, "filled", "1", "225", "0"), report(t, btc, "filled", "0.00225", "100000", "0")}
		var obs observation
		if !canonical(rt[1].Body, &obs) {
			t.Fatal("fixture")
		}
		obs.Broker = "44444444-3333-2222-1111-000000000001"
		rt[1].Body = encoded(t, obs)
		putPublication(t, root, "terminal.json", rt)
		if _, err := publishFills(t.Context(), root, failAt("after-budget")); err == nil {
			t.Fatal("missing crash")
		}
		checkLatch(t, root, tc.latch)
		got, err := PublishFills(t.Context(), root)
		if err != nil || got.VirtualEquity != tc.want || got.Breaker != tc.latch || got.Fills != 2 ||
			got.VirtualCash != "50.00" && got.VirtualCash != "50.000000000000000001" {
			t.Fatal(got, err)
		}
		for _, name := range []string{"crypto-buy.json", "etf-buy.json"} {
			if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(name, err)
			}
		}
	}
}

func TestPublishDecisionCollision(t *testing.T) {
	_, _, o := stageBTC(t)
	first := fill{o.ID, "barbell500-volcap-lowvol-invvol", o.Symbol, time.Date(2025, 7, 2, 0, 0, 0, 0, time.UTC), o.Side, "100000", "25"}
	second := first
	second.Key = "bb-1111111111111111111111111111111111111111"
	if _, _, err := projections([]publicationEntry{{Rows: []fill{first}}, {Rows: []fill{second}}}); err == nil {
		t.Fatal("ambiguous decision")
	}
}

func TestPublishEquivalentFee(t *testing.T) {
	_, _, o := stageBTC(t)
	r := report(t, o, "canceled", "0.001", "100000", "25")
	var prev observation
	if !canonical(r.Body, &prev) {
		t.Fatal("fixture")
	}
	prev.Fee, prev.Status = "25.00", "partially_filled"
	c := cycle{Orders: []tracked{{Order: o, Last: &prev}}}
	if err := terminalLookups(t.Context(), &c, script{r}); err != nil {
		t.Fatal(err)
	}
}

func TestPublishExposureBoundary(t *testing.T) {
	for _, tc := range []struct {
		qty, cash, held string
		overfill        bool
	}{
		{"0.002249999999999999", "99755.0000000000001", "0.002457246999999999", false},
		{"0.002250000000000001", "99754.9999999999999", "0.002457247000000001", true},
	} {
		root, after, o := stageBTC(t)
		after.Cash = tc.cash
		after.Positions[0].Qty, after.Positions[0].Available = tc.held, tc.held
		putPublication(t, root, "post.json", after)
		putPublication(t, root, "terminal.json", script{report(t, o, "filled", tc.qty, "100000", "0")})
		old := publicationBytes(t, root, budgetFile)
		got, err := PublishFills(t.Context(), root)
		if tc.overfill {
			if !errors.Is(err, errHold) || got != (Publication{}) || !bytes.Equal(old, publicationBytes(t, root, budgetFile)) {
				t.Fatal("overfill settled", got, err)
			}
			publicationBytes(t, root, "crypto-buy.json")
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		audit, err := AuditConfirmedCycle(t.Context(), root)
		if err != nil || audit.UnfinishedNotionalUSD != "0.0000000000001" || audit.FilledNotionalUSD != "224.9999999999999" {
			t.Fatal(audit, err)
		}
	}
}

func TestLimitExposureUsesFrozenPrice(t *testing.T) {
	f, s := sample(t, openTime)
	px := prices(t, touch("GLD", "99.9", "100"))
	o := *priced(t, px, f, s).Intents[0].Order
	var a observation
	if !canonical(report(t, o, "canceled", "2.24", "99", "0").Body, &a) || !a.valid(o) {
		t.Fatal("invalid limit fixture")
	}
	got, err := cycleExposure(cycle{Before: s, Orders: []tracked{{Order: o, Last: &a}}})
	if err != nil || got != (Exposure{"225.00", "224.00", "1.00", "9955.56", "44.44"}) {
		t.Fatal(got, err)
	}
}
