package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math"
	"time"
)

const (
	localLimit int64 = 90_000_000
	grossLimit int64 = 100_000_000
	account          = "synthetic-paper"
	strategy         = "BRK150-v1"
)

// All money in the book is integer micro-USD. The injected pricing fixture
// supplies nano-USD. Round up once, without adding to a possibly maximal int.
func micros(nano int64) int64 {
	if nano < 0 {
		return -1
	}
	if nano == 0 {
		return 0
	}
	return 1 + (nano-1)/1000
}

type coverage struct {
	Scope, Month                                  string
	AsOf                                          time.Time
	Complete, LagCovered, Exclusive, OutsideKnown bool
	Prior, OtherPending, Outside                  int64
}

func (c coverage) fits(now time.Time, hold int64) bool {
	return c.Scope == account && c.Month == now.Format("2006-01") && c.AsOf.Location() == time.UTC &&
		c.Month == c.AsOf.Format("2006-01") && !now.Before(c.AsOf) && now.Sub(c.AsOf) <= 120*time.Second &&
		c.Complete && c.OutsideKnown && c.LagCovered && c.Exclusive && c.OtherPending == 0 &&
		c.Prior >= 0 && c.Prior < localLimit && hold > 0 && hold <= localLimit-c.Prior &&
		c.Outside >= 0 && c.Outside <= grossLimit-c.Prior-hold
}

type order struct {
	ClientID, Account, Strategy, Session, Origin, Pair, Side, Kind, TIF, Evidence string
	Quantity                                                                      int64
}

func original(r receipt) order {
	session := r.Session.Format(time.DateOnly)
	id := sha256.Sum256([]byte(strategy + "/BTC/USD/" + session + "/" + account))
	return order{"g46-" + base64.RawURLEncoding.EncodeToString(id[:]), account, strategy, session,
		"https://paper-api.alpaca.markets", "BTC/USD", "buy", "market", "gtc", r.InputDigest, 10}
}
func (o order) hash() string {
	body, _ := json.Marshal(o)
	return digest(body)
}

type execution struct {
	ID       string
	Quantity int64
}
type snapshot struct {
	Order                                                          order
	PayloadHash, BrokerID, Status                                  string
	Sequence                                                       int64
	Authoritative, OrdersComplete, FillsComplete, PositionComplete bool
	Filled, Position                                               int64
	Executions                                                     []execution
}
type usage struct {
	ClientID, PayloadHash, RequestID, Month string
	Trusted, Final, CostKnown               bool
	NanoUSD                                 int64
}

type book struct {
	MaximumNano                           int64
	Synthetic                             bool
	Version                               int64
	Last                                  stamp
	Stopped, Expired, ClockFault, Overrun bool
	Order                                 order
	PayloadHash                           string
	Coverage                              coverage
	ModelHeldMicroUSD, ModelSpentMicroUSD int64
	Settled                               *usage
	FakeDispatches                        int
	Status, BrokerID                      string
	Sequence                              int64
	Fills                                 map[string]int64
	Filled, Pending, Released             int64
	Terminal                              bool
}

func (b *book) reconcile(s snapshot) bool {
	if b.FakeDispatches != 1 || s.Order != b.Order || s.PayloadHash != b.PayloadHash || s.BrokerID == "" ||
		(b.BrokerID != "" && b.BrokerID != s.BrokerID) || !s.Authoritative || !s.OrdersComplete ||
		!s.FillsComplete || !s.PositionComplete || s.Sequence <= 0 || s.Sequence < b.Sequence {
		return false
	}
	fills := make(map[string]int64)
	var total int64
	for _, x := range s.Executions {
		if x.ID == "" || x.Quantity <= 0 {
			return false
		}
		if n, ok := fills[x.ID]; ok {
			if n != x.Quantity {
				return false
			}
			continue
		}
		if x.Quantity > b.Order.Quantity-total {
			return false
		}
		fills[x.ID] = x.Quantity
		total += x.Quantity
	}
	for id, n := range b.Fills {
		if fills[id] != n {
			return false
		}
	}
	if s.Filled != total || s.Position != total {
		return false
	}
	if b.Terminal || s.Sequence == b.Sequence {
		return b.Status == s.Status && b.Filled == total
	}
	terminal := false
	switch s.Status {
	case "accepted":
		if total != 0 {
			return false
		}
	case "partially_filled":
		if total == 0 || total >= b.Order.Quantity {
			return false
		}
	case "pending_cancel", "cancel_ack":
	case "rejected":
		if total != 0 || b.BrokerID != "" {
			return false
		}
		terminal = true
	case "filled":
		if total != b.Order.Quantity {
			return false
		}
		terminal = true
	case "canceled", "expired":
		if total >= b.Order.Quantity {
			return false
		}
		terminal = true
	default:
		return false
	}
	b.Sequence, b.Status, b.BrokerID, b.Fills = s.Sequence, s.Status, s.BrokerID, fills
	b.Filled, b.Pending, b.Terminal = total, b.Order.Quantity-total, terminal
	if terminal {
		b.Released, b.Pending = b.Pending, 0
	}
	return true
}

