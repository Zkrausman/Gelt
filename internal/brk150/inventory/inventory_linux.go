package inventory

import (
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const Floor int64 = 207247 // billionths of BTC
var decimal = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,9})?$`)
var identifier = regexp.MustCompile(`^[!-~]{1,256}$`)

func validID(s string) bool { return identifier.MatchString(s) }

// Parse converts a provider decimal to billionths without floating point.
func Parse(s string) (int64, error) {
	if len(s) > 32 || !decimal.MatchString(s) {
		return 0, ErrHold
	}
	whole, frac, _ := strings.Cut(s, ".")
	return strconv.ParseInt(whole+frac+strings.Repeat("0", 9-len(frac)), 10, 64)
}
func Decimal(n int64) string { return fmt.Sprintf("%d.%09d", n/1e9, n%1e9) }

type Position struct {
	Account           string
	Total, Available  int64
	OpenOrdersChecked bool
	OpenBTCOrders     int
}

func (p Position) matches(account string, managed int64) bool {
	return p.Account == account && managed >= 0 && managed <= math.MaxInt64-Floor && p.Total == Floor+managed && p.Available == p.Total && p.OpenOrdersChecked && p.OpenBTCOrders == 0
}

type Intent struct {
	Account, Slot, ClientID, Symbol, Side, Type, TimeInForce, Notional, Qty string
}
type Receipt struct {
	Intent                      Intent
	Before, After               Position
	OrderID, Terminal           string
	Gross, NetChange, Deduction int64
	MaxExecuted                 int64
	Fills                       map[string]int64
	FeeID                       string
	Settled                     bool
}
type State struct {
	Managed            int64
	Residual, Conflict bool
	Orders             []Receipt
}

func (j Journal) Read(minimum int64) (State, error) {
	var s State
	err := j.update(func(l *ledger) error {
		if minimum <= 0 {
			return ErrHold
		}
		s = State{l.Managed, l.Managed > 0 && l.Managed < minimum, l.Conflict, l.Orders}
		return nil
	})
	return s, err
}

type Decision struct {
	Slot, Signal string
	Minimum      int64
	Before       Position
	Authorized   bool // caller must also fence Stop/expiry at final send
}

// Reserve returns a nonempty intent only to the first successful writer.
// Recovery must use Read and original-ID lookup, never resend a stored intent.
func (j Journal) Reserve(d Decision) (Intent, error) {
	var intent Intent
	err := j.update(func(l *ledger) error {
		if l.Conflict || !d.Authorized || !validID(d.Slot) || d.Minimum <= 0 || !d.Before.matches(l.Account, l.Managed) {
			return ErrHold
		}
		for _, r := range l.Orders {
			if !r.Settled || r.Intent.Slot == d.Slot {
				return ErrHold
			}
		}
		i := Intent{Account: l.Account, Slot: d.Slot, ClientID: client(l.Account, d.Slot), Symbol: "BTC/USD", Type: "market", TimeInForce: "ioc"}
		switch {
		case d.Signal == "CASH" && l.Managed >= d.Minimum:
			i.Side, i.Qty = "sell", Decimal(l.Managed)
		case d.Signal == "LONG" && l.Managed == 0:
			i.Side, i.Notional = "buy", "10.00"
		default:
			return nil
		}
		l.Orders = append(l.Orders, Receipt{Intent: i, Before: d.Before, Fills: map[string]int64{}})
		intent = i
		return nil
	})
	if err != nil {
		return Intent{}, err
	}
	return intent, nil
}

// Evidence is normalized by the paper adapter. Intent economics must come
// from the looked-up order. Slot is the original local decision key.
type Evidence struct {
	Intent             Intent
	OrderID, Status    string
	Executed           int64
	ActivityReconciled bool // complete independent scan, no unrelated BTC movements
	Fills              []Fill
	Fee                *Fee
	After              Position
}
type Fill struct {
	ID, Account, OrderID, Symbol, Side string
	Qty                                int64
}

// Fee is independently attributed, expressed as a positive BTC debit.
type Fee struct {
	ID, Account, OrderID string
	Qty                  int64
}

// Reconcile remains available under Stop. Pending observations retain the
// binding and fills. Contradictory immutable evidence latches across restart.
func (j Journal) Reconcile(e Evidence) error {
	pending := true
	err := j.update(func(l *ledger) error {
		for k := range l.Orders {
			r := &l.Orders[k]
			if r.Intent.ClientID != e.Intent.ClientID {
				continue
			}
			if !validID(e.OrderID) {
				return ErrHold
			}
			if !l.observe(r, e) {
				l.Conflict = true
				return nil
			}
			pending = !r.Settled || l.Conflict
			return nil
		}
		return ErrHold
	})
	if err != nil {
		return err
	}
	if pending {
		return ErrHold
	}
	return nil
}

func (l *ledger) observe(r *Receipt, e Evidence) bool {
	if r.Intent != e.Intent || r.OrderID != "" && r.OrderID != e.OrderID {
		return false
	}
	for k := range l.Orders {
		other := &l.Orders[k]
		if other == r {
			continue
		}
		if other.OrderID == e.OrderID {
			return false
		}
		for _, f := range e.Fills {
			if _, ok := other.Fills[f.ID]; ok || other.FeeID == f.ID {
				return false
			}
		}
		if e.Fee != nil {
			if _, ok := other.Fills[e.Fee.ID]; ok || other.FeeID == e.Fee.ID {
				return false
			}
		}
	}
	r.OrderID = e.OrderID
	for _, f := range e.Fills {
		if !validID(f.ID) || f.Account != l.Account || f.OrderID != r.OrderID || f.Symbol != r.Intent.Symbol || f.Side != r.Intent.Side || f.Qty <= 0 || r.FeeID == f.ID {
			return false
		}
		if old, ok := r.Fills[f.ID]; ok {
			if old != f.Qty {
				return false
			}
			slog.Debug("ignored repeated BTC execution")
			continue
		}
		if r.Settled {
			return false
		}
		r.Fills[f.ID] = f.Qty
	}
	if fee := e.Fee; fee != nil {
		if !validID(fee.ID) || fee.Account != l.Account || fee.OrderID != r.OrderID || fee.Qty <= 0 || r.Fills[fee.ID] != 0 || r.FeeID != "" && fee.ID != r.FeeID || (r.Settled || r.FeeID != "") && fee.Qty != r.Deduction {
			return false
		}
		r.FeeID, r.Deduction = fee.ID, fee.Qty
	}
	if e.Executed < 0 || r.Terminal != "" && e.Executed > r.Gross {
		return false
	}
	r.MaxExecuted = max(r.MaxExecuted, e.Executed)
	switch e.Status {
	case "filled", "canceled", "expired", "rejected":
		if e.Executed < r.MaxExecuted || e.Status == "filled" && e.Executed == 0 || e.Status == "rejected" && e.Executed != 0 {
			return false
		}
		if r.Terminal != "" && (e.Status != r.Terminal || e.Executed != r.Gross) {
			return false
		}
		r.Terminal, r.Gross = e.Status, e.Executed
	default:
		slog.Debug("ignored nonterminal BTC status")
		return true
	}
	if r.Settled {
		return true
	}
	if !e.ActivityReconciled {
		return true
	}
	return l.settle(r, e.After)
}

func (l *ledger) settle(r *Receipt, p Position) bool {
	remaining := r.Gross
	for _, q := range r.Fills {
		if q > remaining {
			return false
		}
		remaining -= q
	}
	if remaining != 0 || p.Total < Floor || !p.matches(l.Account, p.Total-Floor) {
		return true
	}
	delta := p.Total - r.Before.Total
	if r.Intent.Side == "sell" {
		if r.Gross > l.Managed || r.Terminal == "filled" && r.Gross != l.Managed || r.Deduction > l.Managed-r.Gross {
			return false
		}
		if delta != -r.Gross-r.Deduction {
			return true
		}
	} else {
		if delta < 0 || delta > r.Gross || r.Gross > 0 && delta == 0 {
			return true
		}
		debit := r.Gross - delta
		if r.FeeID != "" {
			if debit != r.Deduction {
				return true
			}
		} else {
			// Only the observed 25 bp pattern (nearest billionth) can be
			// provisionally netted. Never fabricate an attributed fee.
			if debit != r.Gross/400+(r.Gross%400+200)/400 {
				return true
			}
			r.Deduction = debit
		}
	}
	r.After, r.NetChange, r.Settled = p, delta, true
	l.Managed = p.Total - Floor
	return true
}
