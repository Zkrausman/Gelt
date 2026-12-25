package barbell500

import (
	"math/big"
	"time"

	"gelt/internal/money"
)

// skew252Score uses 253 completed closes for 252 simple returns. A nil
// score is ineligible. Zero skew is a valid score.
func skew252Score(rows []bar, i int) *big.Rat {
	const n = 252
	if i < n+1 || i > len(rows) || rows[i-1].close.Cmp(rows[i-121].close) <= 0 {
		return nil
	}
	// Put all returns on one integer scale. The common denominator
	// cancels in standardized moments, even for recurring returns.
	var returns [n]big.Rat
	scale := big.NewInt(1)
	history := rows[i-n-1 : i]
	previous, ok := new(big.Rat).SetString(history[0].close.String())
	if !ok || previous.Sign() <= 0 {
		return nil
	}
	for j := range returns {
		close, ok := new(big.Rat).SetString(history[j+1].close.String())
		if !ok || close.Sign() <= 0 {
			return nil
		}
		r := &returns[j]
		r.Sub(close, previous).Quo(r, previous)
		scale.Mul(scale, r.Denom())
		previous = close
	}
	var scaled [n]big.Int
	var sum, squares, cubes big.Int
	for j := range returns {
		r, x := &returns[j], &scaled[j]
		x.Quo(scale, r.Denom()).Mul(x, r.Num())
		sum.Add(&sum, x)
	}
	count := big.NewInt(n)
	for j := range scaled {
		x := &scaled[j]
		x.Mul(x, count).Sub(x, &sum)
		var square big.Int
		square.Mul(x, x)
		squares.Add(&squares, &square)
		cubes.Add(&cubes, square.Mul(&square, x))
	}
	if squares.Sign() <= 0 {
		return nil
	}
	// Central sums S2, S3 give sign(m3)*m3²/m2³ = n*|S3|*S3/S2³.
	num := new(big.Int).Abs(&cubes)
	num.Mul(num, &cubes).Mul(num, count)
	den := new(big.Int).Mul(&squares, &squares)
	return new(big.Rat).SetFrac(num, den.Mul(den, &squares))
}

func skew252Winner(e panel, i int) string {
	var best *big.Rat
	var winner string
	for _, symbol := range funds { // lexical order breaks ties
		if symbol == "SPY" {
			continue
		}
		score := skew252Score(e.rows[symbol], i)
		if score != nil && (best == nil || score.Cmp(best) < 0) {
			best, winner = score, symbol
		}
	}
	return winner
}

// monthlyPlan starts flat. The first open of a new month consumes only
// the preceding month's completed closes. Carry even a cash decision
// until the next month. Lag shifts the frozen target by one ETF session.
func monthlyPlan(e panel, sessions []int64, first, last int64, pick func(panel, int) string) []string {
	plan := make([]string, len(sessions))
	var target string
	for i, ts := range sessions {
		if ts < first || ts > last || i == 0 {
			continue
		}
		if time.Unix(ts, 0).UTC().Month() != time.Unix(sessions[i-1], 0).UTC().Month() {
			target = pick(e, i)
		}
		plan[i] = target
	}
	return plan
}

// ReplayWithSkew252Fixed pairs monthly skew rotation with VolCap at 15/25 bp.
func ReplayWithSkew252Fixed(etf, crypto Tape, mode Mode) (Result, error) {
	return replaySkew252(etf, crypto, mode, false)
}

// ReplayWithSkew252InvVol uses the same monthly targets for the traded
// and sizing books, preserving Batch 23's daily sizing and 25/25 bp fees.
func ReplayWithSkew252InvVol(etf, crypto Tape, mode Mode) (Result, error) {
	return replaySkew252(etf, crypto, mode, true)
}

func skewPanels(etf, crypto Tape, mode Mode) (panel, panel, error) {
	if (mode != Audit && mode != EnforceBreaker) ||
		((etf.Source != "macro" || (crypto.Source != "coinbase" && crypto.Source != "alpaca")) &&
			(etf.Source != "synthetic" || crypto.Source != "synthetic")) {
		return panel{}, panel{}, errInvalid
	}
	e, err := parse(etf, false)
	if err != nil {
		return panel{}, panel{}, err
	}
	c, err := parse(crypto, true)
	c.volCap = true
	return e, c, err
}

