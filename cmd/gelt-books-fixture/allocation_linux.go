package main

import (
	"fmt"
	"time"

	"gelt/internal/books"
)

func allocationPlan(packet []byte) books.Plan {
	return planWithProof(packet, approval(momentum, pin, packet, 50_000_000).Proof)
}

func planWithProof(packet []byte, proof books.Evidence) books.Plan {
	a := books.Approval{Strategy: momentum, Name: "Same display name", ConfigSHA256: pin, Packet: packet, Initial: 50_000_000, Paper: true, Proof: proof}
	p := books.Policy{Version: "offline-v1", ConfigSHA256: pin, ReceiptID: a.Proof.ReceiptID,
		Start: start, End: start.AddDate(0, 0, 8), MaxAge: 72 * time.Hour, Capital: a.Initial, Reserve: 2 * books.Ticket,
		MinTrips: 1, MinReturnBP: 30, ReferenceReturnBP: 50, MaxDriftBP: 20, MaxDrawdownBP: 200, MaxSlippageBP: 50}
	plan := books.Plan{Cap: p.Reserve, Approvals: []books.Approval{a}, Policies: map[string]books.Policy{momentum: p}}
	for day := range 8 {
		plan.Windows = append(plan.Windows, books.Window{Run: fmt.Sprintf("day%d", day), Start: start.AddDate(0, 0, day), End: start.AddDate(0, 0, day+1)})
	}
	return plan
}

func allocationSample(day int, managed int64) books.Sample {
	x := sample(day, momentum, managed)
	prices := []float64{53000, 56000, 51000, 49000, 60000, 54000, 50000, 60000}
	for i, b := range x.Feed.Bars {
		if !b.End.Before(start) && b.End.Hour() == 0 {
			x.Feed.Bars[i].Close = prices[int(b.End.Sub(start)/(24*time.Hour))]
		}
	}
	return x
}

func shadowRun(j books.Journal, plan books.Plan) (books.Evaluation, error) {
	if err := j.Init(plan); err != nil {
		return books.Evaluation{}, err
	}
	e := books.Evaluation{Strategy: momentum, ConfigSHA256: pin, At: start, Position: position(0), Source: "backtest"}
	for e.Generation < 2 {
		if _, _, err := j.Evaluate(e); err != nil {
			return e, err
		}
		e.Generation++
	}
	for _, day := range []int{0, 2} {
		x := allocationSample(day, 0)
		x.Allocate = ""
		if _, err := j.Tick(x); err != nil {
			return e, err
		}
		v := books.VirtualFill{Strategy: momentum, Slot: x.At.Truncate(time.Hour), Run: plan.Windows[day].Run, Fee: 1000, Side: "buy",
			Execution: books.Execution{ID: fmt.Sprintf("shadow%d", day), At: x.At.Add(time.Second), Qty: 200000, USD: books.Ticket}}
		if day == 2 {
			v.Side = "sell"
			v.USD = 10_200_000
		}
		if err := j.Simulate(v); err != nil {
			return e, err
		}
		e.At = v.At
	}
	e.Source = books.Virtual
	return e, nil
}

func settlement(i books.Intent, qty, usd, after, fee int64) books.Scan {
	t := books.Terminal{Intent: i, OrderID: "order-" + i.Run, Executed: qty, USD: usd, Status: "filled"}
	if i.Side == "sell" && after != 0 {
		t.Status = "canceled"
	}
	a := books.Activity{Execution: books.Execution{ID: "fill-" + i.Run, At: i.DecisionSlot.Add(2 * time.Minute), Qty: qty, USD: usd},
		Account: i.Account, OrderID: t.OrderID, ClientID: i.ClientID, Pair: books.Pair, Side: i.Side, Kind: "fill"}
	s := books.Scan{Terminal: t, After: position(after), Complete: true, Activities: []books.Activity{a}}
	if fee > 0 {
		a.ID = "fee-" + i.Run
		a.Kind = "fee_usd"
		a.Qty = 0
		a.USD = fee
		s.Activities = append(s.Activities, a)
	}
	return s
}

func allocationRun(j books.Journal, packet []byte) (books.State, error) {
	e, err := shadowRun(j, allocationPlan(packet))
	if err != nil {
		return books.State{}, err
	}
	for range 2 {
		if _, _, err = j.Evaluate(e); err != nil {
			return books.State{}, err
		}
	}
	var before int64
	for day, row := range [][4]int64{{166667, books.Ticket, 166667, 0}, {66667, 3600000, 100000, 1000}, {100000, 5000000, 0, 2000}} {
		i, err := j.Tick(allocationSample(day+4, before))
		if err != nil || i.ClientID == "" {
			return books.State{}, books.ErrHold
		}
		scan := settlement(i, row[0], row[1], row[2], row[3])
		for range 2 {
			if err = j.Reconcile(scan); err != nil {
				return books.State{}, err
			}
		}
		before = row[2]
	}
	if i, err := j.Tick(allocationSample(7, 0)); err != nil || i.ClientID != "" {
		return books.State{}, books.ErrHold
	}
	s, err := j.Read()
	if err != nil || len(s.Transitions) != 4 || s.Transitions[3].Breach != "drawdown" || len(s.Orders) != 3 {
		return books.State{}, books.ErrHold
	}
	return s, nil
}

func lifecycleRun(j books.Journal, packet []byte) (books.LifecycleView, error) {
	e, err := shadowRun(j, allocationPlan(packet))
	if err != nil {
		return books.LifecycleView{}, err
	}
	t, _, err := j.Evaluate(e)
	if err != nil {
		return books.LifecycleView{}, err
	}
	x := books.PauseCommand{Strategy: e.Strategy, ConfigSHA256: e.ConfigSHA256, Generation: t.Generation, At: e.At}
	if _, err = j.PauseStrategy(x); err != nil {
		return books.LifecycleView{}, err
	}
	return j.Lifecycle(start.AddDate(0, 0, 7))
}
