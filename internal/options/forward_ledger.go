package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// ForwardLedger is a single entry cohort. A truncated tape never implies a
// sale. A missing valuation leaves both the stake and exit reserve encumbered.
type ForwardLedger struct {
	Status               string         `json:"status"`
	Route                string         `json:"route"`
	Tier3Locked          bool           `json:"tier3_locked"`
	OptionsLiveUnlockUSD string         `json:"options_live_unlock_usd"`
	LiveAllocated        string         `json:"live_allocated"`
	Feed                 string         `json:"feed"`
	Reconciliation       string         `json:"reconciliation_status"`
	CloseDTE             int            `json:"close_dte"`
	Fee                  money.Decimal  `json:"fee_per_leg_contract"`
	InitialCash          money.Decimal  `json:"initial_cash_usd"`
	Cash                 money.Decimal  `json:"cash_usd"`
	OpenRisk             money.Decimal  `json:"open_risk_usd"`
	ExitReserve          money.Decimal  `json:"exit_reserve_usd"`
	Fees                 money.Decimal  `json:"fees_usd"`
	Realized             money.Decimal  `json:"realized_usd"`
	Unrealized           *money.Decimal `json:"unrealized_usd"`
	Equity               *money.Decimal `json:"equity_usd"`
	EntryDebit           money.Decimal  `json:"entry_debit_usd"`
	Drag                 money.Decimal  `json:"crossing_drag_usd"`
	DragBPS              money.Decimal  `json:"crossing_drag_bps"`
	Open                 int            `json:"open_count"`
	Closed               int            `json:"closed_count"`
	FlattenedAtDTE2      int            `json:"flattened_at_dte_2_count"`
	Unresolved           int            `json:"unresolved_quote_holds"`
	Skipped              []string       `json:"skipped_roots,omitempty"`
	InputSHA256          string         `json:"input_sha256"`
	Sessions             []ForwardDay   `json:"sessions"`
}

type ForwardDay struct {
	At     time.Time      `json:"at"`
	SHA256 string         `json:"snapshot_sha256"`
	Events []ForwardEvent `json:"events"`
}

// Prices are per share. MARK is a liquidation valuation, never a fill.
// An unresolved event deliberately has no prices and no unrealized P&L.
type ForwardEvent struct {
	Root       string         `json:"root"`
	Long       string         `json:"long"`
	Short      string         `json:"short"`
	DTE        int            `json:"dte"`
	Action     string         `json:"action"`
	Reason     string         `json:"reason,omitempty"`
	LongPrice  *money.Decimal `json:"long_price"`
	ShortPrice *money.Decimal `json:"short_price"`
	Realized   money.Decimal  `json:"realized_usd"`
	Unrealized *money.Decimal `json:"unrealized_usd"`
	Drag       money.Decimal  `json:"crossing_drag_usd"`
}

type forwardSpread struct {
	*portfolioSpread
	expiry, deadline time.Time
	hold             string
}

