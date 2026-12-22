package risk

import (
	"errors"
	"slices"
	"sync"
	"time"

	"gelt/internal/money"
)

// GovernorPolicy weights are equity fractions. Cash reserve is absolute USD.
type GovernorPolicy struct {
	// AllowedSymbols is opt-in for offline replay only, never configuration input.
	AllowedSymbols        []string      `json:"-"`
	MaxGrossExposure      money.Decimal `json:"max_gross_exposure"`
	MaxAssetWeight        money.Decimal `json:"max_asset_weight"`
	MaxClusterWeight      money.Decimal `json:"max_cluster_weight"`
	MaxDailyLossBPS       money.Decimal `json:"max_daily_loss_bps"`
	MaxRollingDrawdownBPS money.Decimal `json:"max_rolling_drawdown_bps"`
	MinCashReserve        money.Decimal `json:"min_cash_reserve"`
	CooldownBars          uint64        `json:"cooldown_bars"`
	MaxSnapshotAgeSeconds int64         `json:"max_snapshot_age_seconds"`
	OwnerBTCFloor         money.Decimal `json:"owner_btc_floor"`
}

type DecisionAction string

const (
	Allow       DecisionAction = "ALLOW"
	ScaleDown   DecisionAction = "SCALE_DOWN"
	Block       DecisionAction = "BLOCK"
	TripBreaker DecisionAction = "TRIP_BREAKER"
)

type GovernorDecision struct {
	Action      DecisionAction
	ApprovedQty money.Decimal
	ReasonCodes []string
}

// SpotMark includes the owner's inventory. Supply a positive mark even for
// a flat asset when proposing a buy.
type SpotMark struct{ Qty, Price money.Decimal }

// GovernorSnapshot describes one fully funded USD spot portfolio.
// Bar is a sequential market bar index, never an evaluation counter.
type GovernorSnapshot struct {
	AsOf                                           time.Time
	Bar                                            uint64
	Equity, Cash, DayOpenEquity, RollingPeakEquity money.Decimal
	Positions                                      map[string]SpotMark
}

// SpotProposal executes at the snapshot mark, without fees or slippage.
type SpotProposal struct {
	Symbol string
	Side   string // BUY or SELL
	Qty    money.Decimal
}

// Governor owns one portfolio's in-memory breaker. Use NewGovernor and
// retain the same instance across closes and proposals.
type Governor struct {
	mu               sync.Mutex
	policy           GovernorPolicy
	lastBar, tripBar uint64
	lastTime         time.Time
	tripped          bool
}

func NewGovernor(p GovernorPolicy) (*Governor, error) {
	if len(p.AllowedSymbols) != 0 {
		return nil, errors.New("custom symbols require a shadow replay governor")
	}
	return newGovernor(p, false)
}

// NewShadowGovernor accepts only an explicit closed synthetic universe.
// A zero floor is permitted only when BTC is excluded altogether.
func NewShadowGovernor(p GovernorPolicy) (*Governor, error) {
	if len(p.AllowedSymbols) == 0 || len(p.AllowedSymbols) > 6 {
		return nil, errors.New("missing shadow universe")
	}
	p.AllowedSymbols = slices.Clone(p.AllowedSymbols)
	for i, symbol := range p.AllowedSymbols {
		switch symbol {
		case "BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD":
		default:
			return nil, errors.New("invalid shadow symbol")
		}
		if slices.Contains(p.AllowedSymbols[:i], symbol) {
			return nil, errors.New("duplicate shadow symbol")
		}
	}
	return newGovernor(p, !slices.Contains(p.AllowedSymbols, "BTC/USD"))
}

func newGovernor(p GovernorPolicy, withoutBTC bool) (*Governor, error) {
	floor := money.MustParse("0.000207247")
	if withoutBTC && p.OwnerBTCFloor.IsZero() {
		floor = money.Int(0)
	}
	if p.OwnerBTCFloor.IsZero() {
		p.OwnerBTCFloor = floor
	}
	for _, v := range []money.Decimal{p.MaxGrossExposure, p.MaxAssetWeight, p.MaxClusterWeight} {
		if !v.Valid() || v.Sign() < 0 || v.Cmp(money.Int(1)) > 0 {
			return nil, errors.New("invalid spot weight")
		}
	}
	for _, v := range []money.Decimal{p.MaxDailyLossBPS, p.MaxRollingDrawdownBPS} {
		if !v.Valid() || v.Sign() <= 0 || v.Cmp(money.Int(10000)) > 0 {
			return nil, errors.New("invalid loss limit")
		}
	}
	if !p.OwnerBTCFloor.Valid() || p.OwnerBTCFloor.Cmp(floor) < 0 || !p.MinCashReserve.Valid() || p.MinCashReserve.Sign() < 0 || p.CooldownBars == 0 || p.MaxSnapshotAgeSeconds <= 0 || p.MaxSnapshotAgeSeconds > int64((1<<63-1)/time.Second) {
		return nil, errors.New("invalid reserve, owner floor or breaker timing")
	}
	return &Governor{policy: p}, nil
}

