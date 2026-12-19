//go:build gelt_btc_paper

package main

import (
	"bytes"
	"io"
	"testing"
	"time"
)

// Start at the existing lost-ack + 404 fixture. Only a subsequent
// independent inspection can produce terminal evidence.
func priorCase(t *testing.T) (*paperOperator, *fixture, *fixture, runner, plan) {
	t.Helper()
	op, f, old := operatorFixture(t, true)
	s, err := op.journal(sessionSlot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.dir.Close() }()
	m, err := s.load(op.approval, op.release)
	if err != nil {
		t.Fatal(err)
	}
	inspect := old.runner()
	inspect.api.rt = &replayHTTP{f: old}
	old.missing = false
	old.status = "canceled"
	return op, f, old, inspect, m
}

func TestPriorZeroEntry(t *testing.T) {
	for _, status := range []string{"canceled", "expired", "rejected"} {
		t.Run(status, func(t *testing.T) {
			op, f, old, inspect, m := priorCase(t)
			old.status = status
			old.brokerID = "33333333-3333-4333-8333-333333333333"
			original := inspect.state.read("intent")
			proof, err := inspect.reconcileZero(t.Context(), op.priorApproval, m)
			if err != nil || proof == nil || old.lookups != 3 {
				t.Fatal("inspection", err)
			}
			op.zero = proof
			f.lost = true
			args := []string{sessionCommand}
			if sessionEntry(args, op, io.Discard) == nil || f.posts != 1 || f.client != m.client() || f.client == old.client {
				t.Fatal("lost acknowledgement")
			}
			op.zero = nil
			op.daily = nil
			if sessionEntry(args, op, io.Discard) != nil || f.posts != 1 || f.lookups != 1 || old.lookups != 3 || old.posts != 1 || old.deletes != 0 || f.deletes != 0 {
				t.Fatal("recovery")
			}
			if len(original) == 0 || !bytes.Equal(original, inspect.state.read("intent")) || string(inspect.state.read("stop")) != "stop" {
				t.Fatal("changed predecessor")
			}
		})
	}
}

func TestPriorRefusal(t *testing.T) {
	for _, mode := range []string{"404", "cancel_acknowledged", "pending_cancel", "partial", "activity", "open", "cash", "position", "conflict", "wrong-account", "wrong-client", "wrong-broker", "wrong-plan", "unbound", "stop", "expiry", "late-conflict", "late-fill"} {
		t.Run(mode, func(t *testing.T) {
			op, f, old, inspect, m := priorCase(t)
			switch mode {
			case "404":
				old.missing = true
			case "cancel_acknowledged", "pending_cancel":
				old.status = mode
			case "partial":
				old.filled = "0.40"
				old.cash = "160"
				old.positions = `[{"symbol":"BTCUSD","asset_class":"crypto","side":"long","qty":"0.399"}]`
				old.activities = `[{"id":"one","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"100"},{"id":"fee","activity_type":"CFEE","symbol":"BTCUSD","net_amount":"0","qty":"-0.001"}]`
			case "activity":
				old.activities = `[{"id":"one","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"100"}]`
			case "open":
				old.open = `[{"id":"` + orderID + `","client_order_id":"` + old.client + `"}]`
			case "cash":
				old.cash = "199"
			case "position":
				old.positions = `[{"qty":"0.01"}]`
			case "conflict":
				inspect.state.conflict("fixture")
			case "wrong-account":
				old.wrongAccount = true
			case "wrong-client":
				old.otherClient = true
			case "wrong-broker":
				if !inspect.state.remember("broker", orderID) {
					t.Fatal("pin")
				}
				old.wrongID = true
			case "wrong-plan":
				m.MaxFeeUSD = "0.99"
			}
			proof, err := inspect.reconcileZero(t.Context(), op.priorApproval, m)
			op.zero = proof
			h := op.api.rt.(*replayHTTP)
			switch mode {
			case "wrong-plan", "unbound", "stop", "expiry", "late-conflict", "late-fill":
				if err != nil || proof == nil {
					t.Fatal("missing control proof", err)
				}
				switch mode {
				case "unbound":
					op.zero = nil
				case "stop":
					h.beforeGrant = func() {
						if sessionEntry([]string{sessionStop}, op, io.Discard) != nil {
							t.Fatal("stop")
						}
					}
				case "expiry":
					h.beforeGrant = func() { f.now.Boot += int64(24 * time.Hour) }
				case "late-conflict":
					h.beforeGrant = func() { inspect.state.conflict("late") }
				case "late-fill":
					h.beforeGrant = func() {
						if !inspect.state.remember(activityName("late"), "fill") {
							t.Fatal("late execution")
						}
					}
				}
			default:
				if err == nil || proof != nil {
					t.Fatal("invalid proof")
				}
			}
			if sessionEntry([]string{sessionCommand}, op, io.Discard) == nil || f.posts != 0 || old.posts != 1 || old.deletes != 0 {
				t.Fatal("successor admitted")
			}
		})
	}
}
