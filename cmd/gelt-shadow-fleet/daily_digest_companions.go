package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

const (
	cappedLifecycleName = "barbell.cappedcore.lifecycle.json"
	forwardLedgerName   = "options.ledger.json"
)

// Missing individual receipts are explicit. Omit the entire extension when
// none were published so previous JSON and Markdown remain byte-identical.
type digestCompanions struct {
	V1        [2]companionBook  `json:"volcap-lowvol"`
	Capped    [2]companionBook  `json:"lowvol-capped-core"`
	Lifecycle string            `json:"capped_core_lifecycle"`
	Ledger    ledgerSummary     `json:"options_ledger"`
	ER20      *[2]companionBook `json:"er20-capped-core,omitempty"`
}

type companionBook struct {
	Mode   string `json:"mode"`
	Status string `json:"status"`
	*CompanionMark
	Lifecycle string `json:"lifecycle"`
}

type CompanionMark struct {
	AsOf         time.Time         `json:"as_of"`
	State        string            `json:"state"`
	Equity       money.WireDecimal `json:"equity"`
	MaxDDPct     money.WireDecimal `json:"max_dd_pct"`
	BreakerTrips int               `json:"breaker_trips"`
	ETFHeld      string            `json:"etf_held"`
	CryptoHeld   string            `json:"crypto_held"`
}

type ledgerSummary struct {
	Status string `json:"status"`
	*LedgerTotals
}

type LedgerTotals struct {
	Reconciliation string         `json:"reconciliation_status"`
	Open           int            `json:"open"`
	Closed         int            `json:"closed"`
	Flattened      int            `json:"flattened_dte2"`
	Holds          int            `json:"unresolved_quote_holds"`
	Drag           money.Decimal  `json:"crossing_drag_usd"`
	DragBPS        money.Decimal  `json:"crossing_drag_bps"`
	Realized       money.Decimal  `json:"realized_usd"`
	Unrealized     *money.Decimal `json:"unrealized_usd"`
	Unlock         string         `json:"options_live_unlock_usd"`
	LiveAllocated  string         `json:"live_allocated"`
}