// ReplayForwardLedger uses only the supplied observation clocks. Entries are
// fixed on day one, in lexical root order, without looking at future liquidity.
func ReplayForwardLedger(records []Snapshot, spots map[string]money.Decimal, cash, fee money.Decimal, closeDTE int) (ForwardLedger, error) {
	if len(records) < 2 || len(records) > 256 || !ConsecutiveSnapshotSessions(records) ||
		len(spots) == 0 || len(spots) > 3 || closeDTE < 2 || closeDTE >= 45 ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 {
		return ForwardLedger{}, errFixture
	}
	var roots []string
	for root, spot := range spots {
		if (root != "SPY" && root != "QQQ" && root != "IBIT") || !spot.Valid() || spot.Sign() <= 0 {
			return ForwardLedger{}, errFixture
		}
		roots = append(roots, root)
	}
	slices.Sort(roots)
	left := money.Int(250)
	if cash.Cmp(left) < 0 {
		left = cash
	}
	fourFees := fee.Mul(money.Int(4))
	if !fourFees.Valid() || fourFees.Cmp(left) >= 0 {
		return ForwardLedger{}, errFixture
	}
	r := ForwardLedger{Status: "NOT_QUALIFIED", Route: "ROUTE_SHADOW_ONLY", Tier3Locked: true,
		OptionsLiveUnlockUSD: "2500.00", LiveAllocated: "0.00", Feed: "indicative",
		Reconciliation: "RECONCILED", CloseDTE: closeDTE, Fee: fee, InitialCash: cash, Cash: cash}
	var spreads []*forwardSpread
	hash := sha256.New()
	remaining := 128 << 20
	for i, s := range records {
		remaining -= len(s.Data)
		if remaining < 0 {
			return ForwardLedger{}, errFixture
		}
		legs, bad, err := forwardChain(s, spreads)
		if err != nil {
			return ForwardLedger{}, err
		}
		if i == 0 {
			eligible, deadlines, err := forwardDeadlines(legs, s.At, closeDTE)
			if err != nil {
				return ForwardLedger{}, err
			}
			for _, root := range roots {
				tape := Tape{Cash: left, Spot: spots[root], Fee: fee, Contracts: 1, CloseDTE: closeDTE}
				p := rollingEntry(tape, eligible, root, fourFees, s.At)
				if p == nil {
					r.Skipped = append(r.Skipped, root)
					continue
				}
				long, _ := ParseOCC(p.position.Book.Long) // authenticated above
				spreads = append(spreads, &forwardSpread{portfolioSpread: p, expiry: long.Expiry, deadline: deadlines[long.Expiry]})
				left = left.Sub(p.position.Allocated)
				r.Cash = r.Cash.Sub(p.position.Allocated)
				r.EntryDebit = r.EntryDebit.Add(p.position.Book.Debit)
			}
			if len(spreads) == 0 {
				return ForwardLedger{}, errFixture
			}
		}
		day := ForwardDay{At: s.At, SHA256: strings.TrimSuffix(s.Name, ".json"), Events: []ForwardEvent{}}
		fmt.Fprintf(hash, "%s=%s\n", s.Name, s.At.Format(time.RFC3339Nano))
		for _, p := range spreads {
			if p.position.Book.Remaining == 0 || p.hold != "" {
				continue
			}
			event := p.event(legs, bad, s.At, i == 0)
			day.Events = append(day.Events, event)
			r.Drag = r.Drag.Add(event.Drag)
			if event.Action == "CLOSE" && event.DTE == 2 {
				r.FlattenedAtDTE2++
			}
		}
		r.Sessions = append(r.Sessions, day)
	}
	r.InputSHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	r.DragBPS = r.Drag.Mul(money.Int(10000)).Quo(r.EntryDebit)
	if !r.reconcile(spreads) {
		return ForwardLedger{}, errFixture
	}
	return r, nil
}

// Move the deadline back across weekends and exchange holidays. Exclude
// entire expiry groups if there is no safe future session to sell on.
func forwardDeadlines(legs []leg, at time.Time, closeDTE int) ([]leg, map[time.Time]time.Time, error) {
	sessions, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil {
		return nil, nil, errFixture
	}
	deadlines := make(map[time.Time]time.Time)
	eligible := legs[:0]
	for _, l := range legs {
		target := l.Expiry.AddDate(0, 0, -closeDTE)
		if target.After(sessions[len(sessions)-1].Truncate(24 * time.Hour)) {
			continue
		}
		if _, ok := deadlines[l.Expiry]; !ok {
			i, _ := slices.BinarySearchFunc(sessions, target.AddDate(0, 0, 1), time.Time.Compare)
			if i == 0 {
				continue
			}
			deadlines[l.Expiry] = sessions[i-1].Truncate(24 * time.Hour)
		}
		if deadlines[l.Expiry].After(at) {
			eligible = append(eligible, l)
		}
	}
	return eligible, deadlines, nil
}

func (p *forwardSpread) event(legs []leg, bad map[string]string, at time.Time, entry bool) ForwardEvent {
	b := &p.position.Book
	e := ForwardEvent{Root: p.position.Root, Long: b.Long, Short: b.Short, Realized: b.Realized,
		DTE: int(p.expiry.Sub(at.Truncate(24*time.Hour)) / (24 * time.Hour))}
	if !entry {
		if reason := bad[b.Long]; reason != "" {
			p.hold = "long_" + reason
		} else if reason := bad[b.Short]; reason != "" {
			p.hold = "short_" + reason
		} else if p.observe(legs, at, !at.Before(p.deadline)) != nil {
			p.hold = "invalid_vertical"
		}
		if p.hold != "" {
			e.Action, e.Reason = "UNRESOLVED_HOLD", p.hold
			return e
		}
	}
	frame := p.tape.Frames[len(p.tape.Frames)-1]
	long, short := frame.Long, *frame.Short
	unrealized := b.Unrealized
	e.Realized, e.Unrealized = b.Realized, &unrealized
	e.LongPrice, e.ShortPrice = &long.Bid, &short.Ask
	switch {
	case entry:
		e.Action, e.LongPrice, e.ShortPrice = "OPEN", &long.Ask, &short.Bid
	case b.Remaining == 0:
		e.Action = "CLOSE"
	default:
		e.Action = "MARK"
		return e
	}
	// Half each quoted width times 100 shares. Diagnostic only.
	e.Drag = long.Ask.Sub(long.Bid).Add(short.Ask.Sub(short.Bid)).Mul(money.Int(50))
	return e
}

