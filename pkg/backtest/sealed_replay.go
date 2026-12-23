package backtest

import (
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"gelt/pkg/rules"
)

func appendSeries(frames [][]rules.HourV5, symbol string, raw []byte, known []time.Time, start time.Time, step time.Duration) bool {
	var rows []struct {
		T             time.Time
		O, H, L, C, V json.Number
	}
	if !strictDossierJSON(raw, &rows) || len(rows) != len(frames) || len(known) != len(rows) {
		return false
	}
	for i, row := range rows {
		at := start.Add(time.Duration(i) * step)
		if row.T != at || known[i] != at.Add(step) {
			return false
		}
		var x [5]*big.Rat
		for j, n := range []json.Number{row.O, row.H, row.L, row.C, row.V} {
			// Bound exponent growth before exact parsing.
			if len(n) > 40 {
				return false
			}
			if k := strings.IndexAny(n.String(), "eE"); k >= 0 {
				exp, err := strconv.Atoi(n.String()[k+1:])
				if err != nil || exp < -32 || exp > 32 {
					return false
				}
			}
			v, ok := new(big.Rat).SetString(n.String())
			if !ok || v.Sign() < 0 {
				return false
			}
			x[j] = v
		}
		o, h, l, c := x[0], x[1], x[2], x[3]
		if l.Sign() == 0 || l.Cmp(o) > 0 || l.Cmp(c) > 0 || h.Cmp(o) < 0 || h.Cmp(c) < 0 {
			return false
		}
		frames[i] = append(frames[i], rules.HourV5{Symbol: symbol, TS: at, Known: known[i], Open: o, High: h, Low: l, Close: c})
	}
	return true
}

func (r sealedRule) targets(frames [][]rules.HourV5, first int) ([][]int, bool) {
	var out [][]int
	if first < 1 || first >= len(frames) {
		return nil, false
	}
	if r.warm == 0 {
		bars := make([]rules.HourV5, len(frames))
		for i, f := range frames {
			bars[i] = f[0]
		}
		// Only the position latch is used. Ignore Replay's example fill prices
		// and fees. The portfolio below charges the factory tier on each side.
		steps, err := r.hourly.Replay(bars, first, 5, nil, bars[len(bars)-1].Known)
		if err != nil {
			return nil, false
		}
		for _, s := range steps {
			w := 0
			if s.Long {
				w = 10000
			}
			out = append(out, []int{w})
		}
		return out, true
	}
	if first < r.warm {
		return nil, false
	}
	if r.v52 != nil {
		return r.targets52(frames, first)
	}
	state := r.allocation.NewState()
	for i := first - r.warm; i < len(frames)-1; i++ {
		prior := frames[i]
		if i == first-r.warm && i > 0 {
			// Seed the oldest true range with the preceding close, without
			// advancing the position latch into pre-holdout history.
			prior = slices.Clone(prior)
			for j, b := range prior {
				c := frames[i-1][j].Close
				if c.Cmp(b.High) > 0 {
					prior[j].High = c
				}
				if c.Cmp(b.Low) < 0 {
					prior[j].Low = c
				}
			}
		}
		a, err := state.Observe(prior, frames[i+1][0].TS)
		if err != nil {
			return nil, false
		}
		if i+1 >= first {
			w := make([]int, len(a))
			for j, row := range a {
				w[j] = row.Weight
			}
			out = append(out, w)
		}
	}
	return out, true
}

// Start with exactly the finite indicator history. Observe first becomes
// eligible on the close before the first scored open. By the first possible
// trailing stop, even the oldest ATR range has its previous close.
func (r sealedRule) targets52(frames [][]rules.HourV5, first int) ([][]int, bool) {
	state := r.v52.NewState()
	out := make([][]int, 0, len(frames)-first)
	for i := first - r.warm; i < len(frames)-1; i++ {
		if len(frames[i+1]) != len(r.symbols) {
			return nil, false
		}
		rows, err := state.Observe(frames[i], frames[i+1][0].TS)
		if err != nil {
			return nil, false
		}
		if i+1 < first {
			continue
		}
		// Observe emits lexical rows. Frame columns, costs and receipts
		// retain the compiled order, including the ordered ratio legs.
		weights := make([]int, len(r.symbols))
		for _, row := range rows {
			column := slices.Index(r.symbols, row.Symbol)
			if column < 0 || frames[i+1][column].Symbol != row.Symbol {
				return nil, false
			}
			weights[column] = row.Weight
		}
		out = append(out, weights)
	}
	return out, true
}

type SealedResult struct {
	FamilySHA256, HoldoutSHA256, Timeframe string
	Window                                 QualificationWindow
	Symbols                                []string
	CostBps                                []int
	// Each row is in Symbols order, starting at Window.Start.
	TargetsBps [][]int
	Scenarios  []SealedScenario
}

type SealedScenario struct {
	Multiplier              int
	Strategy, Cash, Passive SealedScore
}

type SealedScore struct {
	Sides                                   int
	NetUnits, MaxLossUnits, PeakAtLossUnits string
}

