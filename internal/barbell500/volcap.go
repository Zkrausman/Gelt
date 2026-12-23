package barbell500

import "gelt/internal/money"

// ReplayWithVolCap requires crypto entries to have a trailing 20-day
// population standard deviation of daily simple returns strictly below 4%.
// Breaker mode, exits and ETF decisions follow ReplayWithMode.
func ReplayWithVolCap(etf, crypto Tape, mode Mode) (Result, error) {
	return replay(etf, crypto, mode, true)
}

// quiet uses only closes completed before open i. Decimal retains exact
// rational quotients, so comparing squared quantities needs no rounding.
func quiet(rows []bar, i int) bool {
	const days = 20
	if i < days+1 || i > len(rows) {
		return false
	}
	window := rows[i-days-1 : i]
	var previous, sum, squares money.Decimal
	for j, row := range window {
		if !row.close.Valid() || row.close.Sign() <= 0 {
			return false
		}
		if j > 0 {
			r := row.close.Quo(previous).Sub(one)
			sum = sum.Add(r)
			squares = squares.Add(r.Mul(r))
		}
		previous = row.close
	}
	limit := money.Int(days * 4).Quo(money.Int(100))
	return money.Int(days).Mul(squares).Sub(sum.Mul(sum)).Cmp(limit.Mul(limit)) < 0
}
