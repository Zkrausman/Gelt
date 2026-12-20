package books

import (
	"cmp"
	"slices"
	"time"

	"gelt/internal/brk150/inventory"
)

type Intent struct {
	inventory.Intent
	Strategy, Run, ConfigSHA256 string
	DecisionSlot                time.Time
}
type Order struct {
	Intent        Intent
	At            time.Time
	Before, After inventory.Position
	Terminal      *Terminal
	Activities    []Activity
}
type Terminal struct {
	Intent          Intent
	OrderID, Status string
	Executed, USD   int64
}
type Execution struct {
	ID       string
	At       time.Time
	Qty, USD int64
}
type Activity struct {
	Execution
	Account, OrderID, ClientID, Pair, Side string
	// A fee is a distinct debit bound to this order. No pooled attribution.
	Kind string // fill, fee_btc or fee_usd
}
type Scan struct {
	Terminal   Terminal
	Complete   bool
	Activities []Activity
	After      inventory.Position
}
type VirtualFill struct {
	Execution
	Strategy, Run, Side string
	Slot                time.Time
	Fee                 int64
}
type Exit struct {
	Strategy, ConfigSHA256, Pair, Run, Source, EventID                        string
	At                                                                        time.Time
	Initial, Qty, Proceeds, Basis, ExitFee, Net, Realized, TotalFees, BTCFees int64
}

func (s *State) pending() *Order {
	if n := len(s.Orders); n > 0 && s.Orders[n-1].Terminal == nil {
		return &s.Orders[n-1]
	}
	return nil
}

// Lookup is the only recovery request. No retry loop or replacement grant.
func (j Journal) Lookup() (string, error) {
	s, err := j.Read()
	if err != nil {
		return "", err
	}
	if o := s.pending(); o != nil {
		return o.Intent.ClientID, nil
	}
	return "", ErrHold
}

func amount(n int64) bool { return n > 0 && n <= maxAmount }

// apply works on a copy until all independent position checks pass.
// Partial exits allocate cost down to whole microdollars, leaving any
// remainder with the unsold lot. Basis * qty fits within int64.
func apply(b Balance, side string, x Execution, usdFee, btcFee int64) (Balance, bool) {
	if !amount(x.Qty) || !amount(x.USD) || usdFee < 0 || usdFee > maxAmount || btcFee < 0 || btcFee >= x.Qty {
		return b, false
	}
	switch side {
	case "buy":
		if b.Qty != 0 || x.USD > Ticket || x.USD+usdFee > b.Cash {
			return b, false
		}
		b.Qty = x.Qty - btcFee
		b.Basis = x.USD + usdFee
		b.Cash -= b.Basis
	case "sell":
		if btcFee != 0 || x.Qty > b.Qty || usdFee > x.USD {
			return b, false
		}
		cost := b.Basis * x.Qty / b.Qty
		b.Qty -= x.Qty
		b.Basis -= cost
		b.Cash += x.USD - usdFee
		b.Realized += x.USD - usdFee - cost
	default:
		return b, false
	}
	b.Fees += usdFee
	b.BTCFees += btcFee
	return b, true
}

func (s *State) record(strategy, run, source string, x Execution, fee int64, old, next Balance) {
	if next.Qty >= old.Qty {
		return
	}
	b := s.Books[strategy]
	s.Settled = append(s.Settled, Exit{strategy, b.Approval.ConfigSHA256, Pair, run, source, x.ID, x.At, next.Initial, x.Qty, x.USD, old.Basis - next.Basis, fee, next.Realized - old.Realized, next.Realized, next.Fees, next.BTCFees})
	slices.SortFunc(s.Settled, func(a, b Exit) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.EventID, b.EventID), cmp.Compare(a.Source, b.Source))
	})
}

// Simulate takes an explicit subsequent execution for the current virtual
// decision. A missing execution never fabricates a position.
func (j Journal) Simulate(v VirtualFill) error {
	v.At = v.At.UTC()
	v.Slot = v.Slot.UTC()
	return j.update(func(s *State) error {
		for _, prior := range s.Virtual {
			if prior == v {
				return nil
			}
			if prior.ID == v.ID || prior.Strategy == v.Strategy && prior.Slot.Equal(v.Slot) {
				return ErrHold
			}
		}
		b := s.Books[v.Strategy]
		if b == nil || b.Paused || s.Stopped || s.Conflict || !id.MatchString(v.ID) || !v.Slot.Equal(s.Last) || v.At.Before(s.Clock) || s.window(v.At) != v.Run || !v.At.Before(v.Slot.Add(time.Hour)) {
			return ErrHold
		}
		if a := b.Allocation; a != nil && (!a.active(v.At) || a.Stage != Shadow && a.Stage != Allocated) {
			return ErrHold
		}
		for _, d := range s.Decisions {
			if d.Strategy != v.Strategy || !d.Slot.Equal(v.Slot) || d.Run != v.Run || d.VirtualSide != v.Side || !v.At.After(d.At) {
				continue
			}
			next, ok := apply(b.Virtual, v.Side, v.Execution, v.Fee, 0)
			if !ok || v.Side == "sell" && v.Qty != d.VirtualQty {
				return ErrHold
			}
			s.record(v.Strategy, v.Run, "virtual", v.Execution, v.Fee, b.Virtual, next)
			s.observe(b, Virtual, v.Slot, v.Side, []Execution{v.Execution}, next, v.At)
			if b.Allocation != nil {
				b.Allocation.AwaitingVirtual = false
				s.Clock = v.At
			}
			b.Virtual = next
			s.Virtual = append(s.Virtual, v)
			return nil
		}
		return ErrHold
	})
}

