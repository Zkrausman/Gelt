package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func ready(m manifest, at time.Time) baseline {
	return baseline{paper, m.Account, m.Release, hash(m), m.Rollback, at, m.BaselineCash, true, true, true, true, true, true, true, true}
}

// Fixed fake responses, never used to construct a hosted request.
func snapshot(seq int64, status string, fills ...fill) proof {
	m := approved()
	o := m.order()
	p := proof{Order: o, Payload: hash(o), BrokerID: "fixture-id", Snapshot: "snapshot-" + strconv.FormatInt(seq, 10), Status: status, Sequence: seq, AsOf: m.Start.Add(time.Duration(seq) * time.Second),
		Authoritative: true, ExecutionsComplete: true, PositionsComplete: true, CashComplete: true, FeesComplete: true, NoOtherActivity: true,
		Cash: m.BaselineCash, Executions: fills}
	seen := map[string]bool{}
	for _, f := range fills {
		if seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		p.Cumulative += f.Quantity
		p.Fees += f.Fee
		p.Cash -= f.Price*f.Quantity/100 + f.Fee
	}
	p.Position = p.Cumulative
	p.Open = []page{{m.Account, p.Snapshot, "", "next", true, []string{}}, {m.Account, p.Snapshot, "next", "", true, []string{}}}
	if status == "new" || status == "partially_filled" || status == "pending_cancel" {
		p.Open[1].IDs = []string{p.BrokerID}
	}
	return p
}

type receipt struct {
	Synthetic                 bool
	HostedProof               string
	QuantityUnit, MoneyUnit   string
	After204, LateFill, Final balance
	OwnerEvidence             rollbackPacket
}

func run(args []string) (receipt, error) {
	if len(args) != 1 || args[0] != "--synthetic" {
		return receipt{}, errRefused
	}
	dir, err := os.MkdirTemp("", "rollback-")
	if err != nil {
		return receipt{}, errRefused
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "intent.sqlite")
	m := approved()
	db, err := journal(path, true)
	if err != nil {
		return receipt{}, errRefused
	}
	defer func() { _ = db.Close() }()
	first := fill{"a", "fixture-id", 40, 10000, 4}
	late := fill{"b", "fixture-id", 10, 10000, 1}
	if reserve(db, m, ready(m, m.Start), m.Start) != nil || dispatch(db, m, ready(m, m.Start), m.Start) != nil ||
		publishFake(db, snapshot(1, "partially_filled", first)) != nil || stop(db) != nil || db.Close() != nil {
		return receipt{}, errRefused
	}
	// Independent owner session after the runner has closed.
	owner, err := journal(path, false)
	if err != nil {
		return receipt{}, errRefused
	}
	defer func() { _ = owner.Close() }()
	if cancelFake(owner, m, "fixture-id") != nil {
		return receipt{}, errRefused
	}
	a, err := recoverOrder(owner, m)
	if err != nil || publishFake(owner, snapshot(2, "pending_cancel", late, first, first)) != nil {
		return receipt{}, errRefused
	}
	b, err := recoverOrder(owner, m)
	if err != nil {
		return receipt{}, errRefused
	}
	final := snapshot(3, "canceled", first, late)
	if publishFake(owner, final) != nil {
		return receipt{}, errRefused
	}
	c, err := recoverOrder(owner, m)
	packet, e := ownerEvidence(owner, m)
	if e != nil {
		return receipt{}, errRefused
	}
	independent, e := packet.check()
	if err != nil || e != nil || independent != c || !c.Terminal {
		return receipt{}, errRefused
	}
	return receipt{true, "NOT PROVED", "0.01 BTC", "USD cents", a, b, c, packet}, nil
}

func main() {
	r, err := run(os.Args[1:])
	if err != nil || json.NewEncoder(os.Stdout).Encode(r) != nil {
		os.Exit(1)
	}
}