func (r sealedRule) score(q QualificationReceipt, p SealedPlan, frames [][]rules.HourV5, first int, initial int64) QualificationReceipt {
	q.Reason = "replay_unavailable"
	targets, ok := r.targets(frames, first)
	if !ok {
		return q
	}
	result := &SealedResult{FamilySHA256: p.FamilySHA256, HoldoutSHA256: p.HoldoutSHA256, Timeframe: r.frame, Window: p.Window, Symbols: r.symbols, TargetsBps: targets}
	for _, s := range r.symbols {
		bp := 50
		if s == "BTC/USD" || s == "ETH/USD" {
			bp = 25
		}
		result.CostBps = append(result.CostBps, bp)
	}
	breach := ""
	for stress := 1; stress <= 3; stress++ {
		strategy, valid := accountSealed(frames[first:], targets, result.CostBps, stress, initial)
		passive, control := accountSealed(frames[first:], nil, result.CostBps, stress, initial)
		if !valid || !control {
			return q
		}
		if strategy.Sides == 0 {
			q.Reason = "no_strategy_fills"
			return q
		}
		cash := SealedScore{NetUnits: "0", MaxLossUnits: "0", PeakAtLossUnits: strconv.FormatInt(initial, 10)}
		result.Scenarios = append(result.Scenarios, SealedScenario{stress, strategy, cash, passive})
		net, _ := strconv.ParseInt(strategy.NetUnits, 10, 64)
		loss, _ := strconv.ParseInt(strategy.MaxLossUnits, 10, 64)
		peak, _ := strconv.ParseInt(strategy.PeakAtLossUnits, 10, 64)
		if fundedRatioGreater(*p.MinNetReturnBps, 10000, net, initial) {
			breach = "net_return_below_minimum"
		}
		if fundedRatioGreater(loss, peak, *p.MaxDrawdownBps, 10000) {
			breach = "max_drawdown_exceeded"
		}
	}
	q.Sealed, q.ScoredBars = result, len(targets)
	q.Status, q.Reason = "PASS", "all_scenarios_within_limits"
	if breach != "" {
		q.Status, q.Reason = "FAIL", breach
	}
	return q
}

// Factory turnover and drift model. Charge each open's change from
// marked weights, then the last close's liquidation. A nil target is
// equal-weight buy-and-hold. Settle down to 1e-8 USD at each next open.
func accountSealed(frames [][]rules.HourV5, targets [][]int, costs []int, stress int, initial int64) (SealedScore, bool) {
	if len(frames) == 0 || len(costs) == 0 || targets != nil && len(targets) != len(frames) {
		return SealedScore{}, false
	}
	one := big.NewRat(1, 1)
	equity, peak, loss, atLoss := initial, initial, int64(0), initial
	drift := make([]big.Rat, len(costs))
	sides := 0
	for i, f := range frames {
		if len(f) != len(costs) {
			return SealedScore{}, false
		}
		var weights []int
		if targets != nil {
			if i >= len(targets) {
				return SealedScore{}, false
			}
			weights = targets[i]
			if len(weights) != len(f) {
				return SealedScore{}, false
			}
		}
		var next []rules.HourV5
		if i+1 < len(frames) {
			next = frames[i+1]
			if len(next) != len(f) {
				return SealedScore{}, false
			}
		}
		remaining := new(big.Rat).Set(one)
		gross, closeMark := new(big.Rat).Set(one), new(big.Rat).Set(one)
		for j, cost := range costs {
			b := f[j]
			w := new(big.Rat).Set(&drift[j])
			if weights != nil {
				w.SetFrac64(int64(weights[j]), 10000)
			} else if i == 0 {
				w.SetFrac64(1, int64(len(f)))
			}
			delta := new(big.Rat).Sub(w, &drift[j])
			if delta.Sign() != 0 {
				sides++
				rate := big.NewRat(int64(stress*cost), 10000)
				remaining.Sub(remaining, delta.Mul(delta.Abs(delta), rate))
			}
			mark := new(big.Rat).Mul(w, new(big.Rat).Quo(b.Close, b.Open))
			closeMark.Add(closeMark, new(big.Rat).Sub(mark, w))
			if next != nil {
				mark.Mul(w, new(big.Rat).Quo(next[j].Open, b.Open))
			}
			gross.Add(gross, new(big.Rat).Sub(mark, w))
			drift[j].Set(mark)
		}
		for j := range drift {
			drift[j].Quo(&drift[j], gross)
		}
		if next == nil {
			for j, cost := range costs {
				if drift[j].Sign() > 0 {
					sides++
					fee := new(big.Rat).Mul(&drift[j], big.NewRat(int64(stress*cost), 10000))
					closeMark.Sub(closeMark, new(big.Rat).Mul(fee, gross))
				}
			}
			gross.Set(closeMark)
		}
		capital := remaining.Mul(remaining, big.NewRat(equity, 1))
		settle := func(factor *big.Rat) int64 {
			x := new(big.Rat).Mul(capital, factor)
			units := new(big.Int).Quo(x.Num(), x.Denom())
			if !units.IsInt64() {
				return 0
			}
			return units.Int64()
		}
		closeUnits := settle(closeMark)
		equity = settle(gross)
		if closeUnits <= 0 || equity <= 0 {
			return SealedScore{}, false
		}
		peak = max(peak, closeUnits)
		if fundedRatioGreater(peak-closeUnits, peak, loss, atLoss) {
			loss, atLoss = peak-closeUnits, peak
		}
	}
	return SealedScore{sides, strconv.FormatInt(equity-initial, 10), strconv.FormatInt(loss, 10), strconv.FormatInt(atLoss, 10)}, true
}
