package options

import (
	"slices"
	"time"

	"gelt/internal/money"
)

// RollingPortfolioReplay counts completed cycles, including final liquidations.
// Each mark shows open positions and positions closed on that observation.
// Fees and net realized P&L are cumulative across all cycles.
type RollingPortfolioReplay struct {
	Tier3Locked          bool            `json:"tier3_locked"`
	Route                string          `json:"route"`
	OptionsLiveUnlockUSD string          `json:"options_live_unlock_usd"`
	CloseDTE             int             `json:"close_dte"`
	CooldownSessions     int             `json:"cooldown_sessions"`
	InitialCash          money.Decimal   `json:"initial_cash_usd"`
	RiskCap              money.Decimal   `json:"risk_cap_usd"`
	Cycles               map[string]int  `json:"cycles"`
	Marks                []PortfolioMark `json:"marks"`
}

// Free cash excludes both the entry cost and the exit reserve of every
// open book. The closed totals never include an open book's entry fees.
type rollingLedger struct {
	free, closedFees, closedRealized money.Decimal
	held                             map[string]*portfolioSpread
	lastClose                        map[string]int
}

// ReplayRollingPortfolio settles existing verticals before allocating the
// available cash and risk budget in lexical root order. A cooldown of one
// requires a full intervening observation between close and re-entry.
func ReplayRollingPortfolio(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE, cooldownSessions int) (RollingPortfolioReplay, error) {
	var zero RollingPortfolioReplay
	if len(records) < 2 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 || cooldownSessions < 1 ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 ||
		len(roots) == 0 || len(roots) > 3 || len(spots) != len(roots) || !ConsecutiveSnapshotSessions(records) {
		return zero, errFixture
	}
	result := RollingPortfolioReplay{
		Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		CloseDTE: closeDTE, CooldownSessions: cooldownSessions, InitialCash: cash,
		RiskCap: money.Int(250), Cycles: make(map[string]int, len(roots)),
	}
	if cash.Cmp(result.RiskCap) < 0 {
		result.RiskCap = cash
	}
	fourFees := fee.Mul(money.Int(4))
	if !fourFees.Valid() || fourFees.Cmp(result.RiskCap) >= 0 {
		return zero, errFixture
	}
	roots = slices.Clone(roots)
	slices.Sort(roots)
	for i, root := range roots {
		if i > 0 && root == roots[i-1] || (root != "SPY" && root != "QQQ" && root != "IBIT") ||
			!spots[root].Valid() || spots[root].Sign() <= 0 {
			return zero, errFixture
		}
		result.Cycles[root] = 0
	}

	ledger := rollingLedger{free: cash, held: make(map[string]*portfolioSpread), lastClose: make(map[string]int)}
	remainingBytes := 128 << 20
	for i, record := range records {
		if len(record.Data) > remainingBytes {
			return zero, errFixture
		}
		remainingBytes -= len(record.Data)
		legs, err := decodeSnapshot(record)
		if err != nil {
			return zero, err
		}
		last := i == len(records)-1
		// Close all due pairs before making any new allocation, including
		// when the freed funds belong to a lexically later root.
		var risk money.Decimal
		for _, root := range roots {
			spread := ledger.held[root]
			if spread == nil {
				continue
			}
			if err := spread.observe(legs, record.At, last); err != nil {
				return zero, err
			}
			p := spread.position
			if p.Book.Remaining != 0 {
				risk = risk.Add(p.Allocated)
				continue
			}
			// The child's cash includes the reserved exit fees, less the
			// fees charged by Replay, plus the natural sale proceeds.
			ledger.free = ledger.free.Add(p.Book.Cash)
			ledger.closedFees = ledger.closedFees.Add(p.Book.Fees)
			ledger.closedRealized = ledger.closedRealized.Add(p.Book.Realized)
			ledger.lastClose[root] = i
			result.Cycles[root]++
		}

		for _, root := range roots {
			closed, seen := ledger.lastClose[root]
			if last || ledger.held[root] != nil || seen && i-closed <= cooldownSessions {
				continue
			}
			budget := result.RiskCap.Sub(risk)
			if ledger.free.Cmp(budget) < 0 {
				budget = ledger.free
			}
			if budget.Cmp(fourFees) <= 0 {
				break
			}
			tape := Tape{Spot: spots[root], Fee: fee, Contracts: 1, CloseDTE: closeDTE, Cash: budget}
			spread := rollingEntry(tape, legs, root, fourFees, record.At)
			if spread == nil {
				continue
			}
			ledger.held[root] = spread
			ledger.free = ledger.free.Sub(spread.position.Allocated)
			risk = risk.Add(spread.position.Allocated)
		}

		mark := ledger.mark(record, roots, fee)
		if !mark.conserved(cash, result.RiskCap) || mark.OpenRisk != risk || last && !risk.IsZero() {
			return zero, errFixture
		}
		result.Marks = append(result.Marks, mark)
	}
	return result, nil
}

// Keep the smallest funded natural debit. Equal debits retain collector
// order. Only adjacent quotes in this observation can form a candidate.
func rollingEntry(tape Tape, legs []leg, root string, fourFees money.Decimal, at time.Time) *portfolioSpread {
	var best *portfolioSpread
	for j := 1; j < len(legs); j++ {
		long, short := legs[j-1], legs[j]
		if long.Root != root || short.Root != root || long.Right != short.Right || long.Expiry != short.Expiry ||
			!entryExpiry(long.Expiry, at) {
			continue
		}
		if long.Right == "P" {
			long, short = short, long
		}
		debit := long.Ask.Sub(short.Bid).Mul(money.Int(100))
		stake := debit.Add(fourFees)
		if debit.Sign() <= 0 || !stake.Valid() || stake.Cmp(tape.Cash) > 0 ||
			best != nil && stake.Cmp(best.position.Allocated) >= 0 {
			continue
		}
		candidate := tape
		candidate.Cash = stake
		candidate.Frames = []Frame{{At: at, Long: long.Quote, Short: &short.Quote}}
		// Replay enforces orientation, width, closing threshold and fills.
		book, err := Replay(candidate, at)
		if err != nil {
			continue
		}
		best = &portfolioSpread{candidate, PortfolioPosition{Root: root, Allocated: stake, Book: book}}
	}
	return best
}

func (l *rollingLedger) mark(record Snapshot, roots []string, fee money.Decimal) PortfolioMark {
	m := PortfolioMark{Name: record.Name, At: record.At, Cash: l.free, Equity: l.free,
		Fees: l.closedFees, Realized: l.closedRealized, Positions: []PortfolioPosition{}}
	for _, root := range roots {
		spread := l.held[root]
		if spread == nil {
			continue
		}
		p := spread.position
		m.Positions = append(m.Positions, p)
		b := p.Book
		if b.Remaining == 0 {
			// This close was already settled into free cash and totals.
			delete(l.held, root)
			continue
		}
		m.OpenRisk = m.OpenRisk.Add(p.Allocated)
		m.ExitReserve = m.ExitReserve.Add(fee.Mul(money.Int(2)))
		m.Cash = m.Cash.Add(b.Cash)
		m.Basis = m.Basis.Add(b.Basis)
		m.Fees = m.Fees.Add(b.Fees)
		m.Realized = m.Realized.Add(b.Realized)
		m.Unrealized = m.Unrealized.Add(b.Unrealized)
		m.Equity = m.Equity.Add(b.Equity)
	}
	return m
}
