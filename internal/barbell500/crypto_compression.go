//go:build legacy_batches

package barbell500

import (
	"errors"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"

	"gelt/internal/money"
)

type compressionRule string

const (
	compressionControl compressionRule = "control_volcap"
	squeezeBreakout    compressionRule = "vol_squeeze_breakout"
	trendBreakout      compressionRule = "trend200_breakout"
	dualConfirm        compressionRule = "dual_confirm_2bar"
)

var compressionRules = [4]compressionRule{compressionControl, squeezeBreakout, trendBreakout, dualConfirm}

// ErrCompressionParity means immediate liquidation or another discrepancy
// changed the fixed lowvol-capped-core reference. No comparison is emitted.
var ErrCompressionParity = errors.New("crypto control differs from fixed capped core")

type CompressionReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Split          string            `json:"split"`
	First          string            `json:"first_utc"`
	Last           string            `json:"last_utc"`
	Allocator      string            `json:"allocator"`
	Width          int               `json:"batch_width"`
	CumulativeDSR  *string           `json:"cumulative_dsr"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rows           []compressionRow  `json:"rows"`
}

type compressionRow struct {
	Venue          string               `json:"venue"`
	Stress         int64                `json:"stress"`
	ID             compressionRule      `json:"id"`
	Days           int                  `json:"observations"`
	RoundTrips     int                  `json:"crypto_round_trips"`
	Fees           money.WireDecimal    `json:"crypto_fees_usd"`
	ETFFees        money.WireDecimal    `json:"etf_fees_usd"`
	Net            money.WireDecimal    `json:"net_pct"`
	DD             money.WireDecimal    `json:"max_dd_pct"`
	Calmar         *money.WireDecimal   `json:"calmar"`
	Exact          map[string][2]string `json:"exact"`
	Trips          int                  `json:"breaker_trips"`
	Pearson        *string              `json:"dd_pearson_vs_control"`
	UnderwaterDays int                  `json:"control_drawdown_days"`
	Underwater     *string              `json:"dd_pearson_on_control_drawdown_days"`
	DSR            *string              `json:"batch_local_dsr"`
}

// Both samples end at the signal close. Population variance of n simple
// returns is (n*sum(r²)-sum(r)²)/n². Compare before any square root.
func compressed(rows []bar) bool {
	if len(rows) < 61 {
		return false
	}
	variance := func(n int) money.Decimal {
		window := rows[len(rows)-n-1:]
		var sum, squares money.Decimal
		for j, b := range window[1:] {
			r := b.close.Quo(window[j].close).Sub(one)
			sum = sum.Add(r)
			squares = squares.Add(r.Mul(r))
		}
		return money.Int(int64(n)).Mul(squares).Sub(sum.Mul(sum)).Quo(money.Int(int64(n * n)))
	}
	return variance(10).Mul(money.Int(16)).Cmp(variance(60).Mul(money.Int(9))) < 0
}

// Only completed closes are passed here. Both confirmation closes must
// exceed the same high, so the second need not exceed the first.
func (r compressionRule) score(rows []bar) money.Decimal {
	n := len(rows)
	k := n - 1
	if r == dualConfirm {
		k--
	}
	if k < 20 {
		return money.Decimal{}
	}
	var high money.Decimal
	for _, b := range rows[k-20 : k] {
		if b.close.Cmp(high) > 0 {
			high = b.close
		}
	}
	last := rows[n-1].close
	if last.Cmp(high) <= 0 || rows[k].close.Cmp(high) <= 0 {
		return money.Decimal{}
	}
	switch r {
	case squeezeBreakout:
		if !compressed(rows) {
			return money.Decimal{}
		}
	case trendBreakout:
		if n < 200 {
			return money.Decimal{}
		}
		var sum money.Decimal
		for _, b := range rows[n-200:] {
			sum = sum.Add(b.close)
		}
		if last.Mul(money.Int(200)).Cmp(sum) <= 0 {
			return money.Decimal{}
		}
	case dualConfirm:
		// Both closes cleared the original high above.
	case compressionControl:
		// The control uses the frozen pathPolicy chooser exclusively.
		return money.Decimal{}
	default:
		return money.Decimal{}
	}
	return last.Quo(high)
}

func (r compressionRule) choose(p pathPolicy, c panel, i int, held string) string {
	if r == compressionControl {
		return p.choose(c, i, held)
	}
	if held != "" {
		rows := c.rows[held][:i]
		for _, b := range rows[i-21 : i-1] {
			if rows[i-1].close.Cmp(b.close) >= 0 {
				return held
			}
		}
		return ""
	}
	best, score := "", one
	for _, symbol := range pair {
		if v := r.score(c.rows[symbol][:i]); v.Cmp(score) > 0 {
			best, score = symbol, v
		}
	}
	return best
}

// Fixed budgets permit an exact preview on value copies. Discard every
// proposed trade if fees would breach either threshold. A closed ETF
// retains its last mark until it can liquidate.
func compressionOpen(books invBooks, a *audit, ts int64, index [2]int, targets [2]string) error {
	breach := func(v money.Decimal) bool {
		return v.Cmp(money.Int(425)) <= 0 || v.Cmp(a.high.Mul(money.MustParse("0.85"))) <= 0
	}
	limits := invLimits{capUSD, capUSD}
	a.Halted = a.Halted || breach(books.equity(index))
	if !a.Halted && ts != end-day {
		left, right := *books[0], *books[1]
		projected := invBooks{&left, &right}
		if err := projected.execute(index, targets, limits, false); err != nil {
			return err
		}
		if breach(projected.equity(index)) {
			a.Halted = true
		} else {
			*books[0], *books[1] = left, right
		}
	}
	if a.Halted || ts == end-day {
		if err := books.execute(index, [2]string{}, limits, false); err != nil {
			return err
		}
	}
	if err := a.record(ts, books.equity(index)); err != nil {
		return err
	}
	a.Halted = a.Halted || a.hard || a.peak
	return nil
}

func (r compressionRule) replay(e, c panel, p pathPolicy, stress int64) ([]money.Decimal, Run, error) {
	books := invPair(e, c, stress)
	a := audit{Run: Run{Stress: stress}, high: money.Int(500)}
	marks := make([]money.Decimal, 0, len(c.index))
	for ts := int64(start); ts < end; ts += day {
		i := c.index[ts]
		j, open := e.index[ts]
		if !open {
			j = -1
		}
		var targets [2]string
		if !a.Halted && ts != end-day {
			if open {
				targets[0] = p.defense.symbols[j]
			}
			targets[1] = r.choose(p, c, i, books[1].held)
		}
		if err := compressionOpen(books, &a, ts, [2]int{j, i}, targets); err != nil {
			return nil, Run{}, err
		}
		marks = append(marks, a.Final)
	}
	for k, b := range books {
		if b.held != "" || !b.units.IsZero() || b.cash != b.mark || b.sides%2 != 0 {
			return nil, Run{}, errInvalid
		}
		a.Fees[k], a.Sides[k], a.Switches[k] = b.fees, b.sides, b.switches
	}
	if r == compressionControl {
		path, want, err := p.path(e, c, p.defense.symbols, nil, "fixed_25bp", EnforceBreaker, stress)
		if err != nil || !slices.Equal(marks, path) || a.Final != want.Final || a.MaxDD != want.MaxDD ||
			a.Sides != want.Sides || a.Switches != want.Switches || a.Fees != want.Fees || a.Halted != want.Halted ||
			!slices.Equal(a.Hard, want.Hard) || !slices.Equal(a.Peak, want.Peak) ||
			!maps.Equal(a.Flattened, want.Flattened) || a.Dust != want.Dust {
			return nil, Run{}, ErrCompressionParity
		}
	}
	return marks, a.Run, nil
}

// Batch 37's descriptive DSR with a fixed four-trial hurdle. A constant
// path has no score but still counts as one of the four trials.
func compressionDSR(ms [4]*crisisMoments, days int) [4]*string {
	var out [4]*string
	var mean, ss float64
	count := 0
	for _, m := range ms {
		if m != nil {
			count++
			d := m.sharpe - mean
			mean += d / float64(count)
			ss += d * (m.sharpe - mean)
		}
	}
	if days < 2 || count == 0 {
		return out
	}
	sigma := 1 / math.Sqrt(float64(days-1))
	if count > 1 {
		sigma = math.Max(sigma, math.Sqrt(ss/float64(count-1)))
	}
	const gamma = 0.5772156649015329
	const trials = float64(len(compressionRules))
	hurdle := sigma * math.Sqrt2 * ((1-gamma)*math.Erfcinv(2/trials) + gamma*math.Erfcinv(2/(math.E*trials)))
	for i, m := range ms {
		if m == nil {
			continue
		}
		v := 1 - m.skew*m.sharpe + (m.kurtosis-1)*m.sharpe*m.sharpe/4
		if v > 0 {
			z := (m.sharpe - hurdle) * math.Sqrt(float64(days-1)/v)
			score := math.Erfc(-z/math.Sqrt2) / 2
			if !math.IsNaN(score) {
				s := strconv.FormatFloat(score, 'f', 9, 64)
				out[i] = &s
			}
		}
	}
	return out
}

// Keep base-10 fields usable by JSON consumers. Separate integer pairs
// preserve exact replay values, including recurring quotients.
func (x *compressionRow) display(run Run) error {
	type metric struct {
		key   string
		value money.Decimal
		dst   *money.WireDecimal
	}
	values := []metric{
		{"crypto_fees_usd", run.Fees[1], &x.Fees},
		{"etf_fees_usd", run.Fees[0], &x.ETFFees},
		{"net_pct", run.Final.Quo(money.Int(500)).Sub(one).Mul(money.Int(100)), &x.Net},
		{"max_dd_pct", run.MaxDD.Mul(money.Int(100)), &x.DD},
	}
	if v, ok := overlayCalmar(run.Final, run.MaxDD, int64(x.Days)); ok {
		x.Calmar = new(money.WireDecimal)
		values = append(values, metric{"calmar", v, x.Calmar})
	}
	x.Exact = make(map[string][2]string, len(values))
	for _, m := range values {
		w, err := money.NewWireDecimal(m.value, 12)
		if err != nil {
			return err
		}
		q, ok := new(big.Rat).SetString(m.value.String())
		if !ok {
			return errInvalid
		}
		*m.dst = w
		x.Exact[m.key] = [2]string{q.Num().String(), q.Denom().String()}
	}
	return nil
}

func (report *CompressionReport) compare(e, c panel, p pathPolicy, venue string, stress int64) error {
	var depths, underwater []money.Decimal
	var days []int
	var moments [4]*crisisMoments
	var rows [4]compressionRow
	for k, r := range compressionRules {
		marks, run, err := r.replay(e, c, p, stress)
		if err != nil {
			return err
		}
		s := crisisStats(marks, run)
		if k == 0 {
			depths, days = s.depth, belowPeak(marks)
			underwater = selectDays(depths, days)
		}
		x := &rows[k]
		*x = compressionRow{Venue: venue, Stress: stress, ID: r, Days: len(marks), RoundTrips: run.Sides[1] / 2,
			Trips: s.account.Trips, UnderwaterDays: len(days)}
		if err := x.display(run); err != nil {
			return err
		}
		x.Pearson, _ = washoutPearson(depths, s.depth)
		x.Underwater, _ = washoutPearson(underwater, selectDays(s.depth, days))
		moments[k] = crisisMoment(s.returns)
	}
	for k, score := range compressionDSR(moments, len(c.index)) {
		rows[k].DSR = score
	}
	report.Rows = append(report.Rows, rows[:]...)
	return nil
}

// CryptoCompressionScreen authenticates all three complete calendars
// before any prices using the same private exports as Batch 39.
func CryptoCompressionScreen(etf, cb, ap string) (CompressionReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return CompressionReport{}, err
	}
	return compressionScreen(tapes, pins)
}

func compressionScreen(tapes [3]Tape, pins map[string]string) (CompressionReport, error) {
	for _, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return CompressionReport{}, errCutoff
			}
		}
	}
	e, err := parse(tapes[0], false)
	if err != nil {
		return CompressionReport{}, err
	}
	var venues [2]panel
	for k := range venues {
		venues[k], err = parse(tapes[k+1], true)
		if err != nil {
			return CompressionReport{}, err
		}
		venues[k].volCap = true
	}
	report := CompressionReport{Schema: "gelt.batch42.crypto-compression.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Split: "trainval", First: "2023-03-05", Last: "2025-09-10",
		Allocator: "fixed_25bp", Width: len(compressionRules), Tapes: pins}
	plan := planDefense(e, tapes[0].Sessions, cappedCore)
	for k, venue := range []string{"coinbase", "alpaca"} {
		c := venues[k]
		p := pathPolicy{defense: &plan, gate: btcSignedGate(c.rows["BTC/USD"]), window: 20}
		for stress := int64(1); stress <= 3; stress++ {
			if err := report.compare(e, c, p, venue, stress); err != nil {
				return CompressionReport{}, err
			}
		}
	}
	return report, nil
}