type envelope struct {
	gross, cluster money.Decimal
	breaches       []string
}

func (p GovernorPolicy) inspect(now time.Time, s GovernorSnapshot) (envelope, string) {
	var e envelope
	if p.CooldownBars == 0 || now.IsZero() || s.AsOf.IsZero() || s.AsOf.After(now) {
		return e, "INVALID_SNAPSHOT"
	}
	if s.AsOf.Add(time.Duration(p.MaxSnapshotAgeSeconds) * time.Second).Before(now) {
		return e, "STALE_EQUITY_SNAPSHOT"
	}
	for _, v := range []money.Decimal{s.Equity, s.DayOpenEquity, s.RollingPeakEquity} {
		if !v.Valid() || v.Sign() <= 0 {
			return e, "INVALID_EQUITY"
		}
	}
	if !s.Cash.Valid() || s.Cash.Sign() < 0 || s.RollingPeakEquity.Cmp(s.Equity) < 0 {
		return e, "INVALID_SNAPSHOT"
	}
	assetOver := false
	for symbol, m := range s.Positions {
		allowed := symbol == "BTC/USD" || symbol == "ETH/USD" || symbol == "SOL/USD"
		if len(p.AllowedSymbols) > 0 {
			allowed = slices.Contains(p.AllowedSymbols, symbol)
		}
		if !allowed || !m.Price.Valid() || m.Price.Sign() <= 0 || !m.Qty.Valid() || m.Qty.Sign() < 0 {
			return e, "INVALID_POSITION"
		}
		value := m.Price.Mul(m.Qty)
		e.gross = e.gross.Add(value)
		if symbol == "BTC/USD" || symbol == "ETH/USD" {
			e.cluster = e.cluster.Add(value)
		}
		if value.Cmp(p.MaxAssetWeight.Mul(s.Equity)) > 0 {
			assetOver = true
		}
	}
	btc, present := s.Positions["BTC/USD"]
	if !present && p.OwnerBTCFloor.Sign() == 0 {
		btc.Qty = money.Int(0)
	}
	if btc.Qty.Cmp(p.OwnerBTCFloor) < 0 {
		return e, "OWNER_BTC_FLOOR_PROTECTED"
	}
	if !e.gross.Valid() || !e.cluster.Valid() || e.gross.Add(s.Cash).Cmp(s.Equity) != 0 {
		return e, "INCONSISTENT_EQUITY"
	}
	if assetOver {
		e.breaches = append(e.breaches, "MAX_ASSET_WEIGHT")
	}
	if e.cluster.Cmp(p.MaxClusterWeight.Mul(s.Equity)) > 0 {
		e.breaches = append(e.breaches, "MAX_CLUSTER_WEIGHT")
	}
	if e.gross.Cmp(p.MaxGrossExposure.Mul(s.Equity)) > 0 {
		e.breaches = append(e.breaches, "MAX_GROSS_EXPOSURE")
	}
	if s.Cash.Cmp(p.MinCashReserve) < 0 {
		e.breaches = append(e.breaches, "MIN_CASH_RESERVE")
	}
	return e, ""
}

func deny(reason string) GovernorDecision {
	return GovernorDecision{Action: Block, ReasonCodes: []string{reason}}
}

// PostClose observes a bar even if no trade is planned.
func (g *Governor) PostClose(now time.Time, s GovernorSnapshot) GovernorDecision {
	return g.evaluate(now, s, nil)
}

func (g *Governor) PreTrade(now time.Time, s GovernorSnapshot, q SpotProposal) GovernorDecision {
	return g.evaluate(now, s, &q)
}

