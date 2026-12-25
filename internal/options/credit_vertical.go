package options

import (
	"time"

	"gelt/internal/money"
)

// CreditReplay follows one synthetic, standard 100-share vertical. The
// entry premium is segregated until close and cannot fund the reservation.
type CreditReplay struct {
	Kind                 string        `json:"kind"`
	Status               string        `json:"status"`
	Tier3Locked          bool          `json:"tier3_locked"`
	Route                string        `json:"route"`
	OptionsLiveUnlockUSD string        `json:"options_live_unlock_usd"`
	CloseDTE             int           `json:"close_dte"`
	InitialCash          money.Decimal `json:"initial_cash_usd"`
	RiskCap              money.Decimal `json:"risk_cap_usd"`
	Marks                []CreditMark  `json:"marks"`
}

type CreditMark struct {
	Name string     `json:"snapshot"`
	At   time.Time  `json:"at"`
	Book CreditBook `json:"book"`
}

// Cash is total cash after actual fees. FreeCash excludes the full original
// commitment and any open premium. Basis is negative for a credit position.
// NaturalClose is a mark until Remaining reaches zero.
type CreditBook struct {
	Short                string        `json:"short"`
	Long                 string        `json:"long"`
	Remaining            int           `json:"remaining"`
	Width                money.Decimal `json:"width_usd"`
	NetCredit            money.Decimal `json:"net_credit_usd"`
	NaturalClose         money.Decimal `json:"natural_close_usd"`
	GrossWidthCollateral money.Decimal `json:"gross_width_collateral_usd"`
	NetRisk              money.Decimal `json:"net_risk_usd"`
	FreeCash             money.Decimal `json:"free_cash_usd"`
	Cash                 money.Decimal `json:"cash_usd"`
	Basis                money.Decimal `json:"basis_usd"`
	Fees                 money.Decimal `json:"fees_usd"`
	Realized             money.Decimal `json:"realized_usd"`
	Unrealized           money.Decimal `json:"unrealized_usd"`
	Equity               money.Decimal `json:"equity_usd"`
}

// ReplayCreditSnapshots requires consecutive UTC dates. A failed observation
// returns an error and the last verified prefix for diagnostics only. No
// missing price, assignment or unexecutable exit can release collateral.
func (terms ContractTerms) ReplayCreditSnapshots(records []Snapshot, root string, spot, cash, fee money.Decimal, closeDTE int) (CreditReplay, error) {
	if len(records) < 2 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 ||
		!spot.Valid() || spot.Sign() <= 0 || !cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 {
		return CreditReplay{}, errFixture
	}
	result := CreditReplay{
		Kind: "credit", Status: "NOT_QUALIFIED", Tier3Locked: true,
		Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
		CloseDTE: closeDTE, InitialCash: cash, RiskCap: money.Int(250),
	}
	if cash.Cmp(result.RiskCap) < 0 {
		result.RiskCap = cash
	}
	var book CreditBook
	var expiry, nextDay time.Time
	remainingBytes := 128 << 20
	for i, record := range records {
		day := record.At.Truncate(24 * time.Hour)
		if i > 0 && !day.Equal(nextDay) || len(record.Data) > remainingBytes {
			return result, errFixture
		}
		nextDay = day.AddDate(0, 0, 1)
		remainingBytes -= len(record.Data)
		legs, err := decodeSnapshot(record)
		if err != nil {
			return result, err
		}
		if i == 0 {
			book, expiry, err = terms.creditEntry(legs, root, day, result, fee)
			if err != nil {
				return result, err
			}
		}
		if book.Remaining != 0 {
			due := !expiry.After(day.AddDate(0, 0, closeDTE)) || i == len(records)-1
			if err := terms.markCredit(&book, legs, fee, due); err != nil {
				return result, err
			}
		}
		if !book.conserved(cash, result.RiskCap, fee) {
			return result, errFixture
		}
		result.Marks = append(result.Marks, CreditMark{record.Name, record.At, book})
	}
	return result, nil
}

