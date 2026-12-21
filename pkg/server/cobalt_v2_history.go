package server

import (
	"math"
	"math/big"
	"strconv"
	"time"
)

type historyView struct {
	Strategy, Symbol, Tier, Start, End string
	Chart                              benchmarkChart
	Regimes                            map[string]string
}
type returnWindow struct{ from, to time.Time }
type returnsByWindow struct {
	order  []returnWindow
	values map[returnWindow]float64
}

// Compare only returns measured over identical intervals. Aligning just
// the end date would compare different horizons across data gaps.
func historical(b *leaderboard) ([]historyView, [][]string) {
	var rows []historyView
	var returns []returnsByWindow
	for _, r := range b.Rows {
		if r.Status != "SCORED" {
			continue
		}
		v := historyView{r.Strategy, r.Symbol, r.Tier, r.Start, r.End, r.Chart, map[string]string{}}
		for _, g := range r.Regimes {
			v.Regimes[g.Regime] = g.Net.Percent() + " · n=" + strconv.Itoa(*g.Count)
		}
		rows = append(rows, v)
		series := returnsByWindow{values: map[returnWindow]float64{}}
		for i := 1; i < len(r.Curve); i++ {
			a, z := r.Curve[i-1], r.Curve[i]
			if a.Equity.value.Sign() <= 0 {
				continue
			}
			diff := new(big.Rat).Sub(z.Equity.value, a.Equity.value)
			ret, _ := diff.Quo(diff, a.Equity.value).Float64()
			k := returnWindow{a.instant.UTC(), z.instant.UTC()}
			series.order = append(series.order, k)
			series.values[k] = ret
		}
		returns = append(returns, series)
	}
	// Bound the quadratic matrix independently of chart count.
	if len(rows) > 32 {
		return rows, nil
	}
	matrix := make([][]string, len(rows))
	for i, a := range returns {
		matrix[i] = make([]string, len(rows))
		for j := 0; j <= i; j++ {
			value := pearson(a, returns[j])
			matrix[i][j], matrix[j][i] = value, value
		}
	}
	return rows, matrix
}

// Online centered sums avoid subtracting large nearly equal raw moments.
func pearson(a, b returnsByWindow) string {
	var n, mx, my, xx, yy, xy float64
	for _, k := range a.order {
		x := a.values[k]
		y, ok := b.values[k]
		if !ok {
			continue
		}
		n++
		dx, dy := x-mx, y-my
		mx += dx / n
		my += dy / n
		xx += dx * (x - mx)
		yy += dy * (y - my)
		xy += dx * (y - my)
	}
	if n < 2 || xx <= 0 || yy <= 0 {
		return "Unavailable"
	}
	v := xy / math.Sqrt(xx) / math.Sqrt(yy)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "Unavailable"
	}
	return strconv.FormatFloat(max(-1, min(1, v)), 'f', 2, 64)
}