// Re-pin the original private root after the explicit v1 lifecycle flag has
// been evaluated. Never read a second copy of a v1 forward for the comparison.
func (d *morningDigest) loadCompanions(path string, now time.Time) error {
	root, err := digestRoot(path, path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(info, d.rootInfo) {
		return errOperator
	}
	c := digestCompanions{Lifecycle: "absent", Ledger: ledgerSummary{Status: "absent"}}
	for i, v := range d.Barbell {
		row := companionBook{Mode: v.Mode, Status: v.Status, Lifecycle: "UNAVAILABLE"}
		if v.receiptSHA != "" {
			trips := 0
			if v.Breaker == "TRIPPED" {
				trips = 1
			}
			row.CompanionMark = &CompanionMark{v.AsOf, v.State, v.Equity, v.MaxDDPct, trips, v.etfHeld, v.cryptoHeld}
			if len(d.Lifecycle.Books) == 2 {
				row.Lifecycle = d.Lifecycle.Books[i].Action
			}
		}
		c.V1[i] = row
	}
	if err := c.loadForwardBooks(root, now, d.Route); err != nil {
		return err
	}
	var ledger options.ForwardLedger
	found, err := companionReceipt(root, "options-audit", forwardLedgerName, forwardLimit, &ledger)
	if err != nil {
		return err
	}
	if found {
		if !validDigestLedger(ledger, now) {
			return errOperator
		}
		c.Ledger = ledgerSummary{ledger.Status, &LedgerTotals{
			ledger.Reconciliation, ledger.Open, ledger.Closed, ledger.FlattenedAtDTE2, ledger.Unresolved,
			ledger.Drag, ledger.DragBPS, ledger.Realized, ledger.Unrealized, ledger.OptionsLiveUnlockUSD, ledger.LiveAllocated,
		}}
	}
	if found || c.ER20 != nil || c.Lifecycle != "absent" || c.Capped[0].CompanionMark != nil || c.Capped[1].CompanionMark != nil {
		d.Companions = &c
	}
	return nil
}

// Scheduled publications take precedence. As with digestBarbells, direct
// exports are considered only when their scheduled directory does not exist.
func (c *digestCompanions) loadForwardBooks(root *os.Root, now time.Time, route string) error {
	dir, err := digestChild(root, "barbell-forward", true)
	switch {
	case errors.Is(err, os.ErrNotExist):
		dir = root
	case err != nil:
		return errOperator
	default:
		defer func() { _ = dir.Close() }()
	}
	var er20 [2]companionBook
	if _, err := loadCompanionPair(dir, now, er20Selector, &er20); err != nil {
		return err
	}
	if er20[0].CompanionMark != nil || er20[1].CompanionMark != nil {
		c.ER20 = &er20
	}
	books, err := loadCompanionPair(dir, now, cappedCoreSelector, &c.Capped)
	if err != nil {
		return err
	}
	check := morningDigest{Route: route, Barbell: books}
	var audit barbellAudit
	found, err := companionReceipt(root, "barbell-lifecycle", cappedLifecycleName, benchMaxBytes, &audit)
	if err != nil || !found {
		return err
	}
	// The lifecycle wire has no strategy field. Bind each action to the
	// exact capped-core receipt hash, never the v1 file or an absent book.
	if !check.validLifecycle(audit, now) {
		return errOperator
	}
	c.Lifecycle = "unbound"
	for i, book := range audit.Books {
		if c.Capped[i].CompanionMark != nil {
			c.Capped[i].Lifecycle = book.Action
			c.Lifecycle = audit.Qualification
		}
	}
	return nil
}

func loadCompanionPair(dir *os.Root, now time.Time, selector string, rows *[2]companionBook) ([2]barbellClock, error) {
	var clocks [2]barbellClock
	for i := range rows {
		book := selectForwardBook(selector, i == 1)
		rows[i] = companionBook{Mode: book.mode, Status: "absent", Lifecycle: "absent"}
		clocks[i].Mode = book.mode
		before, err := dir.Lstat(book.name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return clocks, errOperator
		}
		r, raw, err := readBarbellForward(dir, book.name)
		if err != nil || !auditUnchanged(dir, book.name, before) || r.AsOf.After(now) {
			return clocks, errOperator
		}
		rows[i].Status = r.Status
		rows[i].CompanionMark = &CompanionMark{r.AsOf, r.State, r.Equity, r.MaxDDPct, r.BreakerTrips, r.ETFHeld, r.CryptoHeld}
		clocks[i] = barbellClock{Mode: r.Mode, AsOf: r.AsOf, State: r.State, first: r.CryptoFirstDate,
			receiptSHA: fmt.Sprintf("%x", sha256.Sum256(raw)), etfSHA: r.ETFSHA, cryptoSHA: r.CryptoSHA}
		if r.BreakerTrips == 1 {
			clocks[i].Breaker = "TRIPPED"
		}
	}
	return clocks, nil
}

// Both producers write canonical compact JSON plus LF. An exact round trip
// rejects duplicate, missing, aliased and unknown keys, including safety fields.
func companionReceipt(root *os.Root, subdir, name string, limit int64, dst any) (bool, error) {
	dir, err := digestChild(root, subdir, true)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if name != cappedLifecycleName {
			return false, nil
		}
		dir = root
	case err != nil:
		return false, errOperator
	default:
		defer func() { _ = dir.Close() }()
	}
	before, err := dir.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, errOperator
	}
	raw, err := readPrivate(dir, name, limit)
	if err != nil || !auditUnchanged(dir, name, before) || json.Unmarshal(raw, dst) != nil {
		return false, errOperator
	}
	wire, err := json.Marshal(dst)
	if err != nil || !bytes.Equal(raw, append(wire, '\n')) {
		return false, errOperator
	}
	return true, nil
}

