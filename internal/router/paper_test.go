package router

import (
	"errors"
	"fmt"
	"testing"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func paperBar(bar int) (lifecycle.Snapshot, map[string]PaperMark) {
	s := simulation().Snapshot
	s.Cash = money.Int(1)
	marks := map[string]PaperMark{}
	for j, id := range []string{"a", "b"} {
		r := simulation().Latest[id]
		r.Key = fmt.Sprintf("%s-%d", id, bar)
		r.Seq = 2*bar + j + 1
		r.From, r.To, r.Reason = "shadow_active", "paper_allocated", "POLICY_PASSED"
		if bar > 0 {
			r.From, r.Reason = "paper_allocated", "HOLD"
		}
		if bar > 0 && id == "a" {
			r.To, r.Reason = "demoted", "ALPHA_DECAY"
			if bar > 1 {
				r.From = "demoted"
			}
		} else {
			s.Allocations[id] = money.MustParse("0.45")
			s.Cash = s.Cash.Sub(s.Allocations[id])
		}
		s.Stages[id] = r.To
		s.Recent = append(s.Recent, r)
		marks[id] = PaperMark{"BTC/USD", money.Int(450000)}
	}
	return s, marks
}

func paperEvidence(i PaperIntent, available money.Decimal) PaperFill {
	fee, price, asset := money.MustParse("0.0000025"), money.Int(450000), "BTC"
	if i.Side == "sell" {
		asset, fee = "USD", money.Int(1)
	}
	return PaperFill{PaperIntent: i, Account: "synthetic-paper", FeeAsset: asset, Fee: &fee, Price: &price, Filled: &i.Qty, Available: &available, Status: "filled"}
}

func TestPaperScopedExit(t *testing.T) {
	var book PaperBook
	floor, net := money.MustParse(OwnerBTCFloor), money.MustParse("0.0009975")
	s, m := paperBar(0)
	available := floor
	first, err := book.Advance(s, m, func(i PaperIntent) PaperFill {
		available = available.Add(net)
		return paperEvidence(i, available)
	})
	if err != nil || len(first.Fills) != 2 || first.Inventory["BTC"] != available || first.Sleeves["a"].Units != net || first.Sleeves["b"].Units != net {
		t.Fatal(first, err)
	}
	s, m = paperBar(1)
	last, err := book.Advance(s, m, func(i PaperIntent) PaperFill {
		if i.Side != "sell" || i.Qty != net {
			t.Fatal(i)
		}
		return paperEvidence(i, floor.Add(net))
	})
	a := last.Sleeves["a"]
	if err != nil || !a.Halt || !a.Units.IsZero() || a.Flatten || last.Sleeves["b"] != first.Sleeves["b"] || last.Inventory["BTC"] != floor.Add(net) {
		t.Fatal(last, err)
	}
}

func TestPaperLateBuyAndUncertainExit(t *testing.T) {
	var book PaperBook
	s, m := paperBar(0)
	floor, net := money.MustParse(OwnerBTCFloor), money.MustParse("0.0009975")
	var original PaperIntent
	first, err := book.Advance(s, m, func(i PaperIntent) PaperFill {
		if original.ClientID == "" {
			original = i
			return PaperFill{}
		}
		return paperEvidence(i, floor.Add(net))
	})
	if err != nil || first.Sleeves["a"].Pending == nil {
		t.Fatal(err)
	}
	first.Sleeves["a"].Pending.ClientID = "mutated projection"
	s, m = paperBar(1)
	var exit PaperIntent
	held, err := book.Advance(s, m, func(i PaperIntent) PaperFill {
		if i.Side == "buy" {
			if i != original {
				t.Fatal(i)
			}
			return paperEvidence(i, floor.Add(net).Add(net))
		}
		exit = i
		// A response which loses the sibling must never settle.
		return paperEvidence(i, floor)
	})
	a := held.Sleeves["a"]
	if err != nil || exit.Qty != net || !a.Halt || !a.Flatten || a.Units != net || a.Pending == nil || *a.Pending != exit {
		t.Fatal(held, err)
	}
	s, m = paperBar(2)
	last, err := book.Advance(s, m, func(i PaperIntent) PaperFill {
		if i != exit {
			t.Fatal("changed identity")
		}
		return paperEvidence(i, floor.Add(net))
	})
	if err != nil || last.Sleeves["a"].Flatten || !last.Sleeves["a"].Units.IsZero() || last.Inventory["BTC"] != floor.Add(net) {
		t.Fatal(last, err)
	}
}

func TestPaperRejectBeforeLookup(t *testing.T) {
	for _, change := range []func(*lifecycle.Snapshot){
		func(s *lifecycle.Snapshot) { s.Locked = false },
		func(s *lifecycle.Snapshot) { s.Recent[1].To = "live_allocated" },
		func(s *lifecycle.Snapshot) { s.Recent[1].From = "live_allocated" },
		func(s *lifecycle.Snapshot) { s.Stages["b"] = "live_allocated" },
	} {
		var b PaperBook
		s, m := paperBar(0)
		change(&s)
		if _, err := b.Advance(s, m, func(PaperIntent) PaperFill { t.Fatal("lookup before gate"); return PaperFill{} }); !errors.Is(err, lifecycle.ErrTier3) || b.seq != 0 {
			t.Fatal(err)
		}
	}
}

func TestPaperIncompleteSettlement(t *testing.T) {
	for _, corrupt := range []func(*PaperFill){
		func(f *PaperFill) { f.ClientID = "other" }, func(f *PaperFill) { f.Account = "other" },
		func(f *PaperFill) { f.Status = "partially_filled" }, func(f *PaperFill) { f.Fee = nil },
		func(f *PaperFill) { f.FeeAsset = "USD" }, func(f *PaperFill) { f.Filled = nil },
		func(f *PaperFill) { f.Available = nil }, func(f *PaperFill) { f.Price = nil },
	} {
		var b PaperBook
		s, m := paperBar(0)
		floor := money.MustParse(OwnerBTCFloor)
		out, err := b.Advance(s, m, func(i PaperIntent) PaperFill {
			f := paperEvidence(i, floor.Add(money.MustParse("0.0009975")))
			corrupt(&f)
			return f
		})
		if err != nil || len(out.Fills) != 0 || out.Inventory["BTC"] != floor || out.Sleeves["a"].Pending == nil || !out.Sleeves["a"].Halt {
			t.Fatal(out, err)
		}
	}
}

// Settlement order follows available inventory evidence, not strategy IDs.
func TestPaperReverseSettlementOnDecay(t *testing.T) {
	var book PaperBook
	s, m := paperBar(0)
	first, err := book.Advance(s, m, func(PaperIntent) PaperFill { return PaperFill{} })
	if err != nil {
		t.Fatal(err)
	}
	a, b := first.Sleeves["a"].Pending, first.Sleeves["b"].Pending
	if a == nil || b == nil {
		t.Fatal("missing pending buys")
	}
	floor, net := money.MustParse(OwnerBTCFloor), money.MustParse("0.0009975")
	calls := map[string]bool{}
	s, m = paperBar(1)
	last, err := book.Advance(s, m, func(i PaperIntent) PaperFill {
		if calls[i.ClientID] {
			t.Fatal("duplicate lookup")
		}
		calls[i.ClientID] = true
		switch i {
		case *b:
			return paperEvidence(i, floor.Add(net))
		case *a:
			return paperEvidence(i, floor.Add(net).Add(net))
		default:
			if i.Side != "sell" || i.Qty != net {
				t.Fatal(i)
			}
			return paperEvidence(i, floor.Add(net))
		}
	})
	exited := last.Sleeves["a"]
	if err != nil || len(calls) != 3 || len(last.Fills) != 3 || exited.Pending != nil || exited.Flatten || !exited.Halt || !exited.Units.IsZero() || last.Sleeves["b"].Units != net || last.Inventory["BTC"] != floor.Add(net) {
		t.Fatalf("err=%v lookups=%d settled=%d flatten=%v", err, len(calls), len(last.Fills), exited.Flatten)
	}
}
