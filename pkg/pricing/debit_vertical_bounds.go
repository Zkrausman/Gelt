package pricing

import (
	"regexp"
	"time"

	"gelt/internal/money"
)

// DebitVerticalLeg quotes one side per share. Quantity is signed in contracts.
// Expiry is a UTC calendar date (YYYY-MM-DD).
type DebitVerticalLeg struct {
	Root, Expiry         string
	Option               OptionType
	Quantity, Multiplier int64
	Strike, Bid, Ask     money.Decimal
}

// DebitVertical describes an offline entry. FeePerLeg is USD per contract
// per side, charged on each of the two opening and two closing legs.
type DebitVertical struct {
	Long, Short   DebitVerticalLeg
	EntryDate     string
	CloseDTE      int `json:"close_dte"`
	FeePerLeg     money.Decimal
	LiveAllocated bool `json:"live_allocated"`
}

// DebitVerticalBounds holds whole-position USD amounts except for BreakEven,
// which is the underlying price per share at zero round-trip intrinsic P&L.
type DebitVerticalBounds struct {
	Width, NaturalDebit      money.Decimal
	EntryFees, TotalFees     money.Decimal
	MaxLoss, MaxGain         money.Decimal
	RoundTripCost, BreakEven money.Decimal
	EntryDTE                 int
	CloseDTE                 int    `json:"close_dte"`
	LiveAllocated            bool   `json:"live_allocated"`
	Tier3Locked              bool   `json:"tier3_locked"`
	OptionsLiveUnlockUSD     string `json:"options_live_unlock_usd"`
	Route                    string `json:"route"`
}

// MustFlatten applies at the first observation at or below the threshold,
// or the last available observation if earlier. It never infers a fill.
func (b DebitVerticalBounds) MustFlatten(dte int, final bool) bool {
	return final || dte <= max(2, b.CloseDTE)
}

var verticalRoot = regexp.MustCompile("^[A-Z][A-Z0-9]{0,5}$")

func (leg DebitVerticalLeg) validQuote() bool {
	return leg.Strike.Valid() && leg.Strike.Sign() > 0 &&
		leg.Bid.Valid() && leg.Bid.Sign() > 0 &&
		leg.Ask.Valid() && leg.Ask.Cmp(leg.Bid) >= 0
}

// VerifyDebitVertical checks a fully covered call or put debit vertical.
// The intrinsic bounds are analytical only. An early close can differ.
func VerifyDebitVertical(v DebitVertical) (DebitVerticalBounds, error) {
	long, short := v.Long, v.Short
	if v.LiveAllocated {
		return DebitVerticalBounds{}, structureInputError("live allocation is locked")
	}
	if !verticalRoot.MatchString(long.Root) || long.Root != short.Root || long.Expiry != short.Expiry ||
		long.Option != short.Option || (long.Option != Call && long.Option != Put) ||
		long.Quantity <= 0 || long.Quantity > maxStructureSize || short.Quantity != -long.Quantity ||
		long.Multiplier <= 0 || long.Multiplier > maxStructureSize || long.Multiplier != short.Multiplier {
		return DebitVerticalBounds{}, structureInputError("expected matched, opposite vertical legs")
	}
	entry, entryErr := time.Parse(time.DateOnly, v.EntryDate)
	expiry, expiryErr := time.Parse(time.DateOnly, long.Expiry)
	dte := int(expiry.Sub(entry) / (24 * time.Hour))
	if entryErr != nil || expiryErr != nil || dte < 14 || dte > 45 || v.CloseDTE < 2 || v.CloseDTE >= dte {
		return DebitVerticalBounds{}, structureInputError("invalid entry or forced close window")
	}
	if !long.validQuote() || !short.validQuote() || !v.FeePerLeg.Valid() || v.FeePerLeg.Sign() < 0 {
		return DebitVerticalBounds{}, structureInputError("invalid strike, quote or leg fee")
	}

	width := short.Strike.Sub(long.Strike)
	if long.Option == Put {
		width = long.Strike.Sub(short.Strike)
	}
	debit := long.Ask.Sub(short.Bid)
	// A nonnegative natural close cannot exceed the debit with uncrossed quotes.
	if !width.Valid() || !debit.Valid() || debit.Sign() <= 0 || debit.Cmp(width) >= 0 || long.Bid.Cmp(short.Ask) < 0 {
		return DebitVerticalBounds{}, structureInputError("vertical outside natural price bounds")
	}

	shares := money.Int(long.Quantity * long.Multiplier)
	b := DebitVerticalBounds{
		Width: width.Mul(shares), NaturalDebit: debit.Mul(shares),
		EntryFees: v.FeePerLeg.Mul(money.Int(2 * long.Quantity)),
		EntryDTE:  dte, CloseDTE: v.CloseDTE,
		Tier3Locked: true, OptionsLiveUnlockUSD: "2500.00", Route: "ROUTE_SHADOW_ONLY",
	}
	b.TotalFees = b.EntryFees.Add(b.EntryFees)
	b.MaxLoss = b.NaturalDebit.Add(b.EntryFees)
	b.RoundTripCost = b.NaturalDebit.Add(b.TotalFees)
	b.MaxGain = b.Width.Sub(b.RoundTripCost)
	if b.MaxGain.Sign() <= 0 {
		return DebitVerticalBounds{}, structureInputError("fees consume maximum gain")
	}
	move := b.RoundTripCost.Quo(shares)
	if long.Option == Call {
		b.BreakEven = long.Strike.Add(move)
	} else {
		b.BreakEven = long.Strike.Sub(move)
	}
	for _, amount := range []money.Decimal{b.Width, b.NaturalDebit, b.EntryFees, b.TotalFees,
		b.MaxLoss, b.RoundTripCost, b.MaxGain, b.BreakEven} {
		if !amount.Valid() {
			return DebitVerticalBounds{}, structureInputError("vertical amount outside decimal range")
		}
	}
	return b, nil
}
