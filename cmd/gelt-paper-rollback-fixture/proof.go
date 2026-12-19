// Command gelt-paper-rollback-fixture evaluates closed synthetic evidence.
// It cannot connect to a broker, load a credential or accept a release.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"time"
)

const paper = "https://paper-api.alpaca.markets"

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var errRefused = errors.New("synthetic evidence refused")

// Fixed synthetic scale: quantities are hundredths of BTC. All money
// (including the price per whole BTC) is integer USD cents.
type manifest struct {
	Origin, Account, Release, Session, Owner, Rollback string
	Start, End                                         time.Time
	Quantity, Limit, MaxFees, Cap, BaselineCash        int64
}

func approved() manifest {
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	return manifest{paper, "fixture-paper", "synthetic-release-1", "one", "fixture-owner", "independent-fixture", start, start.Add(24 * time.Hour), 100, 10000, 50, 10050, 20000}
}

func hash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type order struct {
	Origin, Account, ClientID, Symbol, Side, Kind, TIF string
	Quantity, Limit                                    int64
}

func (m manifest) order() order {
	return order{paper, m.Account, "g488-" + hash(m)[:40], "BTC/USD", "buy", "limit", "gtc", m.Quantity, m.Limit}
}

type baseline struct {
	Origin, Account, Release, ApprovalDigest, Rollback                                     string
	At                                                                                     time.Time
	Cash                                                                                   int64
	ActiveUSD, Flat, NoOpenOrders, Complete, Exclusive, RollbackReady, ClockOK, Supervised bool
}

func (m manifest) allows(b baseline, at time.Time) bool {
	return m == approved() && m.Quantity == 100 && m.Limit <= m.Cap-m.MaxFees && m.Cap <= m.BaselineCash &&
		at.Location() == time.UTC && !at.Before(m.Start) && at.Before(m.End) && b.At.Location() == time.UTC && b.At.Equal(at) &&
		b.Origin == paper && b.Account == m.Account && b.Release == m.Release && b.ApprovalDigest == hash(m) &&
		b.Rollback == m.Rollback && b.Cash == m.BaselineCash && b.ActiveUSD && b.Flat && b.NoOpenOrders &&
		b.Complete && b.Exclusive && b.RollbackReady && b.ClockOK && b.Supervised
}

type fill struct {
	ID, BrokerID         string
	Quantity, Price, Fee int64
}
type page struct {
	Account, Snapshot, Cursor, Next string
	AllAssets                       bool
	IDs                             []string
}
type proof struct {
	Order                                                                                             order
	Payload, BrokerID, Snapshot, Status                                                               string
	Sequence                                                                                          int64
	AsOf                                                                                              time.Time
	Authoritative, ExecutionsComplete, PositionsComplete, CashComplete, FeesComplete, NoOtherActivity bool
	Cumulative, Position, Cash, Fees                                                                  int64
	Executions                                                                                        []fill
	Open                                                                                              []page
}

type balance struct {
	Filled, Pending, Released, Cash, Fees, Position int64
	Terminal                                        bool
}

func held(m manifest) balance { return balance{Pending: m.Quantity} }

// A separate owner snapshot must enumerate the entire account. Never
// infer closure from cancellation success, a local latch, or a missing ID.
func (p proof) openOnly(target bool) bool {
	if len(p.Open) == 0 || len(p.Open) > 32 {
		return false
	}
	expected := ""
	seen := map[string]bool{}
	found := false
	for i, o := range p.Open {
		if o.IDs == nil || !o.AllAssets || o.Account != p.Order.Account || o.Snapshot != p.Snapshot ||
			(o.Next != "" && !identifier.MatchString(o.Next)) || o.Cursor != expected || seen[o.Cursor] || (o.Next == "") != (i == len(p.Open)-1) {
			return false
		}
		seen[o.Cursor] = true
		expected = o.Next
		for _, id := range o.IDs {
			if found || id != p.BrokerID {
				return false
			}
			found = true
		}
	}
	return found == target
}

// Independent of the runner database. The owner needs the frozen
// manifest and independently collected full account evidence.
func reconcile(m manifest, p proof) (balance, error) {
	if m != approved() || p.Order != m.order() || p.Payload != hash(p.Order) || !identifier.MatchString(p.BrokerID) || !identifier.MatchString(p.Snapshot) ||
		p.Sequence <= 0 || p.AsOf.Location() != time.UTC || p.AsOf.Before(m.Start) || !p.Authoritative ||
		!p.ExecutionsComplete || !p.PositionsComplete || !p.CashComplete || !p.FeesComplete || !p.NoOtherActivity {
		return held(approved()), errRefused
	}
	b := held(m)
	b.Cash = m.BaselineCash
	ids := map[string]fill{}
	for _, f := range p.Executions {
		if prev, ok := ids[f.ID]; ok {
			if f != prev {
				return held(m), errRefused
			}
			continue
		}
		if !identifier.MatchString(f.ID) || f.BrokerID != p.BrokerID || f.Quantity <= 0 || f.Quantity > b.Pending || f.Price <= 0 || f.Price > m.Limit ||
			f.Fee < 0 || f.Fee > m.MaxFees-b.Fees || f.Price*f.Quantity%100 != 0 {
			return held(m), errRefused
		}
		ids[f.ID] = f
		b.Filled += f.Quantity
		b.Pending -= f.Quantity
		b.Fees += f.Fee
		b.Cash -= f.Price*f.Quantity/100 + f.Fee
	}
	b.Position = b.Filled
	if b.Filled != p.Cumulative || p.Position != b.Position || p.Fees != b.Fees || p.Cash != b.Cash {
		return held(m), errRefused
	}
	switch p.Status {
	case "new":
		b.Terminal = false
	case "partially_filled", "pending_cancel":
	case "filled", "canceled", "rejected", "expired":
		b.Terminal = true
	default:
		return held(m), errRefused
	}
	if (p.Status == "filled") != (b.Pending == 0) || (p.Status == "rejected" || p.Status == "new") && b.Filled != 0 ||
		p.Status == "partially_filled" && b.Filled == 0 || !p.openOnly(!b.Terminal) {
		return held(m), errRefused
	}
	if b.Terminal {
		b.Released = b.Pending
		b.Pending = 0
	}
	return b, nil
}

// A cancel target is a typed ID, never a URL or an account-wide action.
func cancelTarget(m manifest, p proof) (string, error) {
	b, err := reconcile(m, p)
	if err != nil || b.Terminal || p.Status == "pending_cancel" {
		return "", errRefused
	}
	return p.BrokerID, nil
}

func preserves(old, next proof) bool {
	if old.BrokerID != next.BrokerID || next.AsOf.Before(old.AsOf) {
		return false
	}
	if old.Sequence == next.Sequence {
		return reflect.DeepEqual(old, next)
	}
	prior := map[string]fill{}
	for _, f := range next.Executions {
		prior[f.ID] = f
	}
	for _, f := range old.Executions {
		if prior[f.ID] != f {
			return false
		}
	}
	return true
}

// All fields are synthetic. A reviewer can recompute the residual from
// this packet without using the runner's local balance or terminal flag.
type rollbackPacket struct {
	Manifest      manifest
	CancelTarget  string
	CancelStatus  int
	FinalSnapshot proof
}

func (p rollbackPacket) check() (balance, error) {
	if p.CancelStatus != 204 || p.CancelTarget != p.FinalSnapshot.BrokerID {
		return held(approved()), errRefused
	}
	return reconcile(p.Manifest, p.FinalSnapshot)
}
