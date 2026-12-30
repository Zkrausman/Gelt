package accounting

import (
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

const OwnerBTCFloor = "0.000207247"

// Synthetic symbols have a single spelling and a fixed sleeve. In particular,
// bare BTC cannot establish a second inventory outside the custody check.
var accountAssets = []string{"GLD", "QQQ", "SMH", "TLT", "XLE", "SPY", "BTC/USD", "ETH/USD"}

// AccountFill optionally records the untruncated quantity and its lot step.
// Both zero means an exact execution with no truncation claim.
type AccountFill struct {
	Fill
	Requested, LotStep money.Decimal
}

// StrategyPosition excludes all owner inventory. Mark is USD per unit.
type StrategyPosition struct {
	Asset          string
	Quantity, Mark money.Decimal
}

// SmallAccountSnapshot is a complete synthetic book after the incremental
// fills since the last snapshot. Fees is the cumulative USD fee total.
// TotalBTC is custody quantity, including the separately declared OwnerBTC.
type SmallAccountSnapshot struct {
	At                            time.Time
	Tier3Locked                   bool
	Fills                         []AccountFill
	Positions                     []StrategyPosition
	OwnerBTC, TotalBTC            money.Decimal
	Cash, Fees, TotalEquity       money.Decimal
	ETFValue, CryptoStrategyValue money.Decimal
}

type ViolationCode string

const (
	InvalidSnapshot ViolationCode = "invalid_snapshot"
	UnlockedTier    ViolationCode = "tier3_unlocked"
	InvalidFill     ViolationCode = "invalid_fill"
	DuplicateFill   ViolationCode = "duplicate_fill"
	LotDrift        ViolationCode = "lot_step_drift"
	NegativeCash    ViolationCode = "negative_cash"
	ReserveBreach   ViolationCode = "reserve_breach"
	NegativeUnits   ViolationCode = "negative_inventory"
	OwnerLeak       ViolationCode = "owner_btc_mismatch"
	PositionDrift   ViolationCode = "strategy_position_mismatch"
	FeeDrift        ViolationCode = "fee_mismatch"
	CashDrift       ViolationCode = "cash_mismatch"
	ValueDrift      ViolationCode = "sleeve_value_mismatch"
	EquityDrift     ViolationCode = "equity_mismatch"
)

type ConservationViolation struct {
	Snapshot      int
	Code          ViolationCode
	Asset, FillID string
}

type StrandedDust struct {
	Snapshot int
	Asset    string
	ValueUSD money.Decimal
}

// ConservationReport stops at the first invalid snapshot. Risk observations
// describe only the verified prefix and never authorize any action.
type ConservationReport struct {
	Verified  int
	Violation *ConservationViolation
	BreakerAt []int
	Dust      []StrandedDust
}

func (f AccountFill) withinStep() bool {
	if f.Requested.IsZero() && f.LotStep.IsZero() {
		return true
	}
	if !valid(f.Requested, f.LotStep) || f.LotStep.Sign() <= 0 {
		return false
	}
	// Decimal canonicalizes integral quotients without a point or slash.
	lots := f.Quantity.Quo(f.LotStep)
	remainder := f.Requested.Sub(f.Quantity)
	return lots.Valid() && !strings.ContainsAny(lots.String(), "./") &&
		remainder.Sign() >= 0 && remainder.Cmp(f.LotStep) < 0
}

type accountBook struct {
	cash, fees money.Decimal
	last       time.Time
	seen       map[string]bool
	history    map[string][]Fill
	units      map[string]money.Decimal
}

func checkReserve(cash money.Decimal) ViolationCode {
	switch {
	case cash.Sign() < 0:
		return NegativeCash
	case cash.Cmp(money.Int(50)) < 0:
		return ReserveBreach
	}
	return ""
}

func (b *accountBook) apply(f AccountFill, end time.Time) ViolationCode {
	flow, err := f.cashFlow()
	at := f.At.UTC()
	if err != nil || f.ID == "" || !slices.Contains(accountAssets, f.Asset) ||
		at.IsZero() || at.Before(b.last) || at.After(end) {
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

// AuditSmallAccount replays an invented $500 cash-only opening book. It
// accepts no transfers. Positions and fees must reconcile without tolerance.
func AuditSmallAccount(snapshots []SmallAccountSnapshot) ConservationReport {
	var report ConservationReport
	if len(snapshots) == 0 {
		report.Violation = &ConservationViolation{Code: InvalidSnapshot}
		return report
	}
	b := accountBook{cash: money.Int(500), seen: make(map[string]bool),
		history: make(map[string][]Fill), units: make(map[string]money.Decimal)}
	var previous time.Time
	for i, s := range snapshots {
		end := s.At.UTC()
		fail := func(code ViolationCode, asset, id string) ConservationReport {
			report.Violation = &ConservationViolation{i, code, asset, id}
			return report
		}
		if !s.Tier3Locked {
			return fail(UnlockedTier, "", "")
		}
		if !end.After(previous) || !valid(s.Cash, s.Fees, s.OwnerBTC, s.TotalBTC, s.TotalEquity, s.ETFValue, s.CryptoStrategyValue) {
			return fail(InvalidSnapshot, "", "")
		}
		for _, f := range s.Fills {
			if !f.At.UTC().After(previous) {
				return fail(InvalidFill, f.Asset, f.ID)
			}
			if code := b.apply(f, end); code != "" {
				return fail(code, f.Asset, f.ID)
			}
		}
		previous = end
		if code := checkReserve(s.Cash); code != "" {
			return fail(code, "", "")
		}
		if s.OwnerBTC != money.MustParse(OwnerBTCFloor) || s.TotalBTC != s.OwnerBTC.Add(b.units["BTC/USD"]) {
			return fail(OwnerLeak, "BTC/USD", "")
		}
		if s.Fees != b.fees {
			return fail(FeeDrift, "", "")
		}
		if s.Cash != b.cash {
			return fail(CashDrift, "", "")
		}
		marks := make(map[string]money.Decimal)
		for _, p := range s.Positions {
			if !slices.Contains(accountAssets, p.Asset) || !valid(p.Quantity, p.Mark) ||
				p.Mark.Sign() <= 0 || !marks[p.Asset].IsZero() {
				return fail(InvalidSnapshot, p.Asset, "")
			}
			if p.Quantity.Sign() < 0 {
				return fail(NegativeUnits, p.Asset, "")
			}
			if p.Quantity != b.units[p.Asset] {
				return fail(PositionDrift, p.Asset, "")
			}
			marks[p.Asset] = p.Mark
		}
		var etf, crypto, pnl money.Decimal
		var dust []StrandedDust
		for _, asset := range accountAssets {
			if len(b.history[asset]) == 0 {
				continue
			}
			mark := marks[asset]
			if mark.IsZero() && !b.units[asset].IsZero() {
				return fail(PositionDrift, asset, "")
			}
			ledger, err := Replay(asset, b.history[asset], mark, 0)
			if err != nil || ledger.Position != b.units[asset] {
				return fail(InvalidFill, asset, "")
			}
			pnl = pnl.Add(ledger.TotalPnL)
			value := ledger.Position.Mul(mark)
			if strings.HasSuffix(asset, "/USD") {
				crypto = crypto.Add(value)
				if value.Sign() > 0 && value.Cmp(money.Int(10)) < 0 {
					dust = append(dust, StrandedDust{i, asset, value})
				}
			} else {
				etf = etf.Add(value)
			}
		}
		if s.ETFValue != etf || s.CryptoStrategyValue != crypto {
			return fail(ValueDrift, "", "")
		}
		if s.TotalEquity != b.cash.Add(etf).Add(crypto) || s.TotalEquity != money.Int(500).Add(pnl) {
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
