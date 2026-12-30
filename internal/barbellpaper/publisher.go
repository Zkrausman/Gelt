package barbellpaper

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"gelt/internal/money"
)

const (
	budgetFile  = "sleeve-budget.json"
	historyFile = "publications.json"
	driftFile   = "paper.jsonl"
	safetyFile  = "evidence.json"
)

type publishedBudget struct {
	SleeveBudget
	Cash   string `json:"virtual_cash,omitempty"`
	Equity string `json:"virtual_equity,omitempty"`
}

// PlanningBudget accepts the original seed or a published ledger. Feed
// only accounting inputs to the planner, which always marks positions anew.
func PlanningBudget(raw []byte) ([]byte, error) {
	var b publishedBudget
	if !canonical(raw, &b) {
		return nil, errHold
	}
	if b.Cash != "" || b.Equity != "" {
		cash, ok := cashBalance(b.Cash)
		equity, err := money.Parse(b.Equity)
		if !ok || cash.Cmp(money.Int(50)) < 0 || err != nil || equity.Cmp(cash) < 0 ||
			dollars(equity) != b.Equity || equity.Cmp(money.Int(1_000_000_000_000)) >= 0 {
			return nil, errHold
		}
	}
	return publicationJSON(b.SleeveBudget), nil
}

type Publication struct {
	At      time.Time `json:"at"`
	Orders  int       `json:"orders"`
	Fills   int       `json:"fills"`
	Breaker bool      `json:"breaker"`
	Locked  bool      `json:"tier3_locked"`
	*SleeveBalances
}

type btcSample struct {
	At        time.Time `json:"bar_utc"`
	Qty       string    `json:"qty"`
	Available string    `json:"available"`
}

type outcome struct {
	Key    string `json:"idempotency_key"`
	Status string `json:"status"`
	Qty    string `json:"filled_qty"`
}

type safetyEvidence struct {
	Locked bool        `json:"tier3_locked"`
	BTC    []btcSample `json:"btc_balance_history"`
	Orders []outcome   `json:"order_outcomes"`
}

// Each immutable entry binds both sides of a rename to the complete
// terminal observations and marks. Rebuild both projections from this log.
type publicationEntry struct {
	Cycle    string
	Account  string
	Opening  string
	Closing  string
	Summary  Publication
	BTC      btcSample
	Terminal []observation
	Rows     []fill
}

type publicationLog struct {
	Entries []publicationEntry
	Digest  string
}

func publicationJSON(v any) []byte {
	// Only validated journal structures and UTC fixture times are encoded.
	raw, _ := json.Marshal(v)
	return raw
}

func fingerprint(v any) string {
	return fmt.Sprintf("%x", sha256.Sum256(publicationJSON(v)))
}

func withinScale(text string) bool {
	_, places, _ := strings.Cut(text, ".")
	return len(places) <= 18
}

func btcBalance(s snapshot) (btcSample, error) {
	for _, p := range s.Positions {
		if !withinScale(p.Qty) || !withinScale(p.Available) {
			return btcSample{}, errHold
		}
	}
	for _, p := range s.Positions {
		if p.Symbol == "BTC/USD" {
			free, ok := positionAmount(p.Available)
			if ok && free.Cmp(owner) >= 0 {
				return btcSample{s.At, p.Qty, p.Available}, nil
			}
		}
	}
	return btcSample{}, errHold
}

func terminalLookups(ctx context.Context, c *cycle, rt script) error {
	for j := range c.Orders {
		t := &c.Orders[j]
		r, err := lookup(ctx, rt.next, t.Order.ID)
		var a observation
		if err != nil || r.Code != 200 || !canonical(r.Body, &a) {
			return errHold
		}
		if a.Status == "partial_fill" {
			a.Status = "partially_filled"
		}
		if !a.valid(t.Order) || !a.terminal() || !withinScale(a.Qty) || !withinScale(a.Price) || !withinScale(a.Fee) {
			return errHold
		}
		q, _ := decimal(a.Qty)
		switch t.AckFill {
		case "filled":
			if a.Status != "filled" {
				return errHold
			}
		case "partially_filled":
			if q.IsZero() {
				return errHold
			}
		case "":
		default:
			return errHold
		}
		if prev := t.Last; prev != nil {
			old, _ := decimal(prev.Qty)
			oldPrice, _ := decimal(prev.Price)
			oldFee, _ := decimal(prev.Fee)
			fee, _ := decimal(a.Fee)
			price, _ := decimal(a.Price)
			if prev.Broker != a.Broker || q.Cmp(old) < 0 || prev.terminal() && *prev != a ||
				q == old && (price != oldPrice || fee != oldFee) ||
				q.Cmp(old) > 0 && q.Mul(price).Cmp(old.Mul(oldPrice)) <= 0 ||
				t.Order.LimitPrice != nil && !incrementWithinLimit(t.Order, *prev, a) {
				return errHold
			}
		}
		t.Last = &a
	}
	if len(rt) != 0 {
		return errHold
	}
	return nil
}

