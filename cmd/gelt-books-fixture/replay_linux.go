package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gelt/internal/books"
	"gelt/internal/brk150"
	"gelt/internal/brk150/inventory"
	"gelt/pkg/rules"
	"gelt/pkg/shadow"
)

const replayCap = 90_000_000

type lane struct {
	entry   manifestEntry
	packet  []byte
	config  *rules.Config
	journal books.Journal
	lock    os.FileInfo
	state   books.State
}

type laneReceipt struct {
	Proof                               books.Evidence
	Rights, PacketSHA256, JournalSHA256 string
	Policy                              books.Policy
	Virtual, Paper                      books.Balance
	Reserved, Committed                 int64
	Decisions                           int
	PauseCause                          string
}
type replayResult struct {
	Schema, ManifestSHA256, TapeSHA256, TapeOrigin, ExecutionModel, Tier3 string
	SyntheticContractOnly                                                 bool
	OwnerFloorBillionths, CapMicroUSD                                     int64
	Gaps                                                                  []shadow.ReplayGap
	Lifecycle                                                             books.LifecycleView
	Books                                                                 []laneReceipt
	Transitions                                                           []books.Transition
}

func (l *lane) provision(root string, index int, t shadow.ReplayTape) error {
	dir := filepath.Join(root, fmt.Sprint(index))
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	l.journal = books.Journal{Dir: dir, Account: "fixture"}
	a := approval(l.entry.ID, l.entry.Digest, l.packet, 50_000_000)
	first := t.First.Truncate(24 * time.Hour)
	end := t.Last.Truncate(24 * time.Hour).Add(24 * time.Hour)
	if l.config != nil && l.config.ExpiresAt.Before(end) {
		end = l.config.ExpiresAt
	}
	if !end.After(first) {
		first = end.Add(-24 * time.Hour)
	}
	policy := books.Policy{Version: "replay-v1", ConfigSHA256: a.ConfigSHA256, ReceiptID: a.Proof.ReceiptID, Start: first, End: end, MaxAge: min(end.Sub(first), 72*time.Hour), Capital: a.Initial, Reserve: 2 * books.Ticket, MinTrips: 1, MinReturnBP: 30, ReferenceReturnBP: 50, MaxDriftBP: 20, MaxDrawdownBP: 200, MaxSlippageBP: 50}
	plan := books.Plan{Approvals: []books.Approval{a}, Policies: map[string]books.Policy{a.Strategy: policy}, Cap: replayCap}
	for _, stamp := range t.Ends {
		day := stamp.Truncate(24 * time.Hour)
		if len(plan.Windows) > 0 && plan.Windows[len(plan.Windows)-1].Start.Equal(day) {
			continue
		}
		plan.Windows = append(plan.Windows, books.Window{Run: day.Format("20060102"), Start: day, End: day.Add(24 * time.Hour)})
	}
	if err := l.journal.Init(plan); err != nil {
		return fmt.Errorf("journal init/lock: %w", err)
	}
	return l.reopen()
}

func (l *lane) verifyLock() error {
	root, err := os.OpenRoot(l.journal.Dir)
	if err != nil {
		return fmt.Errorf("journal lock root: %w", err)
	}
	info, err := root.Lstat("paper.paper-runner.lock.lock")
	err = errors.Join(err, root.Close())
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || l.lock != nil && !os.SameFile(l.lock, info) {
		return errors.New("broken journal lock")
	}
	l.lock = info
	return nil
}
func (l *lane) reopen() error {
	if err := l.verifyLock(); err != nil {
		return err
	}
	l.journal = books.Journal{Dir: l.journal.Dir, Account: "fixture"}
	s, err := l.journal.Read()
	if err != nil {
		return fmt.Errorf("journal recovery: %w", err)
	}
	b := s.Books[l.entry.ID]
	if b == nil || b.Approval.ConfigSHA256 != l.entry.Digest || s.Conflict {
		return books.ErrHold
	}
	l.state = s
	return nil
}
func (l *lane) book() *books.Book { return l.state.Books[l.entry.ID] }