func (b *book) settle(u usage) bool {
	if b.FakeDispatches != 1 || !u.Trusted || !u.Final || !u.CostKnown || u.ClientID != b.Order.ClientID ||
		u.PayloadHash != b.PayloadHash || u.Month != b.Coverage.Month || u.RequestID != "usage/"+b.Order.ClientID || u.NanoUSD < 0 {
		return false
	}
	if b.Settled != nil {
		return *b.Settled == u
	}
	amount := micros(u.NanoUSD)
	if amount > b.ModelHeldMicroUSD || amount > localLimit-b.Coverage.Prior || amount > grossLimit-b.Coverage.Prior-b.Coverage.Outside {
		b.Overrun = true
	}
	b.Settled, b.ModelSpentMicroUSD, b.ModelHeldMicroUSD = &u, amount, 0
	return true
}

type event struct {
	Key         string
	Kind        string
	At          stamp
	Fence       int64
	Order       order
	PayloadHash string
	Scope       coverage
	MaximumNano int64
	Report      snapshot
	Usage       usage
}

// The dispatch event is the fake transport boundary. Replay reconstructs
// facts only. It never invokes a sender or creates a replacement request.
func (b *book) apply(r receipt, e event) bool {
	if b.Version == math.MaxInt64 {
		return false
	}
	previous := b.Version
	b.Version++
	switch e.Kind {
	case "stop":
		b.Stopped = true
		return true
	case "recover":
		if b.Status == "reserved" {
			b.Status = "stranded"
		}
		return true // invalidates any outstanding worker fence
	case "report":
		return b.reconcile(e.Report)
	case "usage":
		return b.settle(e.Usage)
	case "clock-fault":
		b.ClockFault = true
		return true
	case "expiry":
		b.Expired = true
		return true
	case "reserve", "dispatch":
	default:
		return false
	}
	if b.Stopped || b.Expired || b.ClockFault || b.Overrun || e.Fence != previous ||
		r.Verdict != breakout || !r.Synthetic || !r.ETHObserved || e.Order != original(r) || e.PayloadHash != e.Order.hash() ||
		!e.At.follows(b.Last) || !e.At.UTC.Before(r.Session.Add(120*time.Second)) {
		return false
	}
	b.Last = e.At
	switch e.Kind {
	case "reserve":
		hold := micros(e.MaximumNano)
		if b.Order.ClientID != "" || !e.Scope.fits(e.At.UTC, hold) {
			return false
		}
		b.MaximumNano = e.MaximumNano
		b.Order, b.PayloadHash, b.Coverage = e.Order, e.PayloadHash, e.Scope
		b.Pending, b.ModelHeldMicroUSD, b.Status = e.Order.Quantity, hold, "reserved"
	case "dispatch":
		if b.Status != "reserved" || b.FakeDispatches != 0 || e.Order != b.Order ||
			e.MaximumNano != b.MaximumNano || e.Scope != b.Coverage || !e.Scope.fits(e.At.UTC, b.ModelHeldMicroUSD) {
			return false
		}
		b.FakeDispatches, b.Status = 1, "uncertain"
	}
	return true
}