// Check the ledger's own receipts and accounting identities. This is not a
// replay of the source quotes, and a latched hold must never become a zero mark.
func validDigestLedger(l options.ForwardLedger, now time.Time) bool {
	if !l.Tier3Locked || l.Route != "ROUTE_SHADOW_ONLY" || l.Status != "NOT_QUALIFIED" ||
		l.OptionsLiveUnlockUSD != "2500.00" || l.LiveAllocated != "0.00" || l.Feed != "indicative" ||
		l.CloseDTE < 2 || l.CloseDTE >= 45 || l.InitialCash.Sign() <= 0 || l.Fee.Sign() < 0 ||
		len(l.Sessions) < 2 || len(l.Sessions) > 256 || l.EntryDebit.Sign() <= 0 {
		return false
	}
	roots := map[string]bool{"SPY": true, "QQQ": true, "IBIT": true}
	for _, root := range l.Skipped {
		if !roots[root] {
			return false
		}
		delete(roots, root)
	}
	active := map[string]options.ForwardEvent{}
	basis := map[string]money.Decimal{}
	var debit, drag, realized, unrealized money.Decimal
	closed, flat, holds := 0, 0, 0
	fee := l.Fee.Mul(money.Int(2))
	tape := sha256.New()
	records := make([]options.Snapshot, len(l.Sessions))
	for i, day := range l.Sessions {
		if day.At.Location() != time.UTC || day.At.After(now) || !snapshotName.MatchString(day.SHA256+".json") ||
			day.Events == nil || len(day.Events) > 3 || i != 0 && len(day.Events) != len(active) {
			return false
		}
		records[i].At = day.At
		if _, err := fmt.Fprintf(tape, "%s.json=%s\n", day.SHA256, day.At.Format(time.RFC3339Nano)); err != nil {
			return false
		}
		next := map[string]options.ForwardEvent{}
		for _, e := range day.Events {
			previous, open := active[e.Root]
			if i == 0 {
				if !roots[e.Root] || e.Action != "OPEN" || e.DTE < 14 || e.DTE > 45 {
					return false
				}
				delete(roots, e.Root)
			} else if !open || previous.Long != e.Long || previous.Short != e.Short || e.Action == "OPEN" {
				return false
			}
			delete(active, e.Root)
			if !validLedgerEvent(e, day.At, l.CloseDTE) {
				return false
			}
			if e.Action == "UNRESOLVED_HOLD" {
				if e.Realized != previous.Realized {
					return false
				}
				holds++
				continue
			}
			value := e.LongPrice.Sub(*e.ShortPrice).Mul(money.Int(100))
			drag = drag.Add(e.Drag)
			switch e.Action {
			case "OPEN":
				if value.Sign() <= 0 || e.Realized != money.Int(0).Sub(fee) {
					return false
				}
				basis[e.Root] = value
				debit = debit.Add(value)
				realized = realized.Add(e.Realized)
			case "MARK":
				if !e.Drag.IsZero() || e.Realized != previous.Realized || *e.Unrealized != value.Sub(basis[e.Root]) {
					return false
				}
			case "CLOSE":
				if !e.Unrealized.IsZero() || e.Realized != previous.Realized.Add(value).Sub(basis[e.Root]).Sub(fee) {
					return false
				}
				realized = realized.Add(e.Realized.Sub(previous.Realized))
				delete(basis, e.Root)
				closed++
				if e.DTE == 2 {
					flat++
				}
				continue
			default:
				return false
			}
			next[e.Root] = e
		}
		active = next
	}
	var outstanding money.Decimal
	for _, amount := range basis {
		outstanding = outstanding.Add(amount)
	}
	for _, last := range active {
		unrealized = unrealized.Add(*last.Unrealized)
	}
	reserve := fee.Mul(money.Int(int64(len(basis))))
	fees := fee.Mul(money.Int(int64(len(basis) + 2*closed)))
	funded := debit.Add(fees).Add(reserve)
	if !options.ConsecutiveSnapshotSessions(records) || l.InputSHA256 != fmt.Sprintf("%x", tape.Sum(nil)) ||
		l.Open != len(basis) || l.Closed != closed || l.FlattenedAtDTE2 != flat || l.Unresolved != holds ||
		l.EntryDebit != debit || l.Drag != drag || l.DragBPS != drag.Mul(money.Int(10000)).Quo(debit) ||
		l.Fees != fees || l.ExitReserve != reserve || l.OpenRisk != outstanding.Add(reserve).Add(reserve) ||
		funded.Cmp(money.Int(250)) > 0 || funded.Cmp(l.InitialCash) > 0 || l.Cash.Cmp(reserve) < 0 ||
		l.Realized != realized || l.Cash.Add(outstanding) != l.InitialCash.Add(realized) {
		return false
	}
	if holds > 0 {
		return l.Reconciliation == "UNRESOLVED_HOLD" && l.Unrealized == nil && l.Equity == nil
	}
	return l.Reconciliation == "RECONCILED" && l.Unrealized != nil && *l.Unrealized == unrealized &&
		l.Equity != nil && *l.Equity == l.InitialCash.Add(realized).Add(unrealized)
}