// Each lane owns a cadence-specific journal. Compute global consumption
// from recovered reservations and permanent commitments, never from cash.
func available(lanes []*lane) int64 {
	left := int64(replayCap)
	for _, l := range lanes {
		left -= l.state.Committed + l.book().Allocation.Reserved
	}
	return left
}

func (l *lane) evaluate(source string, at time.Time) error {
	b := l.book()
	_, why, err := l.journal.Evaluate(books.Evaluation{Strategy: l.entry.ID, ConfigSHA256: l.entry.Digest, At: at, Source: source, Generation: b.Allocation.Generation, Position: position(b.Paper.Qty)})
	if err != nil {
		switch why {
		case "drawdown", "slippage", "drift", "after-cost return":
			return nil
		}
		return fmt.Errorf("evaluation %s: %w", why, err)
	}
	return nil
}

// Prices are USD per BTC, lots are billionths and USD amounts millionths.
// Round receipts down, minimum sale lots and 25 bp fees up.
func replayAmounts(price *big.Rat, qty int64) (buy, minSale, proceeds int64, err error) {
	lot := new(big.Rat).Quo(big.NewRat(books.Ticket*1000, 1), price)
	whole, rem := new(big.Int).QuoRem(lot.Num(), lot.Denom(), new(big.Int))
	usd := new(big.Rat).Mul(big.NewRat(qty, 1000), price)
	gross := new(big.Int).Quo(usd.Num(), usd.Denom())
	if !whole.IsInt64() || whole.Sign() <= 0 || whole.Int64() > 1_000_000_000 || !gross.IsInt64() || gross.Int64() > 1_000_000_000 || qty > 0 && gross.Sign() == 0 {
		return 0, 0, 0, errors.New("execution outside book precision or bounds")
	}
	return whole.Int64(), whole.Int64() + int64(rem.Sign()), gross.Int64(), nil
}

func (l *lane) settle(i books.Intent, price *big.Rat) error {
	held := l.book().Paper.Qty
	buy, _, usd, err := replayAmounts(price, held)
	if err != nil {
		return err
	}
	scan := settlement(i, held, usd, 0, (usd+399)/400)
	if i.Side == "buy" {
		fee := (buy + 399) / 400
		if buy <= fee {
			return errors.New("buy below fee precision")
		}
		scan = settlement(i, buy, books.Ticket, buy-fee, 0)
		debit := scan.Activities[0]
		debit.ID = "fee-" + i.Run
		debit.Kind = "fee_btc"
		debit.Qty = fee
		debit.USD = 0
		scan.Activities = append(scan.Activities, debit)
	}
	return l.journal.Reconcile(scan)
}

// Apply the fixture pause control to this book alone when a synthetic
// execution would exceed its precision, balance or fee limits.
func (l *lane) pause(at time.Time) error {
	_, err := l.journal.PauseStrategy(books.PauseCommand{Strategy: l.entry.ID, ConfigSHA256: l.entry.Digest, Generation: l.book().Allocation.Generation, At: at})
	if err != nil {
		return err
	}
	return l.reopen()
}

