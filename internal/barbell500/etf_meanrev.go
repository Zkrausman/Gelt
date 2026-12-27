package barbell500

import (
	"math/big"
	"time"

	"gelt/internal/money"
)

// ETFMeanReversion is an independent, offline two-window experiment.
// Each account starts flat with $225 tradable and $275 idle.
type ETFMeanReversion struct {
	Source        string             `json:"source"`
	Qualification string             `json:"qualification"`
	Route         string             `json:"route"`
	Tier3Locked   bool               `json:"tier3_locked"`
	Runs          []MeanReversionRun `json:"runs"`
}

type MeanReversionRun struct {
	First         string             `json:"first_open"`
	Last          string             `json:"last_open"`
	Sessions      int                `json:"sessions"`
	Stress        int64              `json:"stress"`
	MeanReversion MeanReversionStats `json:"mean_reversion"`
	LowVol        MeanReversionStats `json:"macro6_lowvol_60"`
	Correlation   *string            `json:"return_correlation"`
}

type MeanReversionStats struct {
	Net   money.Decimal `json:"net_return"`
	MaxDD money.Decimal `json:"max_dd"`
	Fees  money.Decimal `json:"cost_usd"`
	Trips int           `json:"trips"`
	Hard  int           `json:"hard_breaches"`
	Peak  int           `json:"peak_breaches"`
}

type dipPlan struct {
	symbol, control string
	budget          money.Decimal
}

// Simple RSI(2) <= 10, with a flat denominator ineligible. Rank by
// deepest three-session loss, then ascending symbol. i is the fill open.
func dipEntry(p panel, i int) dipPlan {
	var d dipPlan
	if i < 200 {
		return d
	}
	best := one
	for _, s := range funds {
		if s == "SPY" {
			continue
		}
		rows := p.rows[s][:i]
		last := rows[i-1].close
		ratio := last.Quo(rows[i-4].close)
		if ratio.Cmp(best) >= 0 {
			continue
		}
		var gains, moves, total money.Decimal
		for j := i - 2; j < i; j++ {
			change := rows[j].close.Sub(rows[j-1].close)
			moves = moves.Add(change.Abs())
			if change.Sign() > 0 {
				gains = gains.Add(change)
			}
		}
		if moves.IsZero() || gains.Mul(money.Int(10)).Cmp(moves) > 0 {
			continue
		}
		for _, r := range rows[i-200:] {
			total = total.Add(r.close)
		}
		if last.Mul(money.Int(200)).Cmp(total) <= 0 {
			continue
		}
		best, d.symbol = ratio, s
	}
	if d.symbol != "" {
		var closes []money.Decimal
		for _, r := range p.rows[d.symbol][i-21 : i] {
			closes = append(closes, r.close)
		}
		d.budget = dipBudget(invVariance(closes))
	}
	return d
}

// Largest fee-inclusive cent budget with annualized volatility <= 12%
// of $225. invVariance returns 400 times the daily population variance.
func dipBudget(v money.Decimal) money.Decimal {
	if v.Sign() <= 0 {
		return money.Decimal{}
	}
	lo, hi := int64(0), int64(22501)
	target := money.Int(2700 * 2700 * 400)
	for hi-lo > 1 {
		x := (lo + hi) / 2
		if v.Mul(money.Int(x*x*252)).Cmp(target) <= 0 {
			lo = x
		} else {
			hi = x
		}
	}
	return money.Int(lo).Quo(money.Int(100))
}

func recovered(rows []bar, i int) bool {
	return rows[i-1].close.Mul(money.Int(2)).Cmp(rows[i-2].close.Add(rows[i-3].close)) >= 0
}

// No resizing or same-open reentry after a dip exit. Control rotations
// can switch instruments at one open, as in the daily LowVol replay.
func dipStep(b *sleeve, i int, d dipPlan, control, last bool) error {
	before, fees := b.value(i), b.fees
	want, limit := d.symbol, d.budget
	if control {
		want, limit = d.control, capUSD
	} else if b.held != "" {
		want = b.held
		if i-b.entered >= 5 || recovered(b.rows[b.held], i) {
			want = ""
		}
	}
	if last {
		want = ""
	}
	if b.held != "" && want != b.held {
		gross := before.Sub(b.cash)
		if control {
			if err := (&spyFund{sleeve: b}).sellGross(i, gross); err != nil {
				return err
			}
		} else {
			// A gap can leave less than $10. Liquidate all fractional
			// shares at the observed open, regardless of entry floors.
			if i <= b.entered || gross.Sign() <= 0 {
				return errInvalid
			}
			cost := gross.Mul(b.sell)
			b.cash = before.Sub(cost)
			b.fees = b.fees.Add(cost)
			b.units, b.held = money.Decimal{}, ""
			b.sides++
		}
	}
	if b.held == "" && want != "" {
		invBuy(b, i, want, limit)
	}
	b.mark = b.value(i)
	if !b.mark.Valid() || !b.fees.Valid() || !b.units.Valid() || !b.cash.Valid() ||
		b.cash.Sign() < 0 || b.mark.Add(b.fees.Sub(fees)) != before || (b.held == "") != b.units.IsZero() {
		return errInvalid
	}
	return nil
}

