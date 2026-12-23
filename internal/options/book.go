// Package options replays one fully funded, synthetic long or debit vertical.
package options

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gelt/internal/money"
)

type Contract struct {
	Root, Right string
	Expiry      time.Time
	Strike      money.Decimal
}

var occ = regexp.MustCompile(`^([A-Z][A-Z0-9]{0,5})( *)([0-9]{6})([CP])([0-9]{8})$`)
var errFixture = errors.New("invalid shadow option fixture")

// ParseOCC accepts compact or six-column space-padded roots and 20YY dates.
func ParseOCC(s string) (Contract, error) {
	if len(s) > 21 {
		return Contract{}, errFixture
	}
	m := occ.FindStringSubmatch(s)
	if m == nil || m[2] != "" && len(m[1])+len(m[2]) != 6 {
		return Contract{}, errFixture
	}
	date, err := time.Parse("20060102", "20"+m[3])
	n, _ := strconv.ParseInt(m[5], 10, 64)
	if err != nil || n == 0 {
		return Contract{}, errFixture
	}
	return Contract{m[1], m[4], date, money.Int(n).Quo(money.Int(1000))}, nil
}

type Quote struct {
	OCC       string        `json:"occ"`
	Bid       money.Decimal `json:"bid"`
	Ask       money.Decimal `json:"ask"`
	Available int64         `json:"available"`
}
type Frame struct {
	At    time.Time `json:"at"`
	Long  Quote     `json:"long"`
	Short *Quote    `json:"short,omitempty"`
	Close bool      `json:"close,omitempty"`
}
type Tape struct {
	Cash      money.Decimal `json:"cash_usd"`
	Spot      money.Decimal `json:"entry_spot"`
	Fee       money.Decimal `json:"fee_per_leg_contract"`
	Contracts int64         `json:"contracts"`
	CloseDTE  int           `json:"close_dte"`
	Frames    []Frame       `json:"frames"`
}

type Book struct {
	Long, Short                                                     string
	Remaining                                                       int64
	ExitPending                                                     bool
	Debit, MaxLoss, Cash, Basis, Fees, Realized, Unrealized, Equity money.Decimal
}

func (q Quote) valid() bool {
	return q.Available >= 0 && q.Bid.Valid() && q.Ask.Valid() && q.Bid.Sign() > 0 && q.Ask.Cmp(q.Bid) >= 0
}

func (c Contract) width(short Contract, spot money.Decimal) (money.Decimal, error) {
	delta := short.Strike.Sub(c.Strike)
	if c.Right == "P" {
		delta = c.Strike.Sub(short.Strike)
	}
	d1, d2 := c.Strike.Sub(spot).Abs(), short.Strike.Sub(spot).Abs()
	if c.Root != short.Root || c.Expiry != short.Expiry || c.Right != short.Right || delta.Sign() <= 0 ||
		!d1.Valid() || !d2.Valid() || d1.Cmp(d2) >= 0 {
		return money.Decimal{}, errFixture
	}
	return delta, nil
}

// Replay uses UTC calendar days. A missing exit fill leaves an outstanding
// obligation. No settlement or assignment is inferred from the passage of time.
func Replay(t Tape, asOf time.Time) (Book, error) {
	if len(t.Frames) == 0 || len(t.Frames) > 366 || t.CloseDTE < 2 || t.Contracts <= 0 || !t.Cash.Valid() || t.Cash.Sign() <= 0 ||
		!t.Spot.Valid() || t.Spot.Sign() <= 0 || !t.Fee.Valid() || t.Fee.Sign() < 0 || !t.Frames[len(t.Frames)-1].At.Equal(asOf) {
		return Book{}, errFixture
	}
	first := t.Frames[0]
	long, err := ParseOCC(first.Long.OCC)
	if err != nil || first.Close {
		return Book{}, errFixture
	}
	b := Book{Long: strings.ReplaceAll(first.Long.OCC, " ", ""), Remaining: t.Contracts, Cash: t.Cash}
	var width money.Decimal
	fee := t.Fee
	if first.Short != nil {
		short, e := ParseOCC(first.Short.OCC)
		if e != nil {
			return Book{}, e
		}
		width, err = long.width(short, t.Spot)
		if err != nil {
			return Book{}, err
		}
		b.Short = strings.ReplaceAll(first.Short.OCC, " ", "")
		fee = fee.Add(fee)
	}
	var last time.Time
	for i, f := range t.Frames {
		if f.At.Location() != time.UTC || !f.At.After(last) || !f.At.Before(long.Expiry) ||
			f.Long.OCC != first.Long.OCC || !f.Long.valid() || (f.Short == nil) != (first.Short == nil) {
			return Book{}, errFixture
		}
		last = f.At
		due := int(long.Expiry.Sub(f.At.Truncate(24*time.Hour))/(24*time.Hour)) <= t.CloseDTE
		entry, exit, available := f.Long.Ask, f.Long.Bid, f.Long.Available
		if f.Short != nil {
			if f.Short.OCC != first.Short.OCC || !f.Short.valid() {
				return Book{}, errFixture
			}
			entry = entry.Sub(f.Short.Bid)
			exit = exit.Sub(f.Short.Ask)
			available = min(available, f.Short.Available)
			if exit.Sign() < 0 || exit.Cmp(width) > 0 || i == 0 && entry.Cmp(width) >= 0 {
				return Book{}, errFixture
			}
		}
		mark := exit.Mul(money.Int(100))
		if !mark.Valid() {
			return Book{}, errFixture
		}
		// Keep validating the tape after liquidation without trading or remarking.
		if b.Remaining == 0 {
			continue
		}
		if i == 0 {
			if due || available < t.Contracts || entry.Sign() <= 0 {
				return Book{}, errFixture
			}
			b.Debit = entry.Mul(money.Int(100))
			b.MaxLoss = b.Debit.Mul(money.Int(t.Contracts))
			b.Fees = fee.Mul(money.Int(t.Contracts))
			b.Cash = b.Cash.Sub(b.MaxLoss).Sub(b.Fees)
			b.Realized = money.Int(0).Sub(b.Fees)
		} else if due || f.Close || b.ExitPending {
			n := min(b.Remaining, available)
			qty := money.Int(n)
			cost := fee.Mul(qty)
			b.Cash = b.Cash.Add(mark.Mul(qty)).Sub(cost)
			b.Fees = b.Fees.Add(cost)
			b.Realized = b.Realized.Add(mark.Sub(b.Debit).Mul(qty)).Sub(cost)
			b.Remaining -= n
			b.ExitPending = b.Remaining != 0
		}
		b.Basis = b.Debit.Mul(money.Int(b.Remaining))
		b.Unrealized = mark.Sub(b.Debit).Mul(money.Int(b.Remaining))
		b.Equity = b.Cash.Add(mark.Mul(money.Int(b.Remaining)))
		if b.Cash.Sign() < 0 || !fee.Valid() || !b.Debit.Valid() || !b.MaxLoss.Valid() || !b.Cash.Valid() || !b.Basis.Valid() || !b.Fees.Valid() ||
			!b.Realized.Valid() || !b.Unrealized.Valid() || !b.Equity.Valid() || b.Cash.Add(b.Basis) != t.Cash.Add(b.Realized) || b.Equity != t.Cash.Add(b.Realized).Add(b.Unrealized) {
			return Book{}, errFixture
		}
	}
	return b, nil
}
