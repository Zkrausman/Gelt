package options

import (
	"slices"
	"time"

	"gelt/internal/money"
)

// RollingCreditPortfolioReplay counts successful paired closes per root.
// A replay returned with an error contains only complete, verified sessions.
type RollingCreditPortfolioReplay struct {
	Kind                 string                `json:"kind"`
	Status               string                `json:"status"`
	Tier3Locked          bool                  `json:"tier3_locked"`
	Route                string                `json:"route"`
	OptionsLiveUnlockUSD string                `json:"options_live_unlock_usd"`
	CloseDTE             int                   `json:"close_dte"`
	CooldownSessions     int                   `json:"cooldown_sessions"`
	InitialCash          money.Decimal         `json:"initial_cash_usd"`
	RiskCap              money.Decimal         `json:"risk_cap_usd"`
	Cycles               map[string]int        `json:"cycles"`
	Marks                []CreditPortfolioMark `json:"marks"`
}

// Each book starts with exactly its original gross commitment. Idle cash
// belongs to the portfolio, never to a child book.
type CreditPortfolioPosition struct {
	Root      string        `json:"root"`
	Allocated money.Decimal `json:"allocated_usd"`
	Book      CreditBook    `json:"book"`
}

// Positions includes today's closes. Fees and realized P&L are cumulative.
// Only FreeCash can be allocated, even when a premium increases Cash.
type CreditPortfolioMark struct {
	Name                 string                    `json:"snapshot"`
	At                   time.Time                 `json:"at"`
	Positions            []CreditPortfolioPosition `json:"positions"`
	GrossWidthCollateral money.Decimal             `json:"gross_width_collateral_usd"`
	NetRisk              money.Decimal             `json:"net_risk_usd"`
	FreeCash             money.Decimal             `json:"free_cash_usd"`
	Cash                 money.Decimal             `json:"cash_usd"`
	Basis                money.Decimal             `json:"basis_usd"`
	Fees                 money.Decimal             `json:"fees_usd"`
	Realized             money.Decimal             `json:"realized_usd"`
	Unrealized           money.Decimal             `json:"unrealized_usd"`
	Equity               money.Decimal             `json:"equity_usd"`
}

type rollingCreditSpread struct {
	position CreditPortfolioPosition
	expiry   time.Time
}

type rollingCreditLedger struct {
	free, closedFees, closedRealized money.Decimal
	held                             map[string]*rollingCreditSpread
	lastClose                        map[string]int
}

// ReplayRollingCreditPortfolio observes consecutive UTC dates, including
// weekends. Close all due pairs before funding entries in lexical root order.
// One cooldown session means one complete intervening observation.
func (terms ContractTerms) ReplayRollingCreditPortfolio(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE, cooldownSessions int) (RollingCreditPortfolioReplay, error) {
	var zero RollingCreditPortfolioReplay
	if len(records) < 2 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 || cooldownSessions < 1 ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 ||
		len(roots) == 0 || len(roots) > 3 || len(spots) != len(roots) || len(terms.standard) == 0 {
		return zero, errFixture
	}
	r := RollingCreditPortfolioReplay{
		Kind: "credit", Status: "NOT_QUALIFIED", Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		InitialCash: cash, RiskCap: money.Int(250), CloseDTE: closeDTE, CooldownSessions: cooldownSessions,
		Cycles: make(map[string]int, len(roots)),
	}
	if cash.Cmp(r.RiskCap) < 0 {
		r.RiskCap = cash
	}
	fourFees := fee.Mul(money.Int(4))
	if !fourFees.Valid() || fourFees.Cmp(r.RiskCap) >= 0 {
		return zero, errFixture
	}
	roots = slices.Clone(roots)
	slices.Sort(roots)
	for i, root := range roots {
		if i > 0 && root == roots[i-1] || (root != "IBIT" && root != "QQQ" && root != "SPY") ||
			!spots[root].Valid() || spots[root].Sign() <= 0 {
			return zero, errFixture
		}
		r.Cycles[root] = 0
	}

	ledger := rollingCreditLedger{free: cash, held: make(map[string]*rollingCreditSpread), lastClose: make(map[string]int)}
	remainingBytes := 128 << 20
	var nextDay time.Time
	for i, record := range records {
		day := record.At.Truncate(24 * time.Hour)
		if i > 0 && !day.Equal(nextDay) || len(record.Data) > remainingBytes {
			return r, errFixture
		}
		nextDay = day.AddDate(0, 0, 1)
		remainingBytes -= len(record.Data)
		legs, err := decodeSnapshot(record)
		if err != nil {
			return r, err
		}
		last := i == len(records)-1
		var reserved money.Decimal
		for _, root := range roots {
			spread := ledger.held[root]
			if spread == nil {
				continue
			}
			b := &spread.position.Book
			due := last || !spread.expiry.After(day.AddDate(0, 0, closeDTE))
			if err := terms.markCredit(b, legs, fee, due); err != nil {
				return r, err
			}
			if b.Remaining != 0 {
				reserved = reserved.Add(spread.position.Allocated)
				continue
			}
			// Settled child cash returns its original collateral plus net P&L.
			ledger.free = ledger.free.Add(b.Cash)
			ledger.closedFees = ledger.closedFees.Add(b.Fees)
			ledger.closedRealized = ledger.closedRealized.Add(b.Realized)
			ledger.lastClose[root] = i
		}
		for _, root := range roots {
			closed, seen := ledger.lastClose[root]
			if last || ledger.held[root] != nil || seen && i-closed <= cooldownSessions {
				continue
			}
			budget := r.RiskCap.Sub(reserved)
			if ledger.free.Cmp(budget) < 0 {
				budget = ledger.free
			}
			if budget.Cmp(fourFees) <= 0 {
				break
			}
			spread, err := terms.rollingCreditEntry(legs, root, day, closeDTE, budget, fee)
			if err != nil {
				return r, err
			}
			if spread == nil {
				continue
			}
			ledger.held[root] = spread
			ledger.free = ledger.free.Sub(spread.position.Allocated)
			reserved = reserved.Add(spread.position.Allocated)
		}

		mark := ledger.mark(record, roots)
		if !mark.conserved(cash, r.RiskCap, fee, ledger.closedRealized, r.Cycles) ||
			mark.GrossWidthCollateral != reserved || last && !reserved.IsZero() {
			return r, errFixture
		}
		// Commit counters only after every root has verified. A refusal on
		// another root must leave the entire returned prefix unchanged.
		for _, p := range mark.Positions {
			if p.Book.Remaining == 0 {
				r.Cycles[p.Root]++
				delete(ledger.held, p.Root)
			}
		}
		r.Marks = append(r.Marks, mark)
	}
	return r, nil
}

