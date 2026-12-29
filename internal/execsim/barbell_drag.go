package execsim

import (
	"errors"
	"strings"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

const (
	dragFloor   = "0.000207247"
	MaxDragBars = 512
)

var errDrag = errors.New("invalid synthetic barbell drag tape")

// DragQuote replaces the previous target. Size is available units at the
// opposite touch, not a participation percentage or an account balance.
type DragQuote struct {
	Mid, SpreadBPS, Size, TargetUSD, FeeBPS money.Decimal
}

type DragBar struct {
	At          time.Time
	ETF, Crypto DragQuote
}

type DragTrade struct {
	Status string        `json:"status"`
	Side   string        `json:"side,omitempty"`
	Reason string        `json:"reason,omitempty"`
	Mid    money.Decimal `json:"mid_usd"`
	Price  money.Decimal `json:"price_usd"`
	Qty    money.Decimal `json:"filled_qty"`
	Fee    money.Decimal `json:"fee_usd"`
	Drift  money.Decimal `json:"drift_bps"`
	Units  money.Decimal `json:"strategy_units"`
}

type DragClose struct {
	At     time.Time     `json:"ts_utc"`
	ETF    DragTrade     `json:"etf"`
	Crypto DragTrade     `json:"crypto"`
	Cash   money.Decimal `json:"cash_usd"`
	Equity money.Decimal `json:"equity_usd"`
	BTC    money.Decimal `json:"inventory_btc"`
	Halted bool          `json:"halted"`
}

type DragTier struct {
	Stress   int            `json:"spread_multiplier"`
	Fills    int            `json:"fills"`
	Partial  int            `json:"partial"`
	Deferred int            `json:"deferred"`
	Trips    int            `json:"breaker_trips"`
	Median   *money.Decimal `json:"median_drift_bps"`
	P95      *money.Decimal `json:"p95_drift_bps"`
	Max      *money.Decimal `json:"max_drift_bps"`
	Within   bool           `json:"within_10bps_kpi"`
	Spread   money.Decimal  `json:"spread_drag_usd"`
	Fees     money.Decimal  `json:"fees_usd"`
	Total    money.Decimal  `json:"total_drag_usd"`
	Bars     []DragClose    `json:"bars"`
}

type DragReport struct {
	Schema string        `json:"schema"`
	Locked bool          `json:"tier3_locked"`
	Floor  money.Decimal `json:"owner_btc_floor"`
	Tiers  [3]DragTier   `json:"tiers"`
}

// Keep the domain finite, including products of prices, quantities and
// fee rates. Only the final order quantity is truncated to nine places.
func dragAmount(v money.Decimal) bool {
	return v.Valid() && v.Sign() >= 0 && v.Cmp(money.Int(1_000_000_000_000)) <= 0 &&
		!strings.Contains(v.String(), "/") && len(v.String()) <= 40
}

func (q DragQuote) valid() bool {
	return dragAmount(q.Mid) && q.Mid.Cmp(money.MustParse("0.000000001")) >= 0 &&
		dragAmount(q.Size) && q.Size == dragQty(q.Size) &&
		dragAmount(q.SpreadBPS) && q.SpreadBPS.Mul(money.Int(3)).Cmp(money.Int(20000)) < 0 &&
		dragAmount(q.FeeBPS) && q.FeeBPS.Cmp(scale) < 0 &&
		dragAmount(q.TargetUSD) && q.TargetUSD.Cmp(money.Int(225)) <= 0
}

func dragQty(q money.Decimal) money.Decimal {
	rounded, _ := money.Parse(q.Fixed(9))
	if rounded.Cmp(q) > 0 {
		return rounded.Sub(money.MustParse("0.000000001"))
	}
	return rounded
}

// Sessions lists completed closes, keyed by New York midnight. Before
// its 120-close bootstrap there are no early closes in this calendar.
func dragSessions(bars []DragBar) ([]bool, error) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, err
	}
	days, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, err
	}
	sessions := make(map[time.Time]bool, len(days))
	for _, d := range days {
		sessions[d] = true
	}
	open := make([]bool, len(bars))
	for i, b := range bars {
		local := b.At.In(ny)
		if local.Year() < 2025 || local.Year() > 2027 || b.At.Location() != time.UTC ||
			i > 0 && !b.At.After(bars[i-1].At) || !b.ETF.valid() || !b.Crypto.valid() {
			return nil, errDrag
		}
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, ny).UTC()
		elapsed := b.At.Sub(day)
		if !sessions[day] || elapsed < 9*time.Hour+30*time.Minute || elapsed >= 16*time.Hour {
			continue
		}
		if elapsed >= 13*time.Hour && !b.At.Before(time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)) {
			closed, err := etfshadow.Sessions(b.At)
			if err != nil {
				return nil, err
			}
			if closed[len(closed)-1].Equal(day) {
				continue
			}
		}
		open[i] = true
	}
	return open, nil
}