func (l *lane) tick(c shadow.ReplayClose, bars []rules.Bar, left int64) error {
	at := c.End.Add(time.Minute)
	b := l.book()
	a := b.Allocation
	if b.Paused || a.Stage == books.Paused || !at.Add(time.Minute).Before(a.Policy.End) {
		return nil
	}
	if a.Stage == books.Candidate {
		for range 2 {
			if err := l.evaluate("backtest", at); err != nil {
				return err
			}
			if err := l.reopen(); err != nil {
				return err
			}
		}
		b = l.book()
		a = b.Allocation
	}
	buy, minimum, _, err := replayAmounts(c.Price, b.Paper.Qty)
	_, _, _, virtualErr := replayAmounts(c.Price, b.Virtual.Qty)
	if err != nil || virtualErr != nil || buy <= 1 || b.Virtual.Qty == 0 && b.Virtual.Cash >= books.Ticket && b.Virtual.Cash < books.Ticket+books.Ticket/400 {
		return l.pause(at)
	}
	x := books.Sample{At: at, Minimum: minimum, Before: position(b.Paper.Qty), Feed: books.Feed{Pair: books.Pair, Bars: bars}}
	run := c.End.Format("20060102")
	orders := l.state.Orders
	last := a.QualifiedAt
	if a.Paper.Trips >= a.Policy.MinTrips {
		last = a.Paper.LastClosed
	}
	if a.Stage == books.Allocated && (len(orders) == 0 || orders[len(orders)-1].Intent.Run != run) && (b.Paper.Qty > 0 || a.Reserved >= books.Ticket && !a.Paper.Incomplete && at.Sub(last) <= a.Policy.MaxAge) {
		x.Allocate = l.entry.ID
	}
	i, err := l.journal.Tick(x)
	if err != nil {
		return err
	}
	if err = l.reopen(); err != nil {
		return err
	}
	if len(l.state.Decisions) == 0 || !l.state.Last.Equal(c.End) {
		return books.ErrHold
	}
	d := l.state.Decisions[len(l.state.Decisions)-1]
	if !d.Slot.Equal(c.End) || d.Signal == "GAP" {
		return books.ErrHold
	}
	if d.VirtualSide != "" {
		buy, _, usd, err := replayAmounts(c.Price, d.VirtualQty)
		if err != nil {
			return err
		}
		qty := d.VirtualQty
		if d.VirtualSide == "buy" {
			qty = buy
			usd = books.Ticket
		}
		v := books.VirtualFill{Strategy: d.Strategy, Slot: d.Slot, Run: d.Run, Side: d.VirtualSide, Fee: (usd + 399) / 400, Execution: books.Execution{ID: fmt.Sprintf("virtual-%d", c.Index), At: at.Add(time.Second), Qty: qty, USD: usd}}
		if err = l.journal.Simulate(v); err != nil {
			return err
		}
	}
	if i.ClientID != "" {
		if err = l.settle(i, c.Price); err != nil {
			return err
		}
	}
	if d.VirtualSide != "" || i.ClientID != "" {
		if err = l.reopen(); err != nil {
			return err
		}
	}
	if d.VirtualSide == "sell" && a.Stage == books.Shadow && left >= a.Policy.Reserve {
		if err = l.evaluate(books.Virtual, l.state.Clock); err != nil {
			return err
		}
		return l.reopen()
	}
	return nil
}

func (l *lane) report(result *replayResult, t shadow.ReplayTape) error {
	at := t.Last.Add(2 * time.Minute)
	if err := l.reopen(); err != nil {
		return err
	}
	view, err := l.journal.Lifecycle(at)
	if err != nil {
		return err
	}
	result.Lifecycle.Schema = view.Schema
	result.Lifecycle.Stopped = view.Stopped
	result.Lifecycle.Rows = append(result.Lifecycle.Rows, view.Rows...)
	raw, err := json.Marshal(l.state)
	if err != nil {
		return err
	}
	b := l.book()
	r := laneReceipt{Proof: b.Approval.Proof, Policy: b.Allocation.Policy, Virtual: b.Virtual, Paper: b.Paper, Reserved: b.Allocation.Reserved, Committed: l.state.Committed, Decisions: len(l.state.Decisions), JournalSHA256: hashReplay(raw)}
	if l.config != nil {
		r.Rights = l.config.Rights
		r.PacketSHA256 = hashReplay(l.packet)
	}
	if b.Paused {
		r.PauseCause = "execution limits"
		for _, tr := range l.state.Transitions {
			if tr.Source == books.ManualPause && l.entry.Pause != nil && tr.At.Equal(t.Ends[*l.entry.Pause]) {
				r.PauseCause = "manifest"
			}
		}
	}
	result.Books = append(result.Books, r)
	result.Transitions = append(result.Transitions, l.state.Transitions...)
	return nil
}

