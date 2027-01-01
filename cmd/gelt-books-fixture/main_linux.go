// Command gelt-books-fixture exercises a disposable synthetic account.
// There is no credential, endpoint, broker or service binding.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"gelt/internal/books"
	"gelt/internal/brk150/inventory"
	"gelt/internal/buildinfo"
	_ "gelt/pkg/notify"    // Bind the default alert dispatcher.
	_ "gelt/pkg/robinhood" // Bind read-only market data.
	"gelt/pkg/rules"
)

const momentum = "btc.momentum"
const pin = "fe21189fff5651c26bcf3e87c3a6b173f53bfdfe3309cbead0f1f2b7fb5f2147"

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func approval(key, sha string, packet []byte, capital int64) books.Approval {
	return books.Approval{Strategy: key, Name: "Same display name", ConfigSHA256: sha, Packet: packet, Initial: capital, Paper: true,
		Proof: books.Evidence{Strategy: key, ConfigSHA256: sha, ReceiptID: "invented-" + key, Status: "PASS", Synthetic: true}}
}

func position(q int64) inventory.Position {
	return inventory.Position{Account: "fixture", Total: inventory.Floor + q, Available: inventory.Floor + q, OpenOrdersChecked: true}
}

func sample(day int, key string, managed int64) books.Sample {
	slot := start.AddDate(0, 0, day)
	s := books.Sample{At: slot.Add(time.Minute), Allocate: key, Before: position(managed), Minimum: 1, Feed: books.Feed{Pair: books.Pair}}
	for h := -150 * 24; h <= 0; h++ {
		end := slot.Add(time.Duration(h) * time.Hour)
		price := 50000.
		switch int64(end.Sub(start)) {
		case 0:
			price = 53000
		case int64(24 * time.Hour):
			price = 56000
		case int64(48 * time.Hour):
			price = 51000
		case int64(72 * time.Hour):
			price = 49000
		}
		s.Feed.Bars = append(s.Feed.Bars, rules.Bar{End: end, KnownAt: end, Close: price})
	}
	return s
}

func run(j books.Journal, packet []byte) (books.State, error) {
	p := books.Plan{Cap: 2 * books.Ticket, Approvals: []books.Approval{approval(books.Fixed, books.FixedDigest, nil, 100_000_000), approval(momentum, pin, packet, 50_000_000)}}
	for d := range 4 {
		p.Windows = append(p.Windows, books.Window{Run: fmt.Sprintf("day%d", d), Start: start.AddDate(0, 0, d), End: start.AddDate(0, 0, d+1)})
	}
	if err := j.Init(p); err != nil {
		return books.State{}, err
	}
	var stream []books.Activity
	var managed int64
	for day, key := range []string{books.Fixed, momentum, momentum, books.Fixed} {
		x := sample(day, key, managed)
		i, err := j.Tick(x)
		if err != nil || i.ClientID == "" {
			return books.State{}, books.ErrHold
		}
		if day == 0 || day == 2 {
			for index, strategy := range []string{books.Fixed, momentum} {
				fill := books.VirtualFill{Strategy: strategy, Run: i.Run, Slot: i.DecisionSlot, Side: i.Side, Fee: 1000,
					Execution: books.Execution{ID: fmt.Sprintf("virtual%d-%d", day, index), At: x.At.Add(time.Second), Qty: 180000 + int64(index)*1000, USD: books.Ticket - int64(day)*(400000+int64(index)*10000)}}
				if err = j.Simulate(fill); err != nil {
					return books.State{}, err
				}
			}
		}
		// Simulate lost acknowledgement and look up only the original ID.
		client, err := j.Lookup()
		if err != nil || client != i.ClientID {
			return books.State{}, books.ErrHold
		}
		qty := []int64{188679, 178571, 178125, 188207}[day]
		usd := []int64{books.Ticket, books.Ticket, 9084375, 9222143}[day]
		t := books.Terminal{Intent: i, OrderID: "order-" + i.Run, Status: "filled", Executed: qty, USD: usd}
		a := books.Activity{Execution: books.Execution{ID: "execution-" + i.Run, At: x.At.Add(time.Second), Qty: qty, USD: usd}, Kind: "fill", Account: j.Account, OrderID: t.OrderID, ClientID: client, Pair: books.Pair, Side: i.Side}
		stream = append(stream, a)
		if day < 2 {
			a.Kind = "fee_btc"
			a.ID = "fee-" + i.Run
			a.USD = 0
			a.Qty = []int64{472, 446}[day]
			stream = append(stream, a)
			managed += qty - a.Qty
		} else {
			managed -= qty
		}
		scan := books.Scan{Complete: true, Terminal: t, Activities: stream, After: position(managed)}
		if err = j.Reconcile(scan); err != nil {
			return books.State{}, err
		}
	}
	return j.Read()
}

func main() {
	if buildinfo.PrintVersion("gelt-books-fixture") {
		return
	}
	if len(os.Args) > 1 && os.Args[1] == auditChainFlag {
		if err := auditChainCLI(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-op" {
		if err := vintageCausalityCLI(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == compositeVintageFlag {
		if err := compositeVintageCLI(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == vintageFlag {
		if err := vintageCLI(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] != "--smoke" && os.Args[1] != "--lifecycle" && os.Args[1] != "--allocation" {
		if err := manifestCLI(os.Args[1:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	packet, err := os.ReadFile("pkg/rules/testdata/btc-native.json")
	allocate := len(os.Args) == 2 && os.Args[1] == "--allocation"
	lifecycle := len(os.Args) == 2 && os.Args[1] == "--lifecycle"
	if err == nil && len(os.Args) == 2 && os.Args[1] == "--smoke" {
		if err := smoke(packet, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err != nil || len(os.Args) != 1 && !allocate && !lifecycle {
		fmt.Fprintln(os.Stderr, "run gelt-books-fixture from checkout root [--allocation|--lifecycle|--smoke]")
		os.Exit(2)
	}
	dir, err := os.MkdirTemp("", "synthetic-books-*")
	if err != nil {
		os.Exit(1)
	}
	j := books.Journal{Dir: dir, Account: "fixture"}
	if lifecycle {
		view, runErr := lifecycleRun(j, packet)
		if os.RemoveAll(dir) != nil || runErr != nil || json.NewEncoder(os.Stdout).Encode(view) != nil {
			fmt.Fprintln(os.Stderr, "lifecycle fixture held")
			os.Exit(1)
		}
		return
	}
	if allocate {
		s, runErr := allocationRun(j, packet)
		if os.RemoveAll(dir) != nil || runErr != nil || json.NewEncoder(os.Stdout).Encode(struct {
			Synthetic   bool
			Committed   int64
			Transitions []books.Transition
		}{true, s.Committed, s.Transitions}) != nil {
			fmt.Fprintln(os.Stderr, "allocation fixture held")
			os.Exit(1)
		}
		return
	}
	s, err := run(j, packet)
	if os.RemoveAll(dir) != nil || err != nil || len(s.Settled) != 4 || len(s.Orders) != 4 {
		fmt.Fprintln(os.Stderr, "synthetic fixture held")
		os.Exit(1)
	}
	if json.NewEncoder(os.Stdout).Encode(struct {
		Synthetic bool
		Committed int64
		Settled   []books.Exit
	}{true, s.Committed, s.Settled}) != nil {
		os.Exit(1)
	}
}