// Allocate gross basis proportionally on sales. Reject unrepresentable
// quotients instead of silently shifting a rounding residual into P&L.
func applyTerminal(b *SleeveBudget, a observation) error {
	qty, _ := decimal(a.Qty)
	if qty.IsZero() {
		return nil
	}
	price, _ := decimal(a.Price)
	bps, _ := decimal(a.Fee)
	value := qty.Mul(price)
	rate := bps.Quo(money.Int(10000))
	fee := value.Mul(rate)
	fees, _ := cashBalance(b.FeesPaidUSD)
	b.FeesPaidUSD = dollars(fees.Add(fee))
	index := slices.IndexFunc(b.Positions, func(p SleevePosition) bool { return p.Symbol == a.Symbol })
	var units, basis money.Decimal
	if index >= 0 {
		units, _ = decimal(b.Positions[index].Qty)
		basis, _ = cashBalance(b.Positions[index].CostBasisUSD)
	}
	if a.Side == "buy" {
		units = units.Add(qty.Sub(qty.Mul(rate)))
		basis = basis.Add(value.Sub(fee))
	} else {
		if qty.Cmp(units) > 0 {
			return errHold
		}
		released := basis.Mul(qty).Quo(units)
		if strings.Contains(released.String(), "/") || !withinScale(released.String()) {
			return errHold
		}
		pnl, _ := cashBalance(b.RealizedPnLUSD)
		b.RealizedPnLUSD = dollars(pnl.Add(value).Sub(released))
		units, basis = units.Sub(qty), basis.Sub(released)
	}
	if units.IsZero() {
		b.Positions = slices.Delete(b.Positions, index, index+1)
		return nil
	}
	row := SleevePosition{a.Symbol, units.String(), dollars(basis)}
	if index < 0 {
		b.Positions = append(b.Positions, row)
	} else {
		b.Positions[index] = row
	}
	return nil
}

func calculate(c cycle, after snapshot, latch breakerLatch) (SleeveBudget, publicationEntry, error) {
	var ledger openingLedger
	var e publicationEntry
	if len(c.Receipt.Episodes) != 1 || !canonical(c.Receipt.Episodes[0], &ledger) ||
		!after.At.After(c.Before.At) || after.At.Location() != time.UTC || after.At.Before(latch.At) ||
		!c.Confirmed.IsZero() && c.Confirmed != after.At || after.PendingSource != nil || after.PendingPricing != nil ||
		c.Before.PendingSource != nil || len(c.Before.PendingBuys) != 0 {
		return SleeveBudget{}, e, errHold
	}
	b := ledger.Budget
	e.Opening, e.Account = fingerprint(b), fingerprint(after)
	if _, ok := balance(after.Equity); !ok {
		return b, e, errHold
	}
	if _, ok := cashBalance(after.Cash); !ok {
		return b, e, errHold
	}
	if _, err := btcBalance(c.Before); err != nil {
		return b, e, errHold
	}
	book, err := holdings(after.Positions)
	if err != nil {
		return b, e, errHold
	}
	e.BTC, err = btcBalance(after)
	if err != nil {
		return b, e, errHold
	}
	e.Rows, err = c.checkBalances(after)
	if err != nil {
		return b, e, errHold
	}
	for _, t := range c.Orders {
		if applyTerminal(&b, *t.Last) != nil {
			return b, e, errHold
		}
		e.Terminal = append(e.Terminal, *t.Last)
	}
	balances, err := b.balances(after, book)
	if err != nil || !(accountFixture{after, &b}).matchesOpening(c, balances) {
		return b, e, errHold
	}
	cash, ok := cashBalance(balances.VirtualCash)
	if !ok || cash.Cmp(money.Int(50)) < 0 {
		return b, e, errHold
	}
	equity, _ := money.Parse(balances.VirtualEquity)
	breaker := c.Breaker || c.Flatten || !latch.At.IsZero() || equity.Cmp(money.Int(425)) <= 0
	e.Summary = Publication{after.At, len(c.Orders), len(e.Rows), breaker, true, balances}
	e.Closing = fingerprint(b)
	c.Confirmed = time.Time{}
	c.Flatten = false
	e.Cycle = c.digest()
	return b, e, nil
}