func (g *Governor) evaluate(now time.Time, s GovernorSnapshot, q *SpotProposal) GovernorDecision {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.policy
	e, reason := p.inspect(now, s)
	if s.Bar < g.lastBar || s.AsOf.Before(g.lastTime) || (s.Bar > g.lastBar && s.AsOf.Equal(g.lastTime)) {
		return deny("OUT_OF_ORDER_SNAPSHOT")
	}
	// A newer observation supersedes old inventory even when its balances
	// fail validation. Never advance the watermark on a future timestamp.
	if !s.AsOf.IsZero() && !s.AsOf.After(now) {
		g.lastBar, g.lastTime = s.Bar, s.AsOf
	}
	if reason != "" {
		return deny(reason)
	}
	var loss []string
	if exceedsLoss(s.DayOpenEquity, s.Equity, p.MaxDailyLossBPS) {
		loss = append(loss, "DAILY_LOSS")
	}
	if exceedsLoss(s.RollingPeakEquity, s.Equity, p.MaxRollingDrawdownBPS) {
		loss = append(loss, "ROLLING_DRAWDOWN")
	}
	if len(loss) > 0 {
		g.tripped, g.tripBar = true, s.Bar
	} else if g.tripped && s.Bar-g.tripBar >= p.CooldownBars && len(e.breaches) == 0 {
		g.tripped = false
	}
	// A loss observation latches even on a sale. Only a validated long
	// reduction may bypass the latch and existing concentration breaches.
	if q != nil {
		m, ok := s.Positions[q.Symbol]
		if !ok || !q.Qty.Valid() || q.Qty.Sign() <= 0 || (q.Side != "BUY" && q.Side != "SELL") {
			return deny("INVALID_PROPOSAL")
		}
		if q.Side == "SELL" {
			remaining := m.Qty.Sub(q.Qty)
			if q.Symbol == "BTC/USD" && remaining.Cmp(p.OwnerBTCFloor) < 0 {
				return deny("OWNER_BTC_FLOOR_PROTECTED")
			}
			if remaining.Sign() < 0 || !remaining.Valid() || !s.Cash.Add(q.Qty.Mul(m.Price)).Valid() {
				return deny("INVALID_SALE")
			}
			return GovernorDecision{Action: Allow, ApprovedQty: q.Qty, ReasonCodes: append(loss, "RISK_REDUCING_SELL")}
		}
	}
	if len(loss) > 0 {
		return GovernorDecision{Action: TripBreaker, ReasonCodes: loss}
	}
	if g.tripped {
		return deny("BREAKER_ACTIVE")
	}
	if len(e.breaches) > 0 {
		return GovernorDecision{Action: Block, ReasonCodes: e.breaches}
	}
	if q == nil {
		return GovernorDecision{Action: Allow}
	}
	return p.sizeBuy(s, e, *q)
}

func exceedsLoss(start, current, limit money.Decimal) bool {
	return start.Sub(current).Mul(money.Int(10000)).Cmp(start.Mul(limit)) > 0
}

func (p GovernorPolicy) sizeBuy(s GovernorSnapshot, e envelope, q SpotProposal) GovernorDecision {
	m := s.Positions[q.Symbol]
	available := q.Qty.Mul(m.Price)
	var reasons []string
	constrain := func(room money.Decimal, reason string) {
		switch room.Cmp(available) {
		case -1:
			available = room
			reasons = []string{reason}
		case 0:
			if len(reasons) > 0 {
				reasons = append(reasons, reason)
			}
		}
	}
	constrain(p.MaxAssetWeight.Mul(s.Equity).Sub(m.Qty.Mul(m.Price)), "MAX_ASSET_WEIGHT")
	if q.Symbol == "BTC/USD" || q.Symbol == "ETH/USD" {
		constrain(p.MaxClusterWeight.Mul(s.Equity).Sub(e.cluster), "MAX_CLUSTER_WEIGHT")
	}
	constrain(p.MaxGrossExposure.Mul(s.Equity).Sub(e.gross), "MAX_GROSS_EXPOSURE")
	constrain(s.Cash.Sub(p.MinCashReserve), "MIN_CASH_RESERVE")
	if available.Sign() <= 0 {
		return GovernorDecision{Action: Block, ReasonCodes: reasons}
	}
	qty := available.Quo(m.Price)
	if !qty.Valid() || !m.Qty.Add(qty).Valid() || !s.Cash.Sub(available).Valid() {
		return deny("INVALID_BUY")
	}
	action := Allow
	if len(reasons) > 0 {
		action = ScaleDown
	}
	return GovernorDecision{Action: action, ApprovedQty: qty, ReasonCodes: reasons}
}

type GovernorStress struct {
	ShockBPS, StressedEquity, DrawdownBPS money.Decimal
	ReserveSurvives                       bool
}

// EvaluateStress shocks every spot mark together, leaving cash unchanged.
// Drawdown is measured from current equity. This does not advance the latch.
func (g *Governor) EvaluateStress(now time.Time, s GovernorSnapshot) ([]GovernorStress, error) {
	e, reason := g.policy.inspect(now, s)
	if reason != "" {
		return nil, errors.New(reason)
	}
	var results []GovernorStress
	for _, bps := range []int64{-2000, -4000, -6000} {
		shock := money.Int(bps)
		change := e.gross.Mul(shock)
		equity := s.Equity.Add(change.Quo(money.Int(10000)))
		drawdown := change.Abs().Quo(s.Equity)
		if !equity.Valid() || !drawdown.Valid() {
			return nil, errors.New("invalid stress result")
		}
		results = append(results, GovernorStress{shock, equity, drawdown, s.Cash.Cmp(g.policy.MinCashReserve) >= 0})
	}
	return results, nil
}