// Reconcile consumes one bounded normalized BTC scan including the original
// order lookup. An incomplete scan retains the reservation. Contradictions
// persist across restart, even when the disputed order was already settled.
func (j Journal) Reconcile(scan Scan) error {
	if !scan.Complete || len(scan.Activities) >= 100 {
		return ErrHold
	}
	conflict := false
	err := j.update(func(s *State) error {
		if !s.settle(scan) {
			s.Conflict = true
		}
		conflict = s.Conflict
		return nil
	})
	if err != nil {
		return err
	}
	if conflict {
		return ErrHold
	}
	return nil
}

func (s *State) settle(scan Scan) bool {
	t := scan.Terminal
	known := map[string]Activity{}
	var order *Order
	for i := range s.Orders {
		o := &s.Orders[i]
		if o.Intent.ClientID == t.Intent.ClientID {
			order = o
		} else if o.Terminal != nil && o.Terminal.OrderID == t.OrderID {
			return false
		}
		for _, a := range o.Activities {
			known[a.ID] = a
		}
	}
	if order == nil || t.Intent != order.Intent || !id.MatchString(t.OrderID) || order.Terminal != nil && *order.Terminal != t {
		return false
	}
	if t.Status != "filled" && t.Status != "canceled" && t.Status != "expired" {
		return false
	}
	var x Execution
	var fee, btcFee int64
	var fresh []Activity
	var fills []Execution
	for _, a := range scan.Activities {
		a.At = a.At.UTC()
		if prior, ok := known[a.ID]; ok {
			if a != prior {
				return false
			}
			continue
		}
		if order.Terminal != nil || !id.MatchString(a.ID) || a.OrderID != t.OrderID || a.ClientID != t.Intent.ClientID || a.Account != s.Account || a.Pair != Pair || a.Side != t.Intent.Side || a.At.Before(order.At) {
			return false
		}
		known[a.ID] = a
		fresh = append(fresh, a)
		switch a.Kind {
		case "fill":
			if !amount(a.Qty) || !amount(a.USD) {
				return false
			}
			fills = append(fills, a.Execution)
			x.Qty += a.Qty
			x.USD += a.USD
			if a.At.After(x.At) || a.At.Equal(x.At) && a.ID > x.ID {
				x.At = a.At
				x.ID = a.ID
			}
		case "fee_btc":
			if !amount(a.Qty) || a.USD != 0 {
				return false
			}
			btcFee += a.Qty
		case "fee_usd":
			if !amount(a.USD) || a.Qty != 0 {
				return false
			}
			fee += a.USD
		default:
			return false
		}
	}
	if order.Terminal != nil {
		// Replayed receipts bind their original post-settlement position.
		// A later order supplies its own scan, including any prior events.
		return scan.After == order.After
	}
	if x.Qty != t.Executed || x.USD != t.USD {
		return false
	}
	b := s.Books[t.Intent.Strategy]
	next := b.Paper
	if x.Qty == 0 {
		if t.Status == "filled" || len(fresh) != 0 {
			return false
		}
	} else {
		var ok bool
		next, ok = apply(b.Paper, t.Intent.Side, x, fee, btcFee)
		if !ok || t.Intent.Side == "buy" && x.USD+fee > Ticket || t.Status == "filled" && (t.Intent.Side == "sell" && next.Qty != 0 || t.Intent.Side == "buy" && x.USD != Ticket) {
			return false
		}
	}
	if !position(scan.After, s.Account, s.managed()-b.Paper.Qty+next.Qty) {
		return false
	}
	s.record(t.Intent.Strategy, t.Intent.Run, "synthetic-paper", x, fee, b.Paper, next)
	asOf := x.At
	if b.Allocation != nil {
		for _, activity := range fresh {
			if activity.At.After(asOf) {
				asOf = activity.At
			}
		}
	}
	s.observe(b, SyntheticPaper, t.Intent.DecisionSlot, t.Intent.Side, fills, next, asOf)
	b.Paper = next
	order.After = scan.After
	if asOf.After(s.Clock) {
		s.Clock = asOf
	}
	order.Terminal = &t
	order.Activities = fresh
	return true
}
