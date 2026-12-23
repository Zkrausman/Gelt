package books

import (
	"math/big"
	"time"

	"gelt/internal/money"
	"gelt/internal/simulation"
)

// Metrics track settled net equity on every exit, including partial exits.
// Only the final exit adds a sample. The input chain binds every execution.
type Metrics struct {
	Trips                          int
	LastClosed                     time.Time
	Net, Peak, Drawdown, MaxSlipBP int64
	Incomplete                     bool
	InputSHA256                    string
	Estimate                       simulation.SimulationResult
	ClosedNet                      int64
	TripNet                        []int64
}

func (m Metrics) breach(p Policy) string {
	switch {
	case m.Drawdown*10000 > p.MaxDrawdownBP*p.Capital:
		return "drawdown"
	case m.MaxSlipBP > p.MaxSlippageBP:
		return "slippage"
	case m.Trips >= p.MinTrips && m.ClosedNet*10000 < (p.ReferenceReturnBP-p.MaxDriftBP)*p.Capital:
		return "drift"
	case m.Trips >= p.MinTrips && m.ClosedNet*10000 < p.MinReturnBP*p.Capital:
		return "after-cost return"
	}
	return ""
}

// Compare each execution with its own completed decision close. Round
// adverse slippage up. Missing references never count as perfect fills.
func (m *Metrics) match(closePrice money.Decimal, side string, x Execution) {
	if !closePrice.Valid() || closePrice.Sign() <= 0 || x.Qty <= 0 {
		m.Incomplete = true
		return
	}
	// Use the decimal close as journaled to avoid rounding a boundary
	// fill into a breach. USD is in millionths and BTC in billionths.
	price, ok := new(big.Rat).SetString(closePrice.String())
	if !ok {
		m.Incomplete = true
		return
	}
	actual := big.NewRat(x.USD*1000, x.Qty)
	delta := new(big.Rat).Sub(actual, price)
	if side == "sell" {
		delta.Neg(delta)
	}
	if delta.Sign() <= 0 {
		return
	}
	delta.Quo(delta, price).Mul(delta, big.NewRat(10000, 1))
	if delta.Cmp(big.NewRat(10000, 1)) > 0 {
		m.MaxSlipBP = 10001
		return
	}
	whole, rem := new(big.Int).QuoRem(delta.Num(), delta.Denom(), new(big.Int))
	if rem.Sign() != 0 {
		whole.Add(whole, big.NewInt(1))
	}
	m.MaxSlipBP = max(m.MaxSlipBP, whole.Int64())
}

func (s *State) observe(b *Book, source string, slot time.Time, side string, fills []Execution, next Balance, at time.Time) {
	a := b.Allocation
	if a == nil || len(fills) == 0 {
		return
	}
	m := &a.Shadow
	if source == SyntheticPaper {
		m = &a.Paper
	}
	var d Decision
	for i := len(s.Decisions) - 1; i >= 0; i-- {
		v := s.Decisions[i]
		if v.Strategy == b.Approval.Strategy && v.Slot.Equal(slot) {
			d = v
			break
		}
	}
	for _, x := range fills {
		m.match(d.Close, side, x)
		if !a.active(x.At) {
			m.Incomplete = true
		}
	}
	if !a.active(at) {
		m.Incomplete = true
	}
	m.InputSHA256 = digest([]any{m.InputSHA256, source, d, side, fills, next, at})

	m.Net = next.Realized
	m.Peak = max(m.Peak, m.Net)
	m.Drawdown = max(m.Drawdown, m.Peak-m.Net)
	if side == "sell" && next.Qty == 0 {
		m.Trips++
		m.LastClosed = at
		m.TripNet = append(m.TripNet, m.Net-m.ClosedNet)
		m.ClosedNet = m.Net
		trades := make([]simulation.Trade, len(m.TripNet))
		for i, net := range m.TripNet {
			trades[i].PnLUSD = float64(net) / 1e6
		}
		m.Estimate = simulation.RunSimulation(trades, 1000, float64(a.Policy.Capital)/1e6)
	}
	if source == SyntheticPaper && a.Stage == Allocated {
		breach := m.breach(a.Policy)
		if breach != "" {
			// Fence before publishing settlement. Retain all unspent holds.
			s.transition(b, Paused, source, digest([]string{"risk", m.InputSHA256}), breach, at, *m)
		}
	}
}