func runManifest(root string, m replayManifest, t shadow.ReplayTape, lanes []*lane, restart int) (replayResult, error) {
	result := replayResult{Schema: m.Schema, TapeOrigin: m.Provenance, SyntheticContractOnly: true, ExecutionModel: "invented PASS gates; synthetic close reference +1s virtual / +60s paper; 25bp fees", Tier3: "LOCKED", OwnerFloorBillionths: inventory.Floor, CapMicroUSD: replayCap, Gaps: t.Gaps}
	for i, l := range lanes {
		if err := l.provision(root, i, t); err != nil {
			return result, err
		}
	}
	var hourly, daily []rules.Bar
	next := 0
	for i := 0; i < t.Count; i++ {
		if i == restart {
			// Rebuild signal history only from the immutable prefix. Balances,
			// transitions and reservations must come from disk, never re-execution.
			hourly, daily, next = nil, nil, 0
			for _, c := range t.Closes {
				if c.Index >= i {
					break
				}
				hourly = append(hourly, c.Bar)
				if c.End.Hour() == 0 {
					daily = append(daily, c.Bar)
				}
				next++
			}
			for _, l := range lanes {
				l.state = books.State{}
				if err := l.reopen(); err != nil {
					return result, err
				}
			}
		}
		var closeBar *shadow.ReplayClose
		if next < len(t.Closes) && t.Closes[next].Index == i {
			closeBar = &t.Closes[next]
			next++
			hourly = append(hourly, closeBar.Bar)
			if closeBar.End.Hour() == 0 {
				daily = append(daily, closeBar.Bar)
			}
		}
		for _, l := range lanes {
			if err := l.verifyLock(); err != nil {
				return result, err
			}
			if l.state.Stopped {
				continue
			}

			var err error
			switch {
			case m.Stop != nil && i == *m.Stop:
				err = l.journal.Stop()
			case l.entry.Pause != nil && i == *l.entry.Pause && !l.book().Paused:
				err = l.pause(t.Ends[i])
			case closeBar == nil:
				continue
			default:
				bars := l.window(*closeBar, hourly, daily)
				if bars == nil {
					continue
				}
				err = l.tick(*closeBar, bars, available(lanes))
			}
			if err != nil {
				return result, fmt.Errorf("strategy %s bar %d: %w", l.entry.ID, i, err)
			}
			if m.Stop != nil && i == *m.Stop {
				if err = l.reopen(); err != nil {
					return result, err
				}
			}
		}
	}
	for _, l := range lanes {
		if err := l.report(&result, t); err != nil {
			return result, err
		}
	}
	slices.SortStableFunc(result.Transitions, func(a, b books.Transition) int { return a.At.Compare(b.At) })
	slices.SortFunc(result.Lifecycle.Rows, func(a, b books.LifecycleRow) int { return strings.Compare(a.Strategy, b.Strategy) })
	return result, nil
}

func (l *lane) window(c shadow.ReplayClose, hourly, daily []rules.Bar) []rules.Bar {
	if l.config == nil {
		if c.End.Hour() != 0 || len(daily) <= brk150.Count {
			return nil
		}
		bars := daily[len(daily)-brk150.Count-1:]
		if !bars[0].End.Equal(c.End.AddDate(0, 0, -brk150.Count)) {
			return nil
		}
		return bars
	}
	n := l.config.Feature.Lookback + 1
	if len(hourly) < n {
		return nil
	}
	bars := hourly[len(hourly)-n:]
	if _, ok := l.config.Feature.AsOf(bars, c.End.Add(time.Minute)); !ok {
		return nil
	}
	return bars
}