// decodeSnapshot guarantees unique ascending compact symbols. Examine
// neighbors before filtering terms, so a rejected strike never creates a pair.
func (terms ContractTerms) creditEntry(legs []leg, root string, day time.Time, r CreditReplay, fee money.Decimal) (CreditBook, time.Time, error) {
	allFees := fee.Mul(money.Int(4))
	for i := 1; i < len(legs); i++ {
		lower, upper := legs[i-1], legs[i]
		if lower.Root != root || upper.Root != root || lower.Right != upper.Right || lower.Expiry != upper.Expiry ||
			!entryExpiry(lower.Expiry, day) || !lower.Expiry.After(day.AddDate(0, 0, r.CloseDTE)) ||
			!terms.standard[lower.OCC] || !terms.standard[upper.OCC] {
			continue
		}
		short, long := lower, upper // bear call
		if lower.Right == "P" {
			short, long = upper, lower // bull put
		}
		width := upper.Strike.Sub(lower.Strike).Mul(money.Int(100))
		credit := short.Bid.Sub(long.Ask).Mul(money.Int(100))
		gross := width.Add(allFees)
		if width.Sign() <= 0 || credit.Sign() <= 0 || credit.Cmp(width) >= 0 || !gross.Valid() || gross.Cmp(r.RiskCap) > 0 {
			continue
		}
		entryFees := fee.Mul(money.Int(2))
		return CreditBook{
			Short: short.OCC, Long: long.OCC, Remaining: 1, Width: width, NetCredit: credit,
			GrossWidthCollateral: gross, NetRisk: gross.Sub(credit), FreeCash: r.InitialCash.Sub(gross),
			Cash: r.InitialCash.Add(credit).Sub(entryFees), Basis: money.Int(0).Sub(credit),
			Fees: entryFees, Realized: money.Int(0).Sub(entryFees),
		}, short.Expiry, nil
	}
	return CreditBook{}, time.Time{}, errFixture
}

// Only the original short ask and protective bid can price a paired close.
// Like the debit replay, refuse out-of-width execution. A wide market can
// still mark above intrinsic width. Never truncate it to a synthetic fill.
func (terms ContractTerms) markCredit(b *CreditBook, legs []leg, fee money.Decimal, due bool) error {
	var shortAsk, longBid money.Decimal
	for _, l := range legs {
		switch l.OCC {
		case b.Short:
			shortAsk = l.Ask
		case b.Long:
			longBid = l.Bid
		}
	}
	if !terms.standard[b.Short] || !terms.standard[b.Long] || shortAsk.Sign() <= 0 || longBid.Sign() <= 0 {
		return errFixture
	}
	cost := shortAsk.Sub(longBid).Mul(money.Int(100))
	if cost.Sign() < 0 || due && cost.Cmp(b.Width) > 0 {
		return errFixture
	}
	b.NaturalClose = cost
	if !due {
		b.Unrealized = b.NetCredit.Sub(cost)
		b.Equity = b.Cash.Sub(cost)
		return nil
	}
	exitFees := fee.Mul(money.Int(2))
	b.Cash = b.Cash.Sub(cost).Sub(exitFees)
	b.FreeCash = b.Cash
	b.Fees = b.Fees.Add(exitFees)
	b.Realized = b.Realized.Add(b.NetCredit).Sub(cost).Sub(exitFees)
	b.Equity = b.Cash
	b.Remaining = 0
	b.Basis, b.Unrealized = money.Decimal{}, money.Decimal{}
	b.GrossWidthCollateral, b.NetRisk = money.Decimal{}, money.Decimal{}
	return nil
}

func (b CreditBook) conserved(initial, capUSD, fee money.Decimal) bool {
	if !b.Cash.Valid() || b.Cash.Sign() < 0 || !b.FreeCash.Valid() || b.FreeCash.Sign() < 0 ||
		!b.Fees.Valid() || !b.Realized.Valid() || !b.Unrealized.Valid() || !b.Equity.Valid() ||
		b.Cash.Add(b.Basis) != initial.Add(b.Realized) || b.Equity != initial.Add(b.Realized).Add(b.Unrealized) {
		return false
	}
	allFees := fee.Mul(money.Int(4))
	if b.Remaining == 0 {
		return b.GrossWidthCollateral.IsZero() && b.NetRisk.IsZero() && b.FreeCash == b.Cash &&
			b.Basis.IsZero() && b.Unrealized.IsZero() && b.Fees == allFees &&
			b.Realized == b.NetCredit.Sub(b.NaturalClose).Sub(allFees)
	}
	return b.Remaining == 1 && b.Fees == fee.Mul(money.Int(2)) && b.Realized.Add(b.Fees).IsZero() &&
		b.Basis.Add(b.NetCredit).IsZero() && b.Equity == b.Cash.Sub(b.NaturalClose) &&
		b.GrossWidthCollateral == b.Width.Add(allFees) && b.GrossWidthCollateral.Cmp(capUSD) <= 0 &&
		b.FreeCash.Add(b.GrossWidthCollateral) == initial && b.NetRisk == b.GrossWidthCollateral.Sub(b.NetCredit) &&
		b.NetRisk.Sign() > 0 && b.NetRisk.Cmp(capUSD) <= 0
}