func projections(entries []publicationEntry) ([]byte, []byte, error) {
	if len(entries) == 0 {
		return nil, nil, nil
	}
	ev := safetyEvidence{Locked: true}
	var paper []byte
	clients, brokers := map[string]bool{}, map[string]bool{}
	decisions := map[fill]bool{}
	for _, e := range entries {
		ev.BTC = append(ev.BTC, e.BTC)
		for _, a := range e.Terminal {
			if clients[a.ID] || brokers[a.Broker] {
				return nil, nil, errHold
			}
			clients[a.ID], brokers[a.Broker] = true, true
			status := a.Status
			if status == "partially_filled" {
				status = "partial_fill"
			}
			ev.Orders = append(ev.Orders, outcome{a.ID, status, a.Qty})
		}
		for _, row := range e.Rows {
			// The soak reader also indexes strategy/symbol/bar/side.
			decision := fill{Strategy: row.Strategy, Symbol: row.Symbol, Bar: row.Bar, Side: row.Side}
			if decisions[decision] {
				return nil, nil, errHold
			}
			decisions[decision] = true
			paper = append(append(paper, publicationJSON(row)...), '\n')
		}
	}
	return paper, publicationJSON(ev), nil
}

func publicationFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || info.Mode() != 0600 {
		return nil, errHold
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 || int(stat.Uid) != os.Geteuid() {
		return nil, errHold
	}
	return readLocal(root, name)
}

// PublishFills accepts a pinned local mock journal. A durable intent precedes
// the budget rename. Only the exact same inputs can finish interrupted work.
func PublishFills(ctx context.Context, root *os.Root) (Publication, error) {
	return publishFills(ctx, root, func(string) error { return nil })
}

func publishFills(ctx context.Context, root *os.Root, checkpoint func(string) error) (Publication, error) {
	return reconcilePublication(ctx, root, checkpoint, nil)
}

