package books

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gelt/internal/brk150"
	"gelt/internal/brk150/inventory"
	"gelt/internal/money"
	"gelt/pkg/rules"
	"gelt/pkg/strategies"
)

// All USD amounts are microdollars. BTC amounts are billionths.
const (
	Pair            = "BTC/USD"
	Fixed           = "BRK150"
	Ticket    int64 = 10_000_000
	maxAmount int64 = 1_000_000_000
)

var id = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,100}$`)

// SHA-256 of JSON string "BRK150:BTC/USD:150-prior-UTC-daily-closes:v1".
const FixedDigest = "2018d0b35beee361f4b7419eab3cbe7fc79b82b0631b014982980c6d5c5fd9d2"

type Evidence struct {
	Strategy, ConfigSHA256, ReceiptID, Status string
	Synthetic                                 bool
}
type Approval struct {
	Strategy, Name, ConfigSHA256 string
	Packet                       []byte // empty only for BRK150
	Initial                      int64
	Paper                        bool
	Proof                        Evidence
}
type Window struct {
	Run        string
	Start, End time.Time
}
type Plan struct {
	Policies  map[string]Policy
	Approvals []Approval
	Windows   []Window
	Cap       int64
}
type Book struct {
	Allocation     *Allocation `json:",omitempty"`
	Approval       Approval
	Asset          string
	Paused         bool
	Virtual, Paper Balance
}
type Balance struct{ Initial, Cash, Qty, Basis, Realized, Fees, BTCFees int64 }
type Decision struct {
	Strategy, ConfigSHA256, Run, Pair, Signal, InputSHA256 string
	Slot, At                                               time.Time
	VirtualSide                                            string
	VirtualQty                                             int64
	Close                                                  money.Decimal `json:",omitzero"`
}

// Journal.update verifies the checksum and canonical bytes on every read.
// Preserve the old numeric close, including omission of zero and the JSON
// exponent cutoffs, without converting the decimal through binary floating point.
func (d Decision) MarshalJSON() ([]byte, error) {
	type fields Decision
	var closeNumber json.Number
	if !d.Close.IsZero() {
		text := d.Close.String()
		if !d.Close.Valid() || d.Close.Sign() < 0 || strings.Contains(text, "/") {
			return nil, ErrHold
		}
		whole, fraction, _ := strings.Cut(text, ".")
		digits := whole + fraction
		significant := strings.TrimLeft(digits, "0")
		exponent := len(whole) - 1 - (len(digits) - len(significant))
		if exponent < -6 || exponent >= 21 {
			mantissa := strings.TrimRight(significant, "0")
			if len(mantissa) > 1 {
				mantissa = mantissa[:1] + "." + mantissa[1:]
			}
			text = fmt.Sprintf("%se%+d", mantissa, exponent)
		}
		closeNumber = json.Number(text)
	}
	return json.Marshal(struct {
		*fields
		Close json.Number `json:",omitempty"`
	}{(*fields)(&d), closeNumber})
}

type State struct {
	Account           string
	Windows           []Window
	Books             map[string]*Book
	Cap, Committed    int64
	Last, Clock       time.Time
	Stopped, Conflict bool
	Decisions         []Decision
	Virtual           []VirtualFill
	Orders            []Order
	Settled           []Exit
	Transitions       []Transition `json:",omitempty"`
}

func initialize(account string, p Plan) (*State, error) {
	if p.Cap < Ticket || p.Cap > 90_000_000 || len(p.Windows) == 0 || len(p.Approvals) == 0 {
		return nil, ErrHold
	}
	s := &State{Account: account, Cap: p.Cap, Windows: p.Windows, Books: map[string]*Book{}}
	seen := map[string]bool{}
	for i, w := range p.Windows {
		if !id.MatchString(w.Run) || seen[w.Run] || w.Start.IsZero() || !w.End.After(w.Start) || w.End.Sub(w.Start) > 24*time.Hour || i > 0 && w.Start.Before(p.Windows[i-1].End) {
			return nil, ErrHold
		}
		seen[w.Run] = true
	}
	if p.Policies != nil && len(p.Policies) != len(p.Approvals) {
		return nil, ErrHold
	}
	registry := new(rules.Registry)
	receipts := map[string]bool{}
	for _, a := range p.Approvals {
		e := a.Proof
		if !id.MatchString(a.Strategy) || s.Books[a.Strategy] != nil || a.Initial < Ticket || a.Initial > maxAmount || !e.Synthetic || e.Status != "PASS" || !id.MatchString(e.ReceiptID) || receipts[e.ReceiptID] || e.Strategy != a.Strategy || e.ConfigSHA256 != a.ConfigSHA256 {
			return nil, ErrHold
		}
		receipts[e.ReceiptID] = true
		if a.Strategy == Fixed {
			if len(a.Packet) != 0 || a.ConfigSHA256 != FixedDigest {
				return nil, ErrHold
			}
		} else {
			r := registry.Compile(a.Packet)
			if r.Status != rules.Accepted || r.Config.StrategyID != a.Strategy || r.Digest != a.ConfigSHA256 {
				return nil, ErrHold
			}
		}
		bal := Balance{Initial: a.Initial, Cash: a.Initial}
		s.Books[a.Strategy] = &Book{Approval: a, Asset: Pair, Virtual: bal, Paper: bal}
		if p.Policies != nil {
			policy := p.Policies[a.Strategy]
			if !policy.valid(a, p.Cap) {
				return nil, ErrHold
			}
			s.Books[a.Strategy].Allocation = &Allocation{Policy: policy, Stage: Candidate}
		}
	}
	return s, nil
}

// Feed contains only finalized BTC/USD hourly closes in ascending order.
// Midnight samples also supply the daily close series.
type Feed struct {
	Pair string
	Bars []rules.Bar
}

// The feed digest and compiled conditions use JSON numbers. Consume their
// canonical decimal spelling before computing returns or comparing thresholds.
func barClose(b rules.Bar) (money.Decimal, bool) {
	raw, err := json.Marshal(b.Close)
	var price money.Decimal
	if err != nil || price.UnmarshalJSON(raw) != nil || price.Sign() <= 0 {
		return money.Decimal{}, false
	}
	return price, true
}

func matches(d rules.Definition, x money.Decimal) bool {
	anyMatch := d.LogicalOp == strategies.LogOpOr
	for _, c := range d.Conditions {
		raw, err := json.Marshal(c.Threshold)
		var threshold money.Decimal
		if err != nil || threshold.UnmarshalJSON(raw) != nil {
			return false
		}
		cmp := x.Cmp(threshold)
		var match bool
		switch c.Operator {
		case strategies.OpGreaterThan:
			match = cmp > 0
		case strategies.OpLessThan:
			match = cmp < 0
		case strategies.OpEquals:
			match = cmp == 0
		case strategies.OpGreaterThanOrEqual:
			match = cmp >= 0
		case strategies.OpLessThanOrEqual:
			match = cmp <= 0
		case strategies.OpNotEquals:
			match = cmp != 0
		}
		if match == anyMatch {
			return anyMatch
		}
	}
	return !anyMatch
}
func signal(a Approval, f Feed, slot, at time.Time) string {
	if f.Pair != Pair {
		return "GAP"
	}
	if a.Strategy == Fixed {
		if slot.UTC().Hour() != 0 || at.Sub(slot) < 30*time.Second || at.Sub(slot) >= 120*time.Second {
			return "GAP"
		}
		var daily []string
		for _, b := range f.Bars {
			if b.End.Before(slot.AddDate(0, 0, -brk150.Count)) || b.End.UTC().Hour() != 0 || !b.End.Equal(b.End.Truncate(time.Hour)) {
				continue
			}
			if len(daily) > brk150.Count || !b.End.Equal(slot.AddDate(0, 0, len(daily)-brk150.Count)) || b.KnownAt.Before(b.End) || b.KnownAt.After(at) || len(daily) < brk150.Count && !b.KnownAt.Before(slot) {
				return "GAP"
			}
			daily = append(daily, strconv.FormatFloat(b.Close, 'g', -1, 64))
		}
		if len(daily) != brk150.Count+1 {
			return "GAP"
		}
		return brk150.Decision(brk150.Maximum(daily[:brk150.Count]), daily[brk150.Count])
	}
	c := new(rules.Registry).Compile(a.Packet).Config
	n := c.Feature.Lookback + 1
	if len(f.Bars) < n || !at.Before(c.ExpiresAt) {
		return "GAP"
	}
	window := f.Bars[len(f.Bars)-n:]
	// Retain the shared finality, time and gap checks. The statistical
	// return from AsOf is not suitable for exact boundary decisions.
	if _, ok := c.Feature.AsOf(window, at); !ok {
		return "GAP"
	}
	first, okFirst := barClose(window[0])
	last, okLast := barClose(window[n-1])
	if !okFirst || !okLast {
		return "GAP"
	}
	v := last.Sub(first).Quo(first)
	if !v.Valid() {
		return "GAP"
	}
	if matches(c.Exit, v) {
		return "CASH"
	}
	if matches(c.Entry, v) {
		return "LONG"
	}
	return "HOLD"
}

func (b Balance) target(signal string, minimum int64) (string, int64) {
	if signal == "LONG" && b.Qty == 0 && b.Cash >= Ticket {
		return "buy", 0
	}
	if signal == "CASH" && b.Qty >= minimum {
		return "sell", b.Qty
	}
	return "", 0
}
func (s *State) window(at time.Time) string {
	for _, w := range s.Windows {
		if !at.Before(w.Start) && at.Before(w.End) {
			return w.Run
		}
	}
	return ""
}
func (s *State) managed() int64 {
	var sum int64
	for _, b := range s.Books {
		sum += b.Paper.Qty
	}
	return sum
}
func position(p inventory.Position, account string, qty int64) bool {
	return p.Account == account && p.Total == inventory.Floor+qty && p.Available == p.Total && p.OpenOrdersChecked && p.OpenBTCOrders == 0
}

type Sample struct {
	At       time.Time
	Feed     Feed
	Allocate string // at most one requested Paper strategy
	Before   inventory.Position
	Minimum  int64
}

// Tick is the sole synthetic writer grant. Stored orders are lookup-only.
// One transaction evaluates every book and consumes the shared window.
func (j Journal) Tick(x Sample) (Intent, error) {
	var grant Intent
	blocked := false
	err := j.update(func(s *State) error {
		at := x.At.UTC()
		slot := at.Truncate(time.Hour)
		run := s.window(at)
		if s.Stopped || s.Conflict || at.Before(s.Clock) {
			return ErrHold
		}
		s.Clock = at
		if !slot.After(s.Last) || run == "" || at.Sub(slot) >= 120*time.Second {
			blocked = true
			return nil
		}
		if len(x.Feed.Bars) > 10000 {
			return ErrHold
		}
		s.Last = slot
		keys := make([]string, 0, len(s.Books))
		for k := range s.Books {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		input := digest(x.Feed)
		if input == "" {
			x.Feed = Feed{}
		}
		for _, k := range keys {
			b := s.Books[k]
			a := b.Allocation
			if b.Paused || a != nil && (!a.active(at) || a.Stage != Shadow && a.Stage != Allocated) {
				continue
			}
			sig := signal(b.Approval, x.Feed, slot, at)
			side, qty := b.Virtual.target(sig, 1)
			d := Decision{k, b.Approval.ConfigSHA256, run, Pair, sig, input, slot, at, side, qty, money.Decimal{}}
			if a != nil && a.Stage == Shadow {
				if a.AwaitingVirtual || sig == "GAP" {
					a.Shadow.Incomplete = true
				}
				a.AwaitingVirtual = side != ""
			}
			if a != nil && sig != "GAP" && len(x.Feed.Bars) > 0 {
				last := x.Feed.Bars[len(x.Feed.Bars)-1]
				if last.End.Equal(slot) {
					d.Close, _ = barClose(last)
				}
			}
			s.Decisions = append(s.Decisions, d)
			if k != x.Allocate || !b.Approval.Paper {
				continue
			}
			side, qty = b.Paper.target(sig, x.Minimum)
			if side == "" {
				continue
			}
			if a != nil && (!a.admit(at, side) || d.Close.Sign() <= 0) {
				blocked = true
				continue
			}
			if x.Minimum <= 0 || s.pending() != nil || len(s.Orders) > 0 && s.Orders[len(s.Orders)-1].Intent.Run == run {
				blocked = true
				continue
			}
			if !position(x.Before, s.Account, s.managed()) {
				s.Conflict = true
				blocked = true
				continue
			}
			i := Intent{Strategy: k, Run: run, DecisionSlot: slot, ConfigSHA256: d.ConfigSHA256}
			i.Intent = inventory.Intent{Account: s.Account, Slot: slot.Format(time.RFC3339), Symbol: Pair, Side: side, Type: "market", TimeInForce: "ioc"}
			if side == "buy" {
				if a != nil {
					a.Reserved -= Ticket
				} else if s.Committed+Ticket > s.Cap {
					blocked = true
					continue
				}
				i.Notional = "10.00"
				s.Committed += Ticket
			} else {
				i.Qty = inventory.Decimal(qty)
			}
			i.ClientID = fmt.Sprintf("books-%.40s", digest(i))
			s.Orders = append(s.Orders, Order{Intent: i, At: at, Before: x.Before})
			grant = i
		}
		return nil
	})
	if err != nil {
		return Intent{}, err
	}
	if blocked {
		return Intent{}, ErrHold
	}
	return grant, nil
}
