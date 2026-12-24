package options

import (
	"slices"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// PortfolioReplay allocates the entry budget once. A root that cannot
// open an affordable adjacent vertical gets no position on later dates.
type PortfolioReplay struct {
	Tier3Locked          bool            `json:"tier3_locked"`
	Route                string          `json:"route"`
	OptionsLiveUnlockUSD string          `json:"options_live_unlock_usd"`
	CloseDTE             int             `json:"close_dte"`
	InitialCash          money.Decimal   `json:"initial_cash_usd"`
	RiskCap              money.Decimal   `json:"risk_cap_usd"`
	Committed            money.Decimal   `json:"committed_usd"`
	SkippedRoots         []string        `json:"skipped_roots,omitempty"`
	Marks                []PortfolioMark `json:"marks"`
}

// PortfolioMark includes idle cash exactly once. ExitReserve is part of
// Cash, and OpenRisk includes the debit and all four fees on open pairs.
type PortfolioMark struct {
	Name        string              `json:"snapshot"`
	At          time.Time           `json:"at"`
	Positions   []PortfolioPosition `json:"positions"`
	OpenRisk    money.Decimal       `json:"open_risk_usd"`
	ExitReserve money.Decimal       `json:"exit_reserve_usd"`
	Cash        money.Decimal       `json:"cash_usd"`
	Basis       money.Decimal       `json:"basis_usd"`
	Fees        money.Decimal       `json:"fees_usd"`
	Realized    money.Decimal       `json:"realized_usd"`
	Unrealized  money.Decimal       `json:"unrealized_usd"`
	Equity      money.Decimal       `json:"equity_usd"`
}

type PortfolioPosition struct {
	Root      string        `json:"root"`
	Allocated money.Decimal `json:"allocated_usd"`
	Book      Book          `json:"book"`
}

type portfolioSpread struct {
	tape     Tape
	position PortfolioPosition
}

// ReplayPortfolio buys at most one vertical per requested root on the
// first session, in lexical root order. As in ReplaySnapshots, the earlier
// of the due observation and the last supplied observation closes each pair.
// A missing session or missing held leg invalidates the entire receipt.
func ReplayPortfolio(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE int) (PortfolioReplay, error) {
	if len(records) < 2 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 ||
		len(roots) == 0 || len(roots) > 3 || len(spots) != len(roots) || !ConsecutiveSnapshotSessions(records) {
		return PortfolioReplay{}, errFixture
	}
	roots = slices.Clone(roots)
	slices.Sort(roots)
	var previous string
	for _, root := range roots {
		if root == previous || (root != "SPY" && root != "QQQ" && root != "IBIT") ||
			!spots[root].Valid() || spots[root].Sign() <= 0 {
			return PortfolioReplay{}, errFixture
		}
		previous = root
	}
	result := PortfolioReplay{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		CloseDTE: closeDTE, InitialCash: cash, RiskCap: money.Int(250)}
	if cash.Cmp(result.RiskCap) < 0 {
		result.RiskCap = cash
	}
	fourFees := fee.Mul(money.Int(4))
	if !fourFees.Valid() || fourFees.Cmp(result.RiskCap) >= 0 {
		return PortfolioReplay{}, errFixture
	}

	var spreads []portfolioSpread
	remainingBytes := 128 << 20
	for i, record := range records {
		if len(record.Data) > remainingBytes {
			return PortfolioReplay{}, errFixture
		}
		remainingBytes -= len(record.Data)
		legs, err := decodeSnapshot(record)
		if err != nil {
			return PortfolioReplay{}, err
		}
		if i == 0 {
			for _, root := range roots {
				left := result.RiskCap.Sub(result.Committed)
				tape := Tape{Cash: left, Spot: spots[root], Fee: fee, Contracts: 1, CloseDTE: closeDTE}
				first, err := snapshotEntry(tape, legs, root, left.Sub(fourFees), record.At)
				if err != nil {
					result.SkippedRoots = append(result.SkippedRoots, root)
					continue
				}
				// Restrict the child book to its exact stake. Idle capital
				// and every other root's exit reserve stay out of its cash.
				debit := first.Long.Ask.Sub(first.Short.Bid).Mul(money.Int(100))
				tape.Cash = debit.Add(fourFees)
				if !tape.Cash.Valid() || tape.Cash.Cmp(left) > 0 {
					return PortfolioReplay{}, errFixture
				}
				result.Committed = result.Committed.Add(tape.Cash)
				tape.Frames = []Frame{first}
				spreads = append(spreads, portfolioSpread{tape, PortfolioPosition{Root: root, Allocated: tape.Cash}})
			}
			if len(spreads) == 0 {
				return PortfolioReplay{}, errFixture
			}
		}

		idle := cash.Sub(result.Committed)
		mark := PortfolioMark{Name: record.Name, At: record.At, Cash: idle, Equity: idle}
		for j := range spreads {
			spread := &spreads[j]
			if err := spread.observe(legs, record.At, i == len(records)-1); err != nil {
				return PortfolioReplay{}, err
			}
			p := spread.position
			if p.Book.Debit.Add(fourFees) != p.Allocated {
				return PortfolioReplay{}, errFixture
			}
			mark.Positions = append(mark.Positions, p)
			if p.Book.Remaining != 0 {
				mark.OpenRisk = mark.OpenRisk.Add(p.Allocated)
				mark.ExitReserve = mark.ExitReserve.Add(fee.Mul(money.Int(2)))
			}
			mark.Cash = mark.Cash.Add(p.Book.Cash)
			mark.Basis = mark.Basis.Add(p.Book.Basis)
			mark.Fees = mark.Fees.Add(p.Book.Fees)
			mark.Realized = mark.Realized.Add(p.Book.Realized)
			mark.Unrealized = mark.Unrealized.Add(p.Book.Unrealized)
			mark.Equity = mark.Equity.Add(p.Book.Equity)
		}
		if !mark.conserved(cash, result.RiskCap) || i == len(records)-1 && !mark.OpenRisk.IsZero() {
			return PortfolioReplay{}, errFixture
		}
		result.Marks = append(result.Marks, mark)
	}
	return result, nil
}

func (m PortfolioMark) conserved(initial, capUSD money.Decimal) bool {
	return m.Cash.Valid() && m.Basis.Valid() && m.Fees.Valid() && m.Realized.Valid() && m.Unrealized.Valid() &&
		m.Equity.Valid() && m.OpenRisk.Valid() && m.ExitReserve.Valid() &&
		m.Cash.Cmp(m.ExitReserve) >= 0 && m.OpenRisk.Cmp(capUSD) <= 0 &&
		m.Cash.Add(m.Basis) == initial.Add(m.Realized) && m.Equity == initial.Add(m.Realized).Add(m.Unrealized)
}

func (s *portfolioSpread) observe(legs []leg, at time.Time, last bool) error {
	b := &s.position.Book
	if b.Long != "" {
		if b.Remaining == 0 {
			return nil
		}
		frame := Frame{At: at, Close: last}
		for j := range legs {
			switch legs[j].OCC {
			case b.Long:
				frame.Long = legs[j].Quote
			case b.Short:
				short := legs[j].Quote
				frame.Short = &short
			}
		}
		if frame.Long.OCC == "" || frame.Short == nil {
			return errFixture
		}
		s.tape.Frames = append(s.tape.Frames, frame)
	}
	// Replay owns natural fills, expiry, fee timing and book conservation.
	book, err := Replay(s.tape, at)
	if err != nil || book.ExitPending {
		return errFixture
	}
	*b = book
	return nil
}

// ConsecutiveSnapshotSessions checks the full pinned NYSE-2025-2027 calendar, including early closes.
// This is a calendar lookup, not an as-of price or observation clock.
func ConsecutiveSnapshotSessions(records []Snapshot) bool {
	sessions, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil || len(records) == 0 {
		return false
	}
	var previous time.Time
	next := 0
	for i, record := range records {
		day := record.At.UTC().Truncate(24 * time.Hour)
		if i == 0 {
			// Calendar entries are New York midnights represented in UTC.
			for next < len(sessions) && sessions[next].Truncate(24*time.Hour).Before(day) {
				next++
			}
		} else if !day.After(previous) || day.After(previous.AddDate(0, 0, 4)) {
			return false
		}
		if next == len(sessions) || !sessions[next].Truncate(24*time.Hour).Equal(day) {
			return false
		}
		next++
		previous = day
	}
	return true
}