// A non-nil audit requests verification only. Share every settlement check
// through projection validation, then return before any journal mutation.
func reconcilePublication(ctx context.Context, root *os.Root, checkpoint func(string) error, audit *CycleAudit) (Publication, error) {
	var zero Publication
	lock, err := lockDirectory(root)
	if err != nil {
		return zero, errHold
	}
	defer func() { _ = lock.Close() }()
	c, err := loadCycle(root)
	if err != nil || len(c.Orders) == 0 {
		return zero, errHold
	}
	latch, err := loadLatch(root)
	if err != nil {
		return zero, errHold
	}
	files := map[string][]byte{}
	names := []string{cycleFile, latchFile, "crypto-buy.json", "etf-buy.json", budgetFile, historyFile, driftFile, safetyFile, "post.json", "terminal.json"}
	for _, t := range c.Orders {
		names = append(names, t.Order.ID+".json")
	}
	for _, name := range names {
		files[name], err = publicationFile(root, name)
		if err != nil {
			return zero, errHold
		}
	}
	var after snapshot
	var rt script
	var current publishedBudget
	if !canonical(files["post.json"], &after) || !canonical(files["terminal.json"], &rt) ||
		!canonical(files[budgetFile], &current) || terminalLookups(ctx, &c, rt) != nil {
		return zero, errHold
	}
	b, e, err := calculate(c, after, latch)
	if err != nil {
		return zero, errHold
	}
	var history publicationLog
	if raw := files[historyFile]; raw != nil && (!canonical(raw, &history) || !bytes.Equal(raw, publicationJSON(history)) || len(history.Entries) == 0 ||
		history.Digest != fingerprint(history.Entries)) {
		return zero, errHold
	}
	prior := history.Entries
	replay := len(prior) > 0 && prior[len(prior)-1].Cycle == e.Cycle
	if replay {
		if !bytes.Equal(publicationJSON(prior[len(prior)-1]), publicationJSON(e)) {
			return zero, errHold
		}
		prior = prior[:len(prior)-1]
	} else {
		if !c.Confirmed.IsZero() || len(prior) > 0 && (prior[len(prior)-1].Closing != e.Opening ||
			c.Before.At.Before(prior[len(prior)-1].Summary.At)) {
			return zero, errHold
		}
		history.Entries = append(history.Entries, e)
		history.Digest = fingerprint(history.Entries)
	}
	oldPaper, oldSafety, err := projections(prior)
	if err != nil {
		return zero, errHold
	}
	paper, safety, err := projections(history.Entries)
	if err != nil {
		return zero, errHold
	}
	next := publishedBudget{b, e.Summary.VirtualCash, e.Summary.VirtualEquity}
	opening := fingerprint(current.SleeveBudget) == e.Opening
	if len(prior) == 0 {
		opening = opening && current.Cash == "" && current.Equity == ""
	} else {
		prev := prior[len(prior)-1].Summary
		opening = opening && current.Cash == prev.VirtualCash && current.Equity == prev.VirtualEquity
	}
	closing := fingerprint(current) == fingerprint(next)
	canStart := opening && c.Confirmed.IsZero()
	canResume := replay && closing
	if !canStart && !canResume {
		return zero, errHold
	}
	for _, pair := range []struct {
		name      string
		old, next []byte
	}{{driftFile, oldPaper, paper}, {safetyFile, oldSafety, safety}} {
		previous := c.Confirmed.IsZero() && bytes.Equal(files[pair.name], pair.old)
		installed := canResume && bytes.Equal(files[pair.name], pair.next)
		if !previous && !installed {
			return zero, errHold
		}
	}
	raw := publicationJSON(history)
	if len(raw) > maxJournal || len(paper) > maxJournal || len(safety) > maxJournal || ctx.Err() != nil {
		return zero, errHold
	}
	if audit != nil {
		if c.Confirmed.IsZero() || !canResume || files["crypto-buy.json"] != nil || files["etf-buy.json"] != nil ||
			e.Summary.Breaker && latch.At.IsZero() {
			return zero, errHold
		}
		audit.Exposure, err = cycleExposure(c)
		if err != nil {
			return zero, errHold
		}
		audit.Paper, _, err = projections([]publicationEntry{e})
		return e.Summary, err
	}
	// Preflight every persistent size before replacing any committed state.
	c.Confirmed = after.At
	c.Flatten = e.Summary.Breaker && len(b.Positions) > 0
	if len(publicationJSON(envelope{c, c.digest()})) > maxJournal || len(publicationJSON(next)) > maxJournal {
		return zero, errHold
	}
	if !replay && replace(root, historyFile, raw) != nil {
		return zero, errHold
	}
	if e.Summary.Breaker && latch.At.IsZero() {
		equity, _ := money.Parse(e.Summary.VirtualEquity)
		latch = breakerLatch{latchSchema, after.At, "account_equity", equity.Fixed(2), c.Receipt.AsOf, c.Receipt.State}
		if c.Receipt.State == "breaker_halted" {
			latch.Reason = "receipt_halted"
		}
		data, err := latch.encode()
		if err != nil || !latch.valid() || replace(root, latchFile, data) != nil {
			return zero, errHold
		}
	}
	if !closing && writeBudget(root, publicationJSON(next), checkpoint) != nil {
		return zero, errHold
	}
	if checkpoint("after-budget") != nil {
		return zero, errHold
	}
	if !bytes.Equal(files[driftFile], paper) && replace(root, driftFile, paper) != nil {
		return zero, errHold
	}
	if checkpoint("after-paper") != nil {
		return zero, errHold
	}
	if !bytes.Equal(files[safetyFile], safety) && replace(root, safetyFile, safety) != nil {
		return zero, errHold
	}
	// Confirm only readable, durable projections. Keep holds if a storage
	// failure or restrictive umask made any replacement unusable.
	for name, want := range map[string][]byte{historyFile: raw, driftFile: paper, safetyFile: safety} {
		got, err := publicationFile(root, name)
		if err != nil || !bytes.Equal(got, want) {
			return zero, errHold
		}
	}
	data, err := publicationFile(root, budgetFile)
	var installed publishedBudget
	if err != nil || !canonical(data, &installed) || fingerprint(installed) != fingerprint(next) || c.save(root) != nil {
		return zero, errHold
	}
	saved, err := loadCycle(root)
	if err != nil || saved.digest() != c.digest() || checkpoint("before-release") != nil || saved.release(root) != nil {
		return zero, errHold
	}
	return e.Summary, nil
}

func writeBudget(root *os.Root, data []byte, checkpoint func(string) error) error {
	tmp := ".budget-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return errHold
	}
	defer func() { _ = root.Remove(tmp) }()
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil || checkpoint("before-rename") != nil ||
		root.Rename(tmp, budgetFile) != nil {
		return errHold
	}
	return syncDir(root)
}
