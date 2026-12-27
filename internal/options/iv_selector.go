package options

import (
	"time"

	"gelt/internal/money"
)

// VerticalComparison keeps the rolling controls unchanged. The optional
// sleeve is one independent trade across all requested roots per fee tier.
type VerticalComparison struct {
	StrategyComparison
	Selector *VerticalSelector `json:"vertical_selector,omitempty"`
}

type VerticalSelector struct {
	Cap        money.Decimal       `json:"cap_usd"`
	MaxDragBPS int                 `json:"max_drag_bps"`
	Selections []VerticalSelection `json:"fee_stress"`
}

type VerticalSelection struct {
	Multiplier int           `json:"fee_multiplier"`
	Kind       string        `json:"kind"`
	Long       string        `json:"long,omitempty"`
	Short      string        `json:"short,omitempty"`
	Drag       money.Decimal `json:"drag_bps"`
	Premium    money.Decimal `json:"premium_usd"`
	MaxLoss    money.Decimal `json:"max_loss_including_fees_usd"`
	Committed  money.Decimal `json:"committed_usd"`
	Fees       money.Decimal `json:"fees_usd"`
	Closed     string        `json:"closed_snapshot,omitempty"`
	Realized   money.Decimal `json:"realized_usd"`
}

type verticalCandidate struct {
	VerticalSelection
	expiry time.Time
	debit  portfolioSpread
	credit CreditBook
}

const verticalDragLimit = 150

// CompareWithSelector authenticates the entire series, terms and both
// calendars through the existing comparison. Only entry quotes participate
// in selection. A missing subsequent mark fails the entire observation.
func (terms ContractTerms) CompareWithSelector(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE, cooldown int) (VerticalComparison, error) {
	var zero VerticalComparison
	if len(terms.standard) == 0 {
		return zero, errFixture
	}
	base, err := terms.CompareStrategies(records, spots, roots, cash, fee, closeDTE, cooldown)
	if err != nil {
		return zero, err
	}
	selector := &VerticalSelector{Cap: money.Int(75), MaxDragBPS: verticalDragLimit}
	if cash.Cmp(selector.Cap) < 0 {
		selector.Cap = cash
	}
	legs, err := decodeSnapshot(records[0])
	if err != nil {
		return zero, err
	}
	for _, f := range base.FeeStress {
		pick := terms.pickVertical(legs, records[0].At, spots, selector.Cap, f.Fee, closeDTE)
		pick.Multiplier = f.Multiplier
		if pick.Kind != "NONE" {
			if err := terms.flattenVertical(&pick, records[1:], f.Fee, closeDTE); err != nil {
				return zero, err
			}
		}
		selector.Selections = append(selector.Selections, pick.VerticalSelection)
	}
	return VerticalComparison{StrategyComparison: base, Selector: selector}, nil
}

// Require the corpus audit's (ask-bid)/ask per leg AND the natural
// round-trip spread divided by the selected direction's entry premium.
func withinDrag(cost, base money.Decimal) bool {
	return cost.Sign() >= 0 && base.Sign() > 0 &&
		cost.Mul(money.Int(10000)).Cmp(base.Mul(money.Int(verticalDragLimit))) <= 0
}

func (terms ContractTerms) pickVertical(legs []leg, at time.Time, spots map[string]money.Decimal, capUSD, fee money.Decimal, closeDTE int) verticalCandidate {
	best := verticalCandidate{VerticalSelection: VerticalSelection{Kind: "NONE"}}
	day := at.Truncate(24 * time.Hour)
	fees := fee.Mul(money.Int(4))
	// Minimize fee-inclusive maximum loss. Ties keep collector order,
	// debit before credit. Never drop rows to create new neighbors.
	consider := func(c verticalCandidate, spread money.Decimal) {
		if c.Committed.Cmp(capUSD) > 0 || !withinDrag(spread, c.Premium) ||
			best.Kind != "NONE" && c.MaxLoss.Cmp(best.MaxLoss) >= 0 {
			return
		}
		c.Drag = spread.Mul(money.Int(10000)).Quo(c.Premium)
		c.Fees = fees
		best = c
	}
	for i := 1; i < len(legs); i++ {
		a, b := legs[i-1], legs[i]
		spot, ok := spots[a.Root]
		if !ok || a.Root != b.Root || a.Expiry != b.Expiry || a.Right != b.Right ||
			!terms.standard[a.OCC] || !terms.standard[b.OCC] || !entryExpiry(a.Expiry, day) ||
			!a.Expiry.After(day.AddDate(0, 0, closeDTE)) ||
			!withinDrag(a.Ask.Sub(a.Bid), a.Ask) || !withinDrag(b.Ask.Sub(b.Bid), b.Ask) {
			continue
		}
		spread := a.Ask.Sub(a.Bid).Add(b.Ask.Sub(b.Bid)).Mul(money.Int(100))
		pair := legs[i-1 : i+1]
		tape := Tape{Cash: capUSD, Fee: fee, Spot: spot, CloseDTE: closeDTE, Contracts: 1}
		if d := rollingEntry(tape, pair, a.Root, fees, at); d != nil {
			book := d.position.Book
			consider(verticalCandidate{VerticalSelection: VerticalSelection{
				Kind: "debit", Long: book.Long, Short: book.Short, Premium: book.Debit,
				MaxLoss: d.position.Allocated, Committed: d.position.Allocated}, debit: *d, expiry: a.Expiry}, spread)
		}
		// creditEntry reserves full strike width x 100 plus four fees.
		// Premium reduces net loss, never the cash reservation.
		config := CreditReplay{InitialCash: capUSD, RiskCap: capUSD, CloseDTE: closeDTE}
		if c, expiry, err := terms.creditEntry(pair, a.Root, day, config, fee); err == nil {
			consider(verticalCandidate{VerticalSelection: VerticalSelection{
				Kind: "credit", Long: c.Long, Short: c.Short, Premium: c.NetCredit,
				MaxLoss: c.NetRisk, Committed: c.GrossWidthCollateral}, credit: c, expiry: expiry}, spread)
		}
	}
	return best
}

func (terms ContractTerms) flattenVertical(pick *verticalCandidate, records []Snapshot, fee money.Decimal, closeDTE int) error {
	for i, r := range records {
		legs, err := decodeSnapshot(r)
		if err != nil {
			return err
		}
		last := i == len(records)-1
		due := last || !pick.expiry.After(r.At.Truncate(24*time.Hour).AddDate(0, 0, closeDTE))
		if pick.Kind == "debit" {
			if err := pick.debit.observe(legs, r.At, last); err != nil {
				return err
			}
			b := pick.debit.position.Book
			if due && b.Remaining == 0 && b.Fees == pick.Fees {
				pick.Closed, pick.Realized = r.Name, b.Realized
				return nil
			}
		} else {
			if err := terms.markCredit(&pick.credit, legs, fee, due); err != nil {
				return err
			}
			if due && pick.credit.Remaining == 0 && pick.credit.Fees == pick.Fees {
				pick.Closed, pick.Realized = r.Name, pick.credit.Realized
				return nil
			}
		}
		if due {
			return errFixture
		}
	}
	return errFixture
}