// Absence of an in-window pair or insufficient funding leaves this root
// idle. If eligible pairs exist but none have verified terms and a valid
// credit, refuse the observation. Never bridge an intervening strike.
func (terms ContractTerms) rollingCreditEntry(legs []leg, root string, day time.Time, closeDTE int, budget, fee money.Decimal) (*rollingCreditSpread, error) {
	var eligible, valid bool
	fourFees := fee.Mul(money.Int(4))
	for j := 1; j < len(legs); j++ {
		a, b := legs[j-1], legs[j]
		if a.Root != root || b.Root != root || a.Right != b.Right || a.Expiry != b.Expiry ||
			!entryExpiry(a.Expiry, day) || !a.Expiry.After(day.AddDate(0, 0, closeDTE)) {
			continue
		}
		eligible = true
		gross := b.Strike.Sub(a.Strike).Mul(money.Int(100)).Add(fourFees)
		// Use the single-cycle authority for direction, terms and credit.
		// Size the isolated child exactly, then enforce the shared budget.
		config := CreditReplay{InitialCash: gross, RiskCap: gross, CloseDTE: closeDTE}
		book, expiry, err := terms.creditEntry(legs[j-1:j+1], root, day, config, fee)
		if err != nil {
			continue
		}
		valid = true
		if gross.Cmp(budget) > 0 {
			continue
		}
		if err := terms.markCredit(&book, legs, fee, false); err != nil {
			return nil, err
		}
		return &rollingCreditSpread{CreditPortfolioPosition{root, gross, book}, expiry}, nil
	}
	if eligible && !valid {
		return nil, errFixture
	}
	return nil, nil
}

func (l *rollingCreditLedger) mark(record Snapshot, roots []string) CreditPortfolioMark {
	m := CreditPortfolioMark{Name: record.Name, At: record.At, FreeCash: l.free, Cash: l.free, Equity: l.free,
		Fees: l.closedFees, Realized: l.closedRealized, Positions: []CreditPortfolioPosition{}}
	for _, root := range roots {
		spread := l.held[root]
		if spread == nil {
			continue
		}
		p := spread.position
		m.Positions = append(m.Positions, p)
		b := p.Book
		if b.Remaining == 0 {
			continue // already settled into free cash and closed totals
		}
		m.GrossWidthCollateral = m.GrossWidthCollateral.Add(b.GrossWidthCollateral)
		m.NetRisk = m.NetRisk.Add(b.NetRisk)
		m.Cash = m.Cash.Add(b.Cash)
		m.Basis = m.Basis.Add(b.Basis)
		m.Fees = m.Fees.Add(b.Fees)
		m.Realized = m.Realized.Add(b.Realized)
		m.Unrealized = m.Unrealized.Add(b.Unrealized)
		m.Equity = m.Equity.Add(b.Equity)
	}
	return m
}

func (m CreditPortfolioMark) conserved(initial, capUSD, fee, closedRealized money.Decimal, priorCycles map[string]int) bool {
	legsCharged := 0
	for _, cycles := range priorCycles {
		legsCharged += 4 * cycles
	}
	for _, p := range m.Positions {
		if !p.Book.conserved(p.Allocated, capUSD, fee) {
			return false
		}
		legsCharged += 4 - 2*p.Book.Remaining
	}
	return m.FreeCash.Valid() && m.FreeCash.Sign() >= 0 && m.Cash.Valid() && m.Cash.Sign() >= 0 &&
		m.Basis.Valid() && m.Fees.Valid() && m.Realized.Valid() && m.Unrealized.Valid() && m.Equity.Valid() &&
		m.GrossWidthCollateral.Valid() && m.GrossWidthCollateral.Cmp(capUSD) <= 0 &&
		m.NetRisk.Valid() && m.NetRisk == m.GrossWidthCollateral.Add(m.Basis) &&
		m.Fees == fee.Mul(money.Int(int64(legsCharged))) &&
		m.FreeCash.Add(m.GrossWidthCollateral) == initial.Add(closedRealized) &&
		m.Cash.Add(m.Basis) == initial.Add(m.Realized) &&
		m.Equity == initial.Add(m.Realized).Add(m.Unrealized)
}