type dragSleeve struct {
	cash, units money.Decimal
}

func (s dragSleeve) marked(mid money.Decimal) money.Decimal {
	return s.cash.Add(s.units.Mul(mid))
}

func (s *dragSleeve) trade(at time.Time, q DragQuote, crypto, open, halted bool, stress int, collar money.Decimal) (DragTrade, error) {
	t := DragTrade{Status: "HOLD", Mid: q.Mid, Units: s.units}
	deferTrade := func(reason string) (DragTrade, error) {
		t.Status, t.Reason = "DEFERRED", reason
		return t, nil
	}
	if halted {
		q.TargetUSD = money.Int(0)
	}
	mark := s.units.Mul(q.Mid)
	delta := q.TargetUSD.Sub(mark)
	if delta.IsZero() {
		return t, nil
	}
	t.Side = "sell"
	if delta.Sign() > 0 {
		t.Side = "buy"
	}
	if !open {
		return deferTrade("NYSE_CLOSED")
	}
	if q.Size.IsZero() {
		return deferTrade("NO_DEPTH")
	}

	half := q.Mid.Mul(q.SpreadBPS).Mul(money.Int(int64(stress))).Quo(money.Int(20000))
	symbol := "ETF"
	if crypto {
		symbol = "BTC/USD"
	}
	quote := Quote{Symbol: symbol, Time: at, Source: "synthetic", Bid: q.Mid.Sub(half), Ask: q.Mid.Add(half), BidSize: q.Size, AskSize: q.Size}
	qty := delta.Abs().Quo(q.Mid)
	if t.Side == "buy" {
		// Limit the actual debit (including fees), not just the midpoint
		// value. No sale proceeds cross between the two $225 sleeves.
		budget := money.Int(225).Sub(mark)
		if s.cash.Cmp(budget) < 0 {
			budget = s.cash
		}
		perUnit := quote.Ask.Mul(unit.Add(q.FeeBPS.Quo(scale)))
		if affordable := budget.Quo(perUnit); affordable.Cmp(qty) < 0 {
			qty = affordable
		}
	}
	qty = dragQty(qty)
	if qty.IsZero() {
		return deferTrade("CASH_OR_PRECISION")
	}
	// Emergency orders bypass the collar but never fabricate depth.
	request := qty
	if halted && request.Cmp(q.Size) > 0 {
		request = q.Size
	}
	r, err := EvaluateCollar(quote, Decision{Strategy: "barbell-drag", Symbol: symbol, Side: t.Side, Qty: request},
		CollarPolicy{MaxSpreadBPS: collar, CollarOffsetBPS: collar, TakerFeeBPS: q.FeeBPS, EmergencyFlatten: halted})
	if err != nil {
		return DragTrade{}, err
	}
	if r.Action == "VETO_WIDE_SPREAD" {
		return deferTrade("COLLAR")
	}
	gross := r.FillQty.Mul(r.FillPrice)
	ideal := q.Mid.Mul(r.FillQty)
	// Neither a high ask nor a depth clip may turn dust into a trade.
	if crypto && (ideal.Cmp(money.Int(10)) < 0 || gross.Cmp(money.Int(10)) < 0) {
		return deferTrade("CRYPTO_MINIMUM")
	}
	t.Status = "FILLED"
	if r.FillQty.Cmp(qty) < 0 {
		t.Status = "PARTIAL"
	}
	// Only the spread was stressed. The first collar tier charges the
	// supplied fee once, on the actual executed notional.
	t.Price, t.Qty, t.Fee = r.FillPrice, r.FillQty, r.Tiers[0].FeeUSD
	t.Drift = gross.Sub(ideal).Abs().Add(t.Fee).Mul(scale).Quo(ideal)
	s.cash = s.cash.Add(r.Tiers[0].CashDeltaUSD)
	if t.Side == "buy" {
		s.units = s.units.Add(t.Qty)
	} else {
		s.units = s.units.Sub(t.Qty)
	}
	if s.cash.Sign() < 0 || s.units.Sign() < 0 || !s.cash.Valid() || !s.units.Valid() || !t.Drift.Valid() {
		return DragTrade{}, errDrag
	}
	t.Units = s.units
	return t, nil
}

