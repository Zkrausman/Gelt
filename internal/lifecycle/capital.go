package lifecycle

import (
	"gelt/internal/money"
)

// CapitalProfile is a synthetic risk envelope. It grants no execution rights.
type CapitalProfile struct {
	Equity        decimal `json:"starting_equity_usd"`
	MaxFunded     int     `json:"max_funded_sleeves"`
	Halt          decimal `json:"account_drawdown_halt_usd"`
	OptionsUnlock decimal `json:"options_live_unlock_usd"`
	Crypto        Block   `json:"crypto"`
	ETF           Block   `json:"etf"`
	MinSessions   int     `json:"min_hold_sessions"`
	MaxEmergency  int     `json:"max_emergency_daytrades_5d"`
}

type Block struct {
	VenueMin decimal `json:"venue_min_order_usd"`
	EntryMin decimal `json:"min_entry_notional_usd"`
	Deadband decimal `json:"rebalance_deadband_usd"`
}

func Small500() CapitalProfile {
	return CapitalProfile{
		Equity: money.Int(500), MaxFunded: 2, Halt: money.Int(425), OptionsUnlock: money.Int(2500),
		Crypto:      Block{money.Int(10), money.Int(150), money.Int(50)},
		ETF:         Block{money.Int(1), money.Int(100), money.Int(25)},
		MinSessions: 1, MaxEmergency: 2,
	}
}

// ReferenceEquity preserves the original unprofiled sizing fixture.
func (c *CapitalProfile) ReferenceEquity() decimal {
	if c == nil {
		return money.Int(1000)
	}
	return c.Equity
}

func (c CapitalProfile) ReserveUSD() decimal { return c.Equity.Mul(money.MustParse("0.10")) }

// The threshold only changes the refusal reason. Tier 3 is unconditional.
func (c CapitalProfile) OptionsLock(equity decimal) string {
	if equity.Cmp(c.OptionsUnlock) < 0 {
		return "OPTIONS_BELOW_UNLOCK"
	}
	return ErrTier3.Error()
}
