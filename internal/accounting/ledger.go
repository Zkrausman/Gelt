// Package accounting replays ordered synthetic USD fills and audits snapshots.
// Holding and re-entry tags are informational. They do not change basis.
package accounting

import (
	"errors"
	"regexp"
	"slices"
	"time"

	"gelt/internal/money"
)

type Method string

const (
	FIFO       Method = "FIFO"
	HIFO       Method = "HIFO"
	SpecificID Method = "Specific-ID"
)

// Selection identifies an exact quantity from one acquisition.
type Selection struct {
	LotID    string
	Quantity money.Decimal
}

// Fill uses a unique execution ID. A buy's ID becomes its permanent lot ID.
// Price is USD per unit. Fee is the total USD charge for the execution.
// Only sales specify Method, and only SpecificID supplies Selections.
type Fill struct {
	ID, Asset, Side      string
	At                   time.Time
	Quantity, Price, Fee money.Decimal
	Method               Method
	Selections           []Selection
}

type Lot struct {
	ID              string
	Acquired        time.Time
	Quantity, Basis money.Decimal
}

// Match represents one disposal fragment. Proceeds are net of SaleFee.
type Match struct {
	LotID, SaleID                           string
	Acquired, Sold                          time.Time
	Quantity, Basis, SaleFee, Proceeds, PnL money.Decimal
	Holding                                 string
	Reentry                                 bool
}

// Period uses a UTC date or year. Losses are signed. Fees include buys.
type Period struct {
	Key                           string
	Gains, Losses, Realized, Fees money.Decimal
}

type Report struct {
	Asset                                                     string
	Open                                                      []Lot
	Matches                                                   []Match
	Daily, Annual                                             []Period
	Position, OpenBasis, Realized, Unrealized, TotalPnL, Fees money.Decimal
}

var (
	assetName    = regexp.MustCompile(`^[A-Z0-9]{1,16}(/USD)?$`)
	errFill      = errors.New("invalid or unordered accounting fill")
	errSelect    = errors.New("invalid lot selection or insufficient quantity")
	errReconcile = errors.New("accounting reconciliation failed")
)

func valid(values ...money.Decimal) bool {
	for _, v := range values {
		if !v.Valid() {
			return false
		}
	}
	return true
}

// cashFlow is the signed USD movement for one execution, including its
// fee exactly once regardless of how many lots the execution touches.
func (f Fill) cashFlow() (money.Decimal, error) {
	if !valid(f.Quantity, f.Price, f.Fee) || f.Quantity.Sign() <= 0 || f.Price.Sign() <= 0 || f.Fee.Sign() < 0 {
		return money.Decimal{}, errFill
	}
	gross := f.Quantity.Mul(f.Price)
	switch f.Side {
	case "buy":
		gross = money.Int(0).Sub(gross)
	case "sell":
	default:
		return money.Decimal{}, errFill
	}
	net := gross.Sub(f.Fee)
	if !valid(gross, net) {
		return money.Decimal{}, errFill
	}
	return net, nil
}

// Reconcile compares the detail rows and reported totals with independent
// book values at the same USD mark. No display rounding or tolerance applies.
func (r Report) Reconcile(bookPosition, bookTotalPnL money.Decimal) error {
	var qty, basis, pnl money.Decimal
	for _, lot := range r.Open {
		if !valid(lot.Quantity, lot.Basis) || lot.Quantity.Sign() <= 0 || lot.Basis.Sign() < 0 {
			return errReconcile
		}
		qty = qty.Add(lot.Quantity)
		basis = basis.Add(lot.Basis)
	}
	for _, m := range r.Matches {
		if !valid(m.PnL, m.Proceeds, m.Basis) || m.Proceeds.Sub(m.Basis) != m.PnL {
			return errReconcile
		}
		pnl = pnl.Add(m.PnL)
	}
	if !valid(bookPosition, bookTotalPnL, r.Position, r.OpenBasis, r.Realized, r.Unrealized, r.TotalPnL, r.Fees) ||
		qty != r.Position || qty != bookPosition || basis != r.OpenBasis || pnl != r.Realized ||
		pnl.Add(r.Unrealized) != r.TotalPnL || r.TotalPnL != bookTotalPnL {
		return errReconcile
	}
	return nil
}