func (tier *DragTier) replay(bars []DragBar, open []bool, collar, floor money.Decimal) error {
	etf, btc := dragSleeve{cash: money.Int(225)}, dragSleeve{cash: money.Int(225)}
	var samples []money.Decimal
	for i, b := range bars {
		close := DragClose{At: b.At}
		check := func() {
			close.Cash = money.Int(50).Add(etf.cash).Add(btc.cash)
			close.Equity = money.Int(50).Add(etf.marked(b.ETF.Mid)).Add(btc.marked(b.Crypto.Mid))
			if close.Equity.Cmp(money.Int(425)) <= 0 {
				tier.Trips = 1
			}
			close.Halted = tier.Trips != 0
		}
		check()
		var err error
		close.ETF, err = etf.trade(b.At, b.ETF, false, open[i], close.Halted, tier.Stress, collar)
		if err != nil {
			return err
		}
		check()
		close.Crypto, err = btc.trade(b.At, b.Crypto, true, true, close.Halted, tier.Stress, collar)
		if err != nil {
			return err
		}
		check()
		close.BTC = floor.Add(btc.units)
		tier.Bars = append(tier.Bars, close)
		for _, t := range []DragTrade{close.ETF, close.Crypto} {
			switch t.Status {
			case "DEFERRED":
				tier.Deferred++
			case "PARTIAL":
				tier.Partial++
			}
			if t.Qty.Sign() > 0 {
				samples = append(samples, t.Drift)
				tier.Spread = tier.Spread.Add(t.Price.Sub(t.Mid).Abs().Mul(t.Qty))
				tier.Fees = tier.Fees.Add(t.Fee)
			}
		}
	}
	tier.Total = tier.Spread.Add(tier.Fees)
	tier.Fills = len(samples)
	if n := len(samples); n > 0 {
		median := floorMedian(samples)
		tier.Median, tier.P95, tier.Max = &median, &samples[n-1-n/20], &samples[n-1]
		tier.Within = median.Cmp(money.Int(10)) <= 0
	}
	return nil
}

// SimulateBarbellDrag replays each spread multiple from identical cash.
// The owner's BTC never enters the strategy ledger or breaker equity.
func SimulateBarbellDrag(bars []DragBar, collar money.Decimal) (DragReport, error) {
	if len(bars) < 2 || len(bars) > MaxDragBars || !dragAmount(collar) || collar.Cmp(money.Int(20000)) >= 0 {
		return DragReport{}, errDrag
	}
	open, err := dragSessions(bars)
	if err != nil {
		return DragReport{}, err
	}
	report := DragReport{Schema: "gelt.execsim.barbell_drag.v1", Locked: true, Floor: money.MustParse(dragFloor)}
	for i := range report.Tiers {
		tier := &report.Tiers[i]
		tier.Stress = i + 1
		if err := tier.replay(bars, open, collar, report.Floor); err != nil {
			return DragReport{}, err
		}
	}
	return report, nil
}