func (r *ForwardLedger) reconcile(spreads []*forwardSpread) bool {
	var basis, unrealized money.Decimal
	for _, p := range spreads {
		b := p.position.Book
		r.Cash = r.Cash.Add(b.Cash)
		r.Fees = r.Fees.Add(b.Fees)
		r.Realized = r.Realized.Add(b.Realized)
		basis = basis.Add(b.Basis)
		if b.Remaining == 0 {
			r.Closed++
			continue
		}
		r.Open++
		r.OpenRisk = r.OpenRisk.Add(p.position.Allocated)
		r.ExitReserve = r.ExitReserve.Add(r.Fee.Mul(money.Int(2)))
		if p.hold != "" {
			r.Unresolved++
			r.Reconciliation = "UNRESOLVED_HOLD"
		} else {
			unrealized = unrealized.Add(b.Unrealized)
		}
	}
	if r.Unresolved == 0 {
		equity := r.InitialCash.Add(r.Realized).Add(unrealized)
		r.Equity, r.Unrealized = &equity, &unrealized
		if !equity.Valid() || !unrealized.Valid() {
			return false
		}
	}
	return r.Cash.Valid() && r.Cash.Cmp(r.ExitReserve) >= 0 && r.DragBPS.Valid() &&
		r.Cash.Add(basis) == r.InitialCash.Add(r.Realized)
}

// Entry uses the strict collector decoder. Subsequent records can contain
// zero or one row if held quotes disappear. Only a held market may be
// unavailable. Never turn a schema or provenance error into a market hold.
func forwardChain(s Snapshot, spreads []*forwardSpread) ([]leg, map[string]string, error) {
	if len(spreads) == 0 {
		legs, err := decodeSnapshot(s)
		return legs, nil, err
	}
	if s.At.Location() != time.UTC || len(s.Data) > 8<<20 || s.Name != fmt.Sprintf("%x.json", sha256.Sum256(s.Data)) {
		return nil, nil, errFixture
	}
	var record chainRecord
	if json.Unmarshal(s.Data, &record) != nil || record.Date != s.At.Format(time.DateOnly) ||
		record.Feed != "indicative" || record.Quotes == nil || len(record.Quotes) > maxSnapshotQuotes {
		return nil, nil, errFixture
	}
	canonical, err := json.Marshal(record)
	if err != nil || !bytes.Equal(canonical, s.Data) {
		return nil, nil, errFixture
	}
	bad := make(map[string]string)
	for _, p := range spreads {
		if b := p.position.Book; b.Remaining != 0 {
			bad[b.Long], bad[b.Short] = "missing", "missing"
		}
	}
	if len(bad) == 0 && len(record.Quotes) < 2 {
		return nil, nil, errFixture
	}
	day := s.At.Truncate(24 * time.Hour)
	var legs []leg
	for i, row := range record.Quotes {
		c, err := ParseOCC(row.Symbol)
		if err != nil || strings.Contains(row.Symbol, " ") || (c.Root != "SPY" && c.Root != "QQQ" && c.Root != "IBIT") ||
			i > 0 && row.Symbol <= record.Quotes[i-1].Symbol || !c.Expiry.After(day) || c.Expiry.After(day.AddDate(0, 0, 45)) {
			return nil, nil, errFixture
		}
		at, err := time.Parse(time.RFC3339Nano, row.Timestamp)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != row.Timestamp || at.After(s.At) ||
			!snapshotPrice.MatchString(row.Bid) || !snapshotPrice.MatchString(row.Ask) {
			return nil, nil, errFixture
		}
		bid, be := money.Parse(row.Bid)
		ask, ae := money.Parse(row.Ask)
		if be != nil || ae != nil {
			return nil, nil, errFixture
		}
		q := Quote{OCC: row.Symbol, Bid: bid, Ask: ask, Available: 1}
		switch {
		case at.Before(day) || s.At.Sub(at) > 15*time.Minute:
			if _, held := bad[row.Symbol]; !held {
				return nil, nil, errFixture
			}
			bad[row.Symbol] = "stale"
		case !q.valid():
			if _, held := bad[row.Symbol]; !held {
				return nil, nil, errFixture
			}
			bad[row.Symbol] = "invalid_quote"
		default:
			delete(bad, row.Symbol)
			legs = append(legs, leg{c, q})
		}
	}
	return legs, bad, nil
}
