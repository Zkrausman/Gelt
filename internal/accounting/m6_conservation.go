package accounting

import (
	"slices"
	"time"

	"gelt/internal/money"
)

// Registry order also fixes the order of simultaneous dust observations.
var m6Assets = [...]string{
	"XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY",
	"GLD", "IEF", "TLT", "QQQ", "SMH", "SPY", "BIL", "SGOV",
	"BTC/USD", "ETH/USD",
}

const (
	UnknownM6Asset     ViolationCode = "unknown_m6_asset"
	NegativeDividend   ViolationCode = "negative_pending_dividend"
	NegativeSweep      ViolationCode = "negative_pending_sweep"
	SpendableCashDrift ViolationCode = "spendable_cash_mismatch"
)

// M6Snapshot opts into a synthetic book with incremental fills, complete
// strategy positions and cumulative fees. Pending amounts are outstanding
// balances at At. They never represent a posting to settled cash.
type M6Snapshot struct {
	At                                  time.Time
	Tier3Locked                         bool
	Fills                               []AccountFill
	Positions                           []StrategyPosition
	OwnerBTC, TotalBTC                  money.Decimal
	SettledCash, SpendableCash          money.Decimal
	PendingDividendUSD, PendingSweepUSD money.Decimal
	Fees, TotalEquity                   money.Decimal
	ETFValue, CryptoStrategyValue       money.Decimal
}

// AuditM6Conservation starts with $500 settled and no strategy holdings.
// Only fills change settled cash. Check the reserve after each execution,
// even when a later sale would restore it before the snapshot.
func AuditM6Conservation(snapshots []M6Snapshot) ConservationReport {
	var report ConservationReport
	if len(snapshots) == 0 {
		return ConservationReport{Violation: &ConservationViolation{Code: InvalidSnapshot}}
	}
	book := accountBook{cash: money.Int(500), seen: make(map[string]bool),
		history: make(map[string][]Fill), units: make(map[string]money.Decimal)}
	var previous time.Time
	for i, s := range snapshots {
		fail := func(code ViolationCode, asset, id string) ConservationReport {
			report.Violation = &ConservationViolation{Snapshot: i, Code: code, Asset: asset, FillID: id}
			return report
		}
		end := s.At.UTC()
		if !s.Tier3Locked {
			return fail(UnlockedTier, "", "")
		}
		if !end.After(previous) || !valid(s.SettledCash, s.SpendableCash, s.PendingDividendUSD, s.PendingSweepUSD,
			s.Fees, s.OwnerBTC, s.TotalBTC, s.TotalEquity, s.ETFValue, s.CryptoStrategyValue) {
			return fail(InvalidSnapshot, "", "")
		}
		if s.PendingDividendUSD.Sign() < 0 {
			return fail(NegativeDividend, "", "")
		}
		if s.PendingSweepUSD.Sign() < 0 {
			return fail(NegativeSweep, "", "")
		}
		for _, f := range s.Fills {
			if code := book.applyM6(f, previous, end); code != "" {
				return fail(code, f.Asset, f.ID)
			}
		}
		previous = end
		if code := checkReserve(s.SettledCash); code != "" {
			return fail(code, "", "")
		}
		if s.SettledCash != book.cash {
			return fail(CashDrift, "", "")
		}
		if s.SpendableCash != s.SettledCash {
			return fail(SpendableCashDrift, "", "")
		}
		if s.Fees != book.fees {
			return fail(FeeDrift, "", "")
		}
		if s.OwnerBTC != money.MustParse(OwnerBTCFloor) || s.TotalBTC != s.OwnerBTC.Add(book.units["BTC/USD"]) {
			return fail(OwnerLeak, "BTC/USD", "")
		}

		marks := make(map[string]money.Decimal, len(s.Positions))
		for _, p := range s.Positions {
			if !slices.Contains(m6Assets[:], p.Asset) {
				return fail(UnknownM6Asset, p.Asset, "")
			}
			if !valid(p.Quantity, p.Mark) || p.Mark.Sign() <= 0 || !marks[p.Asset].IsZero() {
				return fail(InvalidSnapshot, p.Asset, "")
			}
			if p.Quantity.Sign() < 0 {
				return fail(NegativeUnits, p.Asset, "")
			}
			if p.Quantity != book.units[p.Asset] {
				return fail(PositionDrift, p.Asset, "")
			}
			marks[p.Asset] = p.Mark
		}
		var etf, crypto, pnl money.Decimal
		var dust []StrandedDust
		for _, asset := range m6Assets {
			if len(book.history[asset]) == 0 {
				continue
			}
			mark := marks[asset]
			if mark.IsZero() && !book.units[asset].IsZero() {
				return fail(PositionDrift, asset, "")
			}
			ledger, err := Replay(asset, book.history[asset], mark, 0)
			if err != nil || ledger.Position != book.units[asset] {
				return fail(InvalidFill, asset, "")
			}
			pnl = pnl.Add(ledger.TotalPnL)
			value := ledger.Position.Mul(mark)
			switch asset {
			case "BTC/USD", "ETH/USD":
				crypto = crypto.Add(value)
				if value.Sign() > 0 && value.Cmp(money.Int(10)) < 0 {
					dust = append(dust, StrandedDust{Snapshot: i, Asset: asset, ValueUSD: value})
				}
			default:
				etf = etf.Add(value)
			}
		}
		if s.ETFValue != etf || s.CryptoStrategyValue != crypto {
			return fail(ValueDrift, "", "")
		}
		pending := s.PendingDividendUSD.Add(s.PendingSweepUSD)
		if s.TotalEquity != book.cash.Add(etf).Add(crypto).Add(pending) ||
			s.TotalEquity != money.Int(500).Add(pnl).Add(pending) {
			return fail(EquityDrift, "", "")
		}
		report.Verified++
		report.Dust = append(report.Dust, dust...)
		if s.TotalEquity.Cmp(money.Int(425)) <= 0 {
			report.BreakerAt = append(report.BreakerAt, i)
		}
	}
	return report
}

func (b *accountBook) applyM6(f AccountFill, previous, end time.Time) ViolationCode {
	if !slices.Contains(m6Assets[:], f.Asset) {
		return UnknownM6Asset
	}
	flow, err := f.cashFlow()
	at := f.At.UTC()
	if err != nil || f.ID == "" || !at.After(previous) || at.Before(b.last) || at.After(end) {
		return InvalidFill
	}
	if b.seen[f.ID] {
		return DuplicateFill
	}
	if !f.withinStep() {
		return LotDrift
	}
	q := b.units[f.Asset]
	if f.Side == "sell" {
		if f.Quantity.Cmp(q) > 0 || f.Requested.Cmp(q) > 0 {
			return NegativeUnits
		}
		q = q.Sub(f.Quantity)
	} else {
		q = q.Add(f.Quantity)
	}
	b.cash = b.cash.Add(flow)
	b.fees = b.fees.Add(f.Fee)
	if !valid(b.cash, b.fees, q) {
		return InvalidFill
	}
	b.units[f.Asset] = q
	b.last = at
	b.seen[f.ID] = true
	b.history[f.Asset] = append(b.history[f.Asset], f.Fill)
	return checkReserve(b.cash)
}