func validLedgerEvent(e options.ForwardEvent, at time.Time, closeDTE int) bool {
	long, le := options.ParseOCC(e.Long)
	short, se := options.ParseOCC(e.Short)
	if le != nil || se != nil || long.Root != e.Root || short.Root != e.Root || long.Expiry != short.Expiry ||
		long.Right != short.Right || long.Strike == short.Strike || (long.Right == "C") != (long.Strike.Cmp(short.Strike) < 0) ||
		e.DTE < closeDTE || e.DTE > 45 || !at.Truncate(24*time.Hour).AddDate(0, 0, e.DTE).Equal(long.Expiry) || e.Drag.Sign() < 0 {
		return false
	}
	if e.Action == "UNRESOLVED_HOLD" {
		return e.Reason != "" && e.Unrealized == nil && e.LongPrice == nil && e.ShortPrice == nil && e.Drag.IsZero()
	}
	return e.Reason == "" && e.LongPrice != nil && e.ShortPrice != nil && e.LongPrice.Sign() > 0 && e.ShortPrice.Sign() > 0 && e.Unrealized != nil
}

func (c digestCompanions) markdown(b *strings.Builder) {
	fmt.Fprintf(b, "\n## Forward comparison · capped-core lifecycle %s\n\n", c.Lifecycle)
	b.WriteString("| Strategy | Mode | As of (UTC) | State | Equity | Max DD | Trips | ETF | Crypto | Lifecycle |\n")
	b.WriteString("|---|---|---|---|---:|---:|---:|---|---|---|\n")
	for i := range c.V1 {
		c.V1[i].markdown(b, "v1 volcap-lowvol")
		c.Capped[i].markdown(b, cappedCoreSelector)
		if c.ER20 != nil {
			c.ER20[i].markdown(b, er20Selector)
		}
	}
	l := c.Ledger
	fmt.Fprintf(b, "\n- Options ledger — %s", l.Status)
	if l.LedgerTotals != nil {
		mark := "UNAVAILABLE"
		if l.Unrealized != nil {
			mark = "$" + l.Unrealized.Fixed(2)
		}
		fmt.Fprintf(b, " · %s · open %d · closed %d · %d flattened at DTE 2 · holds %d", l.Reconciliation, l.Open, l.Closed, l.Flattened, l.Holds)
		fmt.Fprintf(b, " · natural spread drag $%s (%s bps) · realized $%s · unrealized %s · live locked at $2,500.00 · allocated $%s",
			l.Drag.Fixed(2), l.DragBPS.Fixed(2), l.Realized.Fixed(2), mark, l.LiveAllocated)
	}
	b.WriteByte('\n')
}

func (r companionBook) markdown(b *strings.Builder, strategy string) {
	if r.CompanionMark == nil {
		fmt.Fprintf(b, "| %s | %s | — | %s | — | — | — | — | — | %s |\n", strategy, r.Mode, r.Status, r.Lifecycle)
		return
	}
	fmt.Fprintf(b, "| %s | %s | %s | %s | $%s | %s%% | %d | %s | %s | %s |\n",
		strategy, r.Mode, r.AsOf.Format(time.DateOnly), r.State, r.Equity, r.MaxDDPct, r.BreakerTrips, r.ETFHeld, r.CryptoHeld, r.Lifecycle)
}