// ReplayETFMeanReversion scores 2022 and 2023 through the last pinned
// pre-cutoff ETF session separately. Earlier closes only warm indicators.
func ReplayETFMeanReversion(t Tape) (ETFMeanReversion, error) {
	var zero ETFMeanReversion
	if t.Source != "macro" && t.Source != "synthetic" {
		return zero, errInvalid
	}
	p, err := parse(t, false)
	if err != nil {
		return zero, err
	}
	result := ETFMeanReversion{Source: t.Source, Qualification: "NOT_QUALIFIED", Tier3Locked: true, Route: Route}
	plans := make([]dipPlan, len(t.Sessions))
	for _, year := range []int{2022, 2023} {
		var indices []int
		for i, ts := range t.Sessions {
			y := time.Unix(ts, 0).UTC().Year()
			if y < year || year == 2022 && y > year {
				continue
			}
			indices = append(indices, i)
			plans[i] = dipEntry(p, i)
			plans[i].control = lowVolWinner(p, i)
		}
		for stress := int64(1); stress <= 3; stress++ {
			row, err := dipWindow(p, t.Sessions, indices, plans, stress)
			if err != nil {
				return zero, err
			}
			result.Runs = append(result.Runs, row)
		}
	}
	return result, nil
}

func dipWindow(p panel, sessions []int64, indices []int, plans []dipPlan, stress int64) (MeanReversionRun, error) {
	date := func(i int) string { return time.Unix(sessions[i], 0).UTC().Format(time.DateOnly) }
	r := MeanReversionRun{First: date(indices[0]), Last: date(indices[len(indices)-1]), Sessions: len(indices), Stress: stress}
	var returns [2][]money.Decimal
	for j, stats := range []*MeanReversionStats{&r.MeanReversion, &r.LowVol} {
		b := book(p, stress)
		initial := money.Int(500)
		a := audit{high: initial}
		previous := initial
		for k, i := range indices {
			if err := dipStep(b, i, plans[i], j == 1, k == len(indices)-1); err != nil {
				return r, err
			}
			equity := money.Int(275).Add(b.mark)
			if err := a.record(sessions[i], equity); err != nil {
				return r, err
			}
			returns[j] = append(returns[j], equity.Quo(previous).Sub(one))
			previous = equity
		}
		if b.held != "" || b.sides%2 != 0 {
			return r, errInvalid
		}
		*stats = MeanReversionStats{Net: a.Final.Quo(initial).Sub(one), MaxDD: a.MaxDD, Fees: b.fees, Trips: b.sides / 2, Hard: len(a.Hard), Peak: len(a.Peak)}
	}
	var err error
	r.Correlation, err = dipPearson(returns[0], returns[1])
	return r, err
}

// Pearson is invariant to independent positive rescaling of x and y.
// Combine halves over product denominators. Keeping integer sums avoids
// repeated GCDs on a full window of unrelated fractional equity returns.
type dipMoments struct {
	dx, dy, x, y, xx, yy, xy *big.Int
}

func dipProduct(a, b *big.Int) *big.Int { return new(big.Int).Mul(a, b) }

func dipTotals(x, y []money.Decimal) dipMoments {
	if len(x) == 1 {
		// Decimal.String is canonical for exact rational quotients.
		a, _ := new(big.Rat).SetString(x[0].String())
		b, _ := new(big.Rat).SetString(y[0].String())
		u, v := a.Num(), b.Num()
		return dipMoments{a.Denom(), b.Denom(), u, v, dipProduct(u, u), dipProduct(v, v), dipProduct(u, v)}
	}
	i := len(x) / 2
	l, r := dipTotals(x[:i], y[:i]), dipTotals(x[i:], y[i:])
	combine := func(a, b, left, right *big.Int) *big.Int {
		return new(big.Int).Add(dipProduct(a, right), dipProduct(b, left))
	}
	return dipMoments{
		dipProduct(l.dx, r.dx), dipProduct(l.dy, r.dy),
		combine(l.x, r.x, l.dx, r.dx), combine(l.y, r.y, l.dy, r.dy),
		combine(l.xx, r.xx, dipProduct(l.dx, l.dx), dipProduct(r.dx, r.dx)),
		combine(l.yy, r.yy, dipProduct(l.dy, l.dy), dipProduct(r.dy, r.dy)),
		combine(l.xy, r.xy, dipProduct(l.dx, l.dy), dipProduct(r.dx, r.dy)),
	}
}

func dipPearson(x, y []money.Decimal) (*string, error) {
	if len(x) != len(y) || len(x) < 2 {
		return nil, errInvalid
	}
	m := dipTotals(x, y)
	center := func(sum, a, b *big.Int) *big.Int {
		return new(big.Int).Sub(dipProduct(big.NewInt(int64(len(x))), sum), dipProduct(a, b))
	}
	xx, yy, xy := center(m.xx, m.x, m.x), center(m.yy, m.y, m.y), center(m.xy, m.x, m.y)
	if xx.Sign() == 0 || yy.Sign() == 0 {
		return nil, nil
	}
	// Integer square root only at display time. Truncate toward zero.
	n := dipProduct(dipProduct(xy, xy), big.NewInt(1_000_000_000_000_000_000))
	n.Sqrt(n.Quo(n, dipProduct(xx, yy)))
	if xy.Sign() < 0 {
		n.Neg(n)
	}
	s := new(big.Rat).SetFrac(n, big.NewInt(1_000_000_000)).FloatString(9)
	return &s, nil
}