// Replay starts flat. Fills must be chronological with input order breaking
// timestamp ties. A positive window marks losses with another purchase within
// that duration on either side. Prior purchases must remain open after the
// entire sale. Zero disables the marker.
func Replay(asset string, fills []Fill, mark money.Decimal, window time.Duration) (Report, error) {
	if !assetName.MatchString(asset) || !mark.Valid() || mark.Sign() < 0 || window < 0 {
		return Report{}, errFill
	}
	r := Report{Asset: asset}
	var position, cash money.Decimal
	var last time.Time
	seen := make(map[string]bool)
	pending := 0
	for _, f := range fills {
		f.At = f.At.UTC()
		flow, err := f.cashFlow()
		if err != nil || f.Asset != asset || f.ID == "" || seen[f.ID] || f.At.IsZero() || f.At.Before(last) || f.At.Year() < 1 || f.At.Year() > 9999 {
			return Report{}, errFill
		}
		seen[f.ID] = true
		last = f.At
		cash = cash.Add(flow)
		before := r.Realized
		var gains, losses money.Decimal
		switch f.Side {
		case "buy":
			if f.Method != "" || len(f.Selections) != 0 {
				return Report{}, errFill
			}
			basis := flow.Abs()
			r.Open = append(r.Open, Lot{f.ID, f.At, f.Quantity, basis})
			position = position.Add(f.Quantity)
			if window > 0 {
				for i := pending; i < len(r.Matches); i++ {
					m := &r.Matches[i]
					m.Reentry = m.Reentry || (m.PnL.Sign() < 0 && !f.At.After(m.Sold.Add(window)))
				}
				pending = len(r.Matches)
			}
		case "sell":
			selected, err := selectLots(r.Open, f)
			if err != nil {
				return Report{}, err
			}
			firstMatch := len(r.Matches)
			for _, take := range selected {
				l := &r.Open[take.index]
				basis := l.Basis.Mul(take.qty).Quo(l.Quantity)
				fee := f.Fee.Mul(take.qty).Quo(f.Quantity)
				net := take.qty.Mul(f.Price).Sub(fee)
				pnl := net.Sub(basis)
				if !valid(basis, fee, net, pnl) {
					return Report{}, errFill
				}
				holding := "short"
				if f.At.After(l.Acquired.AddDate(1, 0, 0)) {
					holding = "long"
				}
				r.Matches = append(r.Matches, Match{l.ID, f.ID, l.Acquired, f.At, take.qty, basis, fee, net, pnl, holding, false})
				l.Quantity = l.Quantity.Sub(take.qty)
				l.Basis = l.Basis.Sub(basis)
				if !valid(l.Quantity, l.Basis) {
					return Report{}, errFill
				}
				if pnl.Sign() < 0 {
					losses = losses.Add(pnl)
				} else {
					gains = gains.Add(pnl)
				}
				r.Realized = r.Realized.Add(pnl)
			}
			r.Open = slices.DeleteFunc(r.Open, func(l Lot) bool { return l.Quantity.IsZero() })
			if window > 0 {
				// Open lots retain acquisition order. The newest other lot is
				// sufficient to test the inclusive lookback for each fragment.
				cutoff := f.At.Add(-window)
				for i := firstMatch; i < len(r.Matches); i++ {
					m := &r.Matches[i]
					j := len(r.Open) - 1
					if j >= 0 && r.Open[j].ID == m.LotID {
						j--
					}
					m.Reentry = m.PnL.Sign() < 0 && j >= 0 && !r.Open[j].Acquired.Before(cutoff)
				}
			}
			position = position.Sub(f.Quantity)
		default:
			return Report{}, errFill
		}
		r.Fees = r.Fees.Add(f.Fee)
		if !valid(position, cash, r.Fees, r.Realized) {
			return Report{}, errFill
		}
		for _, p := range []struct {
			rows *[]Period
			key  string
		}{{&r.Daily, f.At.Format(time.DateOnly)}, {&r.Annual, f.At.Format("2006")}} {
			rows := *p.rows
			if len(rows) == 0 || rows[len(rows)-1].Key != p.key {
				rows = append(rows, Period{Key: p.key})
			}
			row := &rows[len(rows)-1]
			row.Gains = row.Gains.Add(gains)
			row.Losses = row.Losses.Add(losses)
			row.Realized = row.Realized.Add(r.Realized.Sub(before))
			row.Fees = row.Fees.Add(f.Fee)
			if !valid(row.Gains, row.Losses, row.Realized, row.Fees) {
				return Report{}, errFill
			}
			*p.rows = rows
		}
	}
	for _, l := range r.Open {
		r.Position = r.Position.Add(l.Quantity)
		r.OpenBasis = r.OpenBasis.Add(l.Basis)
	}
	r.Unrealized = r.Position.Mul(mark).Sub(r.OpenBasis)
	r.TotalPnL = r.Realized.Add(r.Unrealized)
	if err := r.Reconcile(position, cash.Add(position.Mul(mark))); err != nil {
		return Report{}, err
	}
	return r, nil
}

type portion struct {
	index int
	qty   money.Decimal
}

func selectLots(lots []Lot, f Fill) ([]portion, error) {
	remaining := f.Quantity
	var out []portion
	if f.Method == SpecificID {
		available := make(map[string]int, len(lots))
		for i, l := range lots {
			available[l.ID] = i
		}
		for _, s := range f.Selections {
			i, ok := available[s.LotID]
			if !ok || !s.Quantity.Valid() || s.Quantity.Sign() <= 0 || s.Quantity.Cmp(lots[i].Quantity) > 0 {
				return nil, errSelect
			}
			delete(available, s.LotID)
			out = append(out, portion{i, s.Quantity})
			remaining = remaining.Sub(s.Quantity)
		}
	} else {
		if len(f.Selections) != 0 || (f.Method != FIFO && f.Method != HIFO) {
			return nil, errSelect
		}
		order := make([]int, len(lots))
		for i := range lots {
			order[i] = i
		}
		if f.Method == HIFO {
			slices.SortStableFunc(order, func(i, j int) int {
				a, b := lots[i], lots[j]
				return b.Basis.Mul(a.Quantity).Cmp(a.Basis.Mul(b.Quantity))
			})
		}
		for _, i := range order {
			qty := lots[i].Quantity
			if qty.Cmp(remaining) > 0 {
				qty = remaining
			}
			out = append(out, portion{i, qty})
			remaining = remaining.Sub(qty)
			if remaining.IsZero() {
				break
			}
		}
	}
	if !remaining.IsZero() {
		return nil, errSelect
	}
	return out, nil
}
