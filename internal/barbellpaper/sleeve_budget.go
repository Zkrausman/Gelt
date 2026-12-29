package barbellpaper

import (
	"encoding/json"
	"os"
	"strings"

	"gelt/internal/money"
)

// SleeveBudget is an independent, cumulative ledger as of one frozen account
// snapshot. Realized P&L and remaining basis exclude fees. Each fee is
// charged once in USD, including the execution value of fees paid in base.
type SleeveBudget struct {
	InitialUSD     string           `json:"initial_usd,omitempty"`
	RealizedPnLUSD string           `json:"realized_pnl_usd"`
	FeesPaidUSD    string           `json:"fees_paid_usd"`
	Positions      []SleevePosition `json:"positions"`
}

// SleevePosition records net strategy units and their total remaining basis.
// Marks and available inventory always come from the account, never this row.
type SleevePosition struct {
	Symbol       string `json:"symbol"`
	Qty          string `json:"qty"`
	CostBasisUSD string `json:"cost_basis_usd"`
}

// SleeveBalances are pre-decision values. Products of two finite decimals
// can need more than the 18 places supported by the order wire format.
type SleeveBalances struct {
	InitialUSD     string `json:"initial_usd"`
	RealizedPnLUSD string `json:"realized_pnl_usd"`
	FeesPaidUSD    string `json:"fees_paid_usd"`
	CostBasisUSD   string `json:"cost_basis_usd"`
	MarketValueUSD string `json:"market_value_usd"`
	VirtualCash    string `json:"virtual_cash"`
	VirtualEquity  string `json:"virtual_equity"`
}

type accountFixture struct {
	snapshot
	Budget *SleeveBudget `json:"sleeve_budget,omitempty"`
}

func dollars(d money.Decimal) string {
	_, fraction, _ := strings.Cut(d.String(), ".")
	return d.Fixed(max(2, len(fraction)))
}

func (b SleeveBudget) balances(s snapshot, book map[string]holding) (*SleeveBalances, error) {
	if b.InitialUSD == "" {
		b.InitialUSD = "500.00"
	}
	initial, ok := amount(b.InitialUSD, 2)
	realized, pnlOK := cashBalance(b.RealizedPnLUSD)
	fees, feeOK := cashBalance(b.FeesPaidUSD)
	if !ok || initial.Sign() <= 0 || initial.Cmp(money.Int(500)) > 0 || !pnlOK ||
		!feeOK || fees.Sign() < 0 || b.Positions == nil {
		return nil, errInput
	}

	// holdings already deducted the owner's units from both total and
	// available BTC. Match the entire remaining book in both directions.
	for _, row := range s.Positions {
		if row.Symbol == "BTC/USD" {
			qty, _ := positionAmount(row.Qty)
			if qty.Cmp(owner) < 0 {
				return nil, errInput
			}
		}
	}
	seen := make(map[string]bool)
	var basis, market money.Decimal
	for _, row := range b.Positions {
		h, found := book[row.Symbol]
		qty, valid := decimal(row.Qty)
		cost, priced := cashBalance(row.CostBasisUSD)
		if !found || seen[row.Symbol] || !valid || qty.IsZero() || qty != h.units || !priced || cost.Sign() <= 0 {
			return nil, errInput
		}
		seen[row.Symbol] = true
		basis = basis.Add(cost)
		market = market.Add(qty.Mul(h.price))
	}
	for symbol, h := range book {
		if !h.units.IsZero() && !seen[symbol] {
			return nil, errInput
		}
	}
	cash := initial.Add(realized).Sub(fees).Sub(basis)
	equity := cash.Add(market)
	if cash.Sign() < 0 || equity.Cmp(money.Int(1_000_000_000_000)) >= 0 {
		return nil, errInput
	}
	return &SleeveBalances{
		InitialUSD: b.InitialUSD, RealizedPnLUSD: b.RealizedPnLUSD, FeesPaidUSD: b.FeesPaidUSD,
		CostBasisUSD: dollars(basis), MarketValueUSD: dollars(market),
		VirtualCash: dollars(cash), VirtualEquity: dollars(equity),
	}, nil
}

// The journal replays planWith from its original receipt and raw account.
// Preserve the opening ledger in the cycle's digest-covered opaque metadata
// slot. The public planner ignores publisher episodes and the simulator
// discards them on input, just as legacy cycles discard them on save.
type openingLedger struct {
	Budget SleeveBudget `json:"sleeve_budget"`
}

func (a accountFixture) journalReceipt(f forward) (forward, error) {
	f.Episodes = nil
	if a.Budget != nil {
		data, err := json.Marshal(openingLedger{*a.Budget})
		if err != nil {
			return forward{}, errInput
		}
		f.Episodes = []json.RawMessage{data}
	}
	return f, nil
}

// Persist through the same locked, atomic v1 latch as an ordinary account.
// Its evidence is cents-only. Decide on the exact value first so a mark a
// fraction of a cent above $425 cannot round into a breach.
func (a accountFixture) plan(root *os.Root, latch *breakerLatch, f forward, c *collars) (Plan, error) {
	if a.Budget == nil {
		return latch.plan(root, f, a.snapshot, c)
	}
	p, err := planAccount(f, a.snapshot, !latch.At.IsZero(), c, a.Budget)
	if err != nil || !p.Breaker || !latch.At.IsZero() {
		return p, err
	}
	trigger := a.snapshot
	equity, _ := money.Parse(p.Sleeve.VirtualEquity)
	trigger.Equity = equity.Fixed(2)
	if _, err := latch.plan(root, f, trigger, c); err != nil {
		return Plan{}, err
	}
	return p, nil
}

// An unsettled cycle must conserve both books. The normal settlement path
// checks the entire account against the original fills and fees. Here the
// sleeve must show the same cash change, without any outside contribution.
func (a accountFixture) matchesOpening(prior cycle, current *SleeveBalances) bool {
	if len(prior.Orders) == 0 {
		return true
	}
	if (len(prior.Receipt.Episodes) == 0) != (current == nil) {
		return false
	}
	if current == nil || !prior.Confirmed.IsZero() && a.At.After(prior.Confirmed) {
		return true
	}
	opening, err := planWith(prior.Receipt, prior.Before, prior.Breaker, prior.Pricing)
	if err != nil || opening.Sleeve == nil || opening.Sleeve.InitialUSD != current.InitialUSD {
		return false
	}
	oldCash, _ := cashBalance(prior.Before.Cash)
	newCash, _ := cashBalance(a.Cash)
	oldVirtual, _ := cashBalance(opening.Sleeve.VirtualCash)
	newVirtual, _ := cashBalance(current.VirtualCash)
	oldFees, _ := cashBalance(opening.Sleeve.FeesPaidUSD)
	newFees, _ := cashBalance(current.FeesPaidUSD)
	return newFees.Cmp(oldFees) >= 0 && newCash.Sub(oldCash) == newVirtual.Sub(oldVirtual)
}