func replaySkew252(etf, crypto Tape, mode Mode, invVol bool) (Result, error) {
	e, c, err := skewPanels(etf, crypto, mode)
	if err != nil {
		return Result{}, err
	}
	plan := monthlyPlan(e, etf.Sessions, start, end-day, skew252Winner)
	runs, err := monthlyRuns(e, c, plan, mode, invVol, 0, start, end-day)
	if err != nil {
		return Result{}, err
	}
	return Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1, Runs: runs}, nil
}

func monthlyRuns(e, c panel, plan []string, mode Mode, invVol bool, lag int, first, last int64) ([]Run, error) {
	if lag == 1 {
		plan = append([]string{""}, plan[:len(plan)-1]...)
	}
	var runs []Run
	for stress := int64(1); stress <= 3; stress++ {
		var r Run
		var err error
		if invVol {
			r, err = invRun(e, c, plan, stress, mode, lag)
		} else {
			r, err = monthlyFixedRun(e, c, plan, stress, mode, lag, first, last)
		}
		if err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, nil
}

// Execute the frozen targets with the standard two-book executor. Fixed
// limits disable transfers and resizing. An empty spot calendar leaves
// $225 idle alongside the $50 reserve for the standalone ETF stress.
func monthlyFixedRun(e, c panel, plan []string, stress int64, mode Mode, lag int, first, last int64) (Run, error) {
	books := invBooks{book(e, stress), book(c, stress)}
	limits := invLimits{capUSD, capUSD}
	a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}, high: money.Int(500)}
	for ts := first; ts <= last; ts += day {
		index := [2]int{-1, -1}
		var targets [2]string
		if i, ok := e.index[ts]; ok {
			index[0] = i
			if !a.Halted && ts != last {
				targets[0] = plan[i]
			}
		}
		if i, ok := c.index[ts]; ok {
			index[1] = i
			if !a.Halted && ts != last {
				targets[1] = c.choose(i-lag, books[1].held)
			}
		}
		old := [2]string{books[0].held, books[1].held}
		if err := books.execute(index, targets, limits, false); err != nil {
			return Run{}, err
		}
		if a.Halted {
			for k, b := range books {
				if old[k] != "" && b.held == "" {
					if a.Flattened == nil {
						a.Flattened = make(map[string]string)
					}
					a.Flattened[old[k]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
				}
			}
		}
		if err := a.record(ts, books.equity(index)); err != nil {
			return Run{}, err
		}
		if mode == EnforceBreaker && (a.hard || a.peak) {
			a.Halted = true
		}
	}
	for k, b := range books {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash || b.sides%2 != 0 {
			return Run{}, errInvalid
		}
		a.Sides[k], a.Switches[k], a.Fees[k] = b.sides, b.switches, b.fees
	}
	return a.Run, nil
}

// Only the two Batch 28 manifests emit these paired diagnostics. They
// never participate in the primary run's gates or the leaderboard ranking.
type monthlyComparison struct {
	Standalone bool  `json:"etf_only_2022"`
	Control    bool  `json:"monthly_lowvol_control"`
	Lag        int   `json:"extra_sessions"`
	Runs       []Run `json:"runs"`
}

func skewComparisons(etf, crypto Tape, mode Mode, invVol bool) ([]monthlyComparison, error) {
	e, c, err := skewPanels(etf, crypto, mode)
	if err != nil {
		return nil, err
	}
	var cases []monthlyComparison
	for _, standalone := range []bool{false, true} {
		first, last := int64(start), int64(end-day)
		if standalone {
			if invVol { // Standalone is always fixed, emitted once per venue.
				break
			}
			e.index, c = make(map[int64]int), panel{spot: true}
			first, last = 0, 0
			for i, ts := range etf.Sessions {
				if time.Unix(ts, 0).UTC().Year() == 2022 {
					if first == 0 {
						first = ts
					}
					e.index[ts], last = i, ts
				}
			}
			if first == 0 || last <= first {
				return nil, errInvalid
			}
		}
		for j, pick := range []func(panel, int) string{skew252Winner, lowVolWinner} {
			plan := monthlyPlan(e, etf.Sessions, first, last, pick)
			for lag := 0; lag <= 1; lag++ {
				if !standalone && j == 0 && lag == 0 {
					continue // primary manifest result
				}
				runs, err := monthlyRuns(e, c, plan, mode, invVol, lag, first, last)
				if err != nil {
					return nil, err
				}
				cases = append(cases, monthlyComparison{standalone, j == 1, lag, runs})
			}
		}
	}
	return cases, nil
}
