package barbellpaper

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPublishFiveSessions(t *testing.T) {
	dir := t.TempDir()
	root := journal(t, dir)
	_, a := funded(t)
	putPublication(t, root, budgetFile, a.Budget)
	seen := map[string]bool{}
	for day, s := range []struct {
		at, mark, status, qty, price, cash, held, equity string
	}{
		{"2025-07-07T14:00:00Z", "", "filled", "1", "225", "99755.00", "1.000000000", "500.00"},
		{"2025-07-08T14:00:00Z", "175.000000000", "partial_fill", "0.25", "100", "99730.00", "1.250000000", "468.75"},
		{"2025-07-09T14:00:00Z", "160.000000000", "filled", "0.3125", "80", "99705.00", "1.562500000", "475.00"},
		{"2025-07-10T21:00:00Z", "128.000000000", "", "", "", "", "", "425.00"},
		{"2025-07-11T13:30:00Z", "160.000000000", "filled", "1.5625", "160", "99955.00", "", "475.00"},
	} {
		f, clock := sample(t, s.at)
		f.CryptoHeld = ""
		a.At = clock.At
		if day > 0 {
			a.Positions[1].Price = s.mark
		}
		raw, err := PlanningBudget(publicationBytes(t, root, budgetFile))
		if err != nil || !canonical(raw, a.Budget) {
			t.Fatal("invalid opening")
		}
		if day == 3 {
			p := simulateSleeve(t, dir, f, a, script{})
			if !p.Breaker || p.Sleeve.VirtualEquity != s.equity || len(p.Intents) != 1 ||
				p.Intents[0].Deferred != "NYSE_CLOSED" || p.Intents[0].Order != nil {
				t.Fatal(p)
			}
			checkLatch(t, root, true)
			continue
		}
		target := f
		if day == 4 {
			target.ETFHeld = ""
		}
		o := *previewSleeve(t, target, a, Pricing{}).Intents[0].Order
		if seen[o.ID] {
			t.Fatal("duplicate order")
		}
		seen[o.ID] = true
		p := simulateSleeve(t, dir, f, a, placement(t, o))
		if day == 4 && (!p.Breaker || !p.Intents[0].Priority || o.Side != "sell" || o.Qty.String() != "1.562500000") {
			t.Fatal(p)
		}
		a.At = a.At.Add(time.Minute)
		a.Cash = s.cash
		if day == 0 {
			a.Positions = append(a.Positions, position{Symbol: "GLD", Price: "225.000000000"})
		}
		if day == 4 {
			a.Positions = a.Positions[:1]
		} else {
			a.Positions[1].Qty, a.Positions[1].Available = s.held, s.held
		}
		r := report(t, o, s.status, s.qty, s.price, "0")
		var obs observation
		if !canonical(r.Body, &obs) {
			t.Fatal("fixture")
		}
		obs.Closed = day == 1
		obs.Broker = fmt.Sprintf("11111111-2222-3333-4444-%012d", day)
		r.Body = encoded(t, obs)
		putPublication(t, root, "terminal.json", script{r})
		putPublication(t, root, "post.json", a.snapshot)
		if day == 1 {
			old := publicationBytes(t, root, budgetFile)
			if _, err := publishFills(t.Context(), root, failAt("before-rename")); err == nil ||
				!bytes.Equal(old, publicationBytes(t, root, budgetFile)) {
				t.Fatal("torn ledger")
			}
			publicationBytes(t, root, "etf-buy.json")
		}
		for range 2 {
			result, err := PublishFills(t.Context(), journal(t, dir))
			if err != nil || result.VirtualEquity != s.equity || result.Fills != 1 {
				t.Fatal(day, result, err)
			}
			audit, err := AuditConfirmedCycle(t.Context(), root)
			if err != nil || bytes.Count(audit.Paper, []byte("\n")) != 1 || !bytes.Contains(audit.Paper, []byte(o.ID)) ||
				day == 1 && audit.Exposure != (Exposure{"50.00", "25.00", "25.00", "5000.00", "5000.00"}) ||
				day == 4 && audit.Exposure != (Exposure{"250.00", "250.00", "0.00", "10000.00", "0.00"}) {
				t.Fatal(day, audit, err)
			}
			if _, err := root.Lstat("etf-buy.json"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("held claim")
			}
		}
	}
	var ev safetyEvidence
	var final publishedBudget
	if !canonical(publicationBytes(t, root, safetyFile), &ev) || len(ev.BTC) != 4 || len(ev.Orders) != 4 ||
		ev.Orders[1].Status != "partial_fill" || !ev.Locked || len(seen) != 4 ||
		bytes.Count(publicationBytes(t, root, driftFile), []byte("\n")) != 4 ||
		!canonical(publicationBytes(t, root, budgetFile), &final) || len(final.Positions) != 0 ||
		final.RealizedPnLUSD != "-25.00" || final.FeesPaidUSD != "0.00" {
		t.Fatal(ev, final)
	}
	for _, s := range ev.BTC {
		if s.Qty != OwnerBTCFloor || s.Available != OwnerBTCFloor {
			t.Fatal(s)
		}
	}
	t.Log("5 sessions, 4 unique orders, 4 fills, $475.00 flat, $0.00 drift, BTC floor intact")
}
