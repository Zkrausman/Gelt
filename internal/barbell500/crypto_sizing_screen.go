//go:build legacy_batches

package barbell500

import (
	"math/big"

	"gelt/internal/money"
)

type sizingRule struct {
	id           string
	scale, ratio bool
}

var sizingRules = [...]sizingRule{
	{"control_fixed_225", false, false},
	{"crypto_rv20_half_scale", true, false},
	{"crypto_eth_btc_ratio_gate", false, true},
	{"crypto_vol_and_ratio_joint", true, true},
}

type CryptoSizingReport struct {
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
	Tapes          map[string]string `json:"tape_sha256"`
	Rows           []sizingRow       `json:"rows"`
}

type sizingRow struct {
	Venue        string                       `json:"venue"`
	Stress       int64                        `json:"stress"`
	ID           string                       `json:"id"`
	Days         int                          `json:"observations"`
	Sides        [2]int                       `json:"etf_crypto_sides"`
	Exits        int                          `json:"crypto_round_trips"`
	High         int                          `json:"high_rv_continuations"`
	Trims        int                          `json:"crypto_trims"`
	Adds         int                          `json:"crypto_adds"`
	BlockedTrims int                          `json:"blocked_trims"`
	BlockedAdds  int                          `json:"blocked_adds"`
	Vetoes       int                          `json:"eth_entry_vetoes"`
	Trips        int                          `json:"breaker_trips"`
	Improved     bool                         `json:"higher_net_and_lower_dd"`
	Metrics      map[string]money.WireDecimal `json:"metrics"`
	Exact        map[string][2]string         `json:"exact"`
}

// invVariance returns 400 times population variance. Compare the
// annualized variance with 0.8 squared, including no current-open bar.
func sizingHigh(rows []bar, i int) bool {
	if i < 21 || i > len(rows) {
		return false
	}
	var closes [21]money.Decimal
	for j, b := range rows[i-21 : i] {
		closes[j] = b.close
	}
	return invVariance(closes[:]).Mul(money.Int(365)).Cmp(money.Int(256)) > 0
}

func ethLeads(c panel, i int) bool {
	eth, btc := c.rows["ETH/USD"], c.rows["BTC/USD"]
	return i >= 21 && i <= len(eth) && i <= len(btc) &&
		eth[i-1].close.Mul(btc[i-21].close).Cmp(eth[i-21].close.Mul(btc[i-1].close)) > 0
}

// The original chooser applies the signed gate first, never rotates a
// continuing position and filters only the winning breakout with VolCap.
func (r sizingRule) target(p pathPolicy, c panel, i int, held string) (string, bool) {
	target := p.choose(c, i, held)
	if r.ratio && held == "" && target == "ETH/USD" && !ethLeads(c, i) {
		return "", true
	}
	return target, false
}

// A regime change is the only reason for a partial trade. Opening a
// position uses the ordinary budget since quiet implies RV < 80%.
func sizingResize(b *sleeve, i int, high bool) (bool, error) {
	before, fees, sides := b.value(i), b.fees, b.sides
	gross := before.Sub(b.cash)
	if high {
		excess := gross.Sub(money.Int(150))
		if excess.Sign() <= 0 {
			return false, nil
		}
		if excess.Cmp(money.Int(10)) >= 0 {
			if err := (&spyFund{sleeve: b}).sellGross(i, excess); err != nil {
				return false, err
			}
		}
	} else {
		if gross.Cmp(capUSD) >= 0 {
			return false, nil
		}
		invBuy(b, i, b.held, capUSD)
	}
	b.mark = b.value(i)
	if b.cash.Sign() < 0 || b.units.Sign() <= 0 || !b.mark.Valid() || !b.fees.Valid() || b.mark.Add(b.fees.Sub(fees)) != before {
		return false, errInvalid
	}
	return b.sides == sides, nil
}

// Preview the resize and the ETF open as one transaction. If the breaker
// latches, discard both proposals and liquidate the original holdings.
func (row *sizingRow) crossing(books invBooks, a *audit, ts int64, index [2]int, targets [2]string, high bool) error {
	breach := func(equity money.Decimal) bool {
		return equity.Cmp(money.Int(425)) <= 0 || equity.Cmp(a.high.Mul(money.MustParse("0.85"))) <= 0
	}
	if breach(books.equity(index)) {
		return compressionOpen(books, a, ts, index, targets)
	}
	left, right := *books[0], *books[1]
	projected := invBooks{&left, &right}
	blocked, err := sizingResize(&right, index[1], high)
	if err != nil {
		return err
	}
	if err := projected.execute(index, targets, invLimits{capUSD, capUSD}, false); err != nil {
		return err
	}
	equity := projected.equity(index)
	if breach(equity) {
		a.Halted = true
		return compressionOpen(books, a, ts, index, [2]string{})
	}
	switch {
	case blocked && high:
		row.BlockedTrims++
	case blocked:
		row.BlockedAdds++
	case right.sides != books[1].sides && high:
		row.Trims++
	case right.sides != books[1].sides:
		row.Adds++
	}
	*books[0], *books[1] = left, right
	return a.record(ts, equity)
}

func (r sizingRule) replay(e, c panel, p pathPolicy, row *sizingRow) (Run, error) {
	if r == sizingRules[0] {
		// This path also checks every daily mark and terminal accounting
		// against fixed_25bp, refusing a divergent liquidation.
		_, run, err := compressionControl.replay(e, c, p, row.Stress)
		row.Exits = run.Sides[1] / 2
		return run, err
	}
	books := invPair(e, c, row.Stress)
	a := audit{Run: Run{Stress: row.Stress}, high: money.Int(500)}
	previousHigh := false
	for ts := int64(start); ts < end; ts += day {
		i := c.index[ts]
		j, open := e.index[ts]
		if !open {
			j = -1
		}
		index := [2]int{j, i}
		held := books[1].held
		var targets [2]string
		var high, veto bool
		if !a.Halted && ts != end-day {
			if open {
				targets[0] = p.defense.symbols[j]
			}
			targets[1], veto = r.target(p, c, i, held)
			if r.scale && held != "" && held == targets[1] {
				high = sizingHigh(c.rows[held], i)
			}
		}
		var err error
		if held != "" && held == targets[1] && high != previousHigh {
			err = row.crossing(books, &a, ts, index, targets, high)
		} else {
			err = compressionOpen(books, &a, ts, index, targets)
		}
		if err != nil {
			return Run{}, err
		}
		if !a.Halted && veto {
			row.Vetoes++
		}
		if high && books[1].held != "" {
			row.High++
		}
		if held != "" && books[1].held == "" {
			row.Exits++
		}
		previousHigh = high
	}
	for k, b := range books {
		if b.held != "" || !b.units.IsZero() || b.cash != b.mark {
			return Run{}, errInvalid
		}
		a.Fees[k], a.Sides[k], a.Switches[k] = b.fees, b.sides, b.switches
	}
	if a.Sides[1] != 2*row.Exits+row.Trims+row.Adds || a.Sides[0]%2 != 0 {
		return Run{}, errInvalid
	}
	return a.Run, nil
}

func (row *sizingRow) display(run, control Run) error {
	row.Sides = run.Sides
	if run.Halted {
		row.Trips = 1
	}
	row.Improved = run.Final.Cmp(control.Final) > 0 && run.MaxDD.Cmp(control.MaxDD) < 0
	values := overlayValues{
		"final_usd":    run.Final,
		"net_pct":      run.Final.Sub(money.Int(500)).Quo(money.Int(5)),
		"max_dd_pct":   run.MaxDD.Mul(money.Int(100)),
		"delta_net_pp": run.Final.Sub(control.Final).Quo(money.Int(5)),
		"delta_dd_pp":  run.MaxDD.Sub(control.MaxDD).Mul(money.Int(100)),
		"etf_fees_usd": run.Fees[0], "crypto_fees_usd": run.Fees[1],
		"fees_usd":              run.Fees[0].Add(run.Fees[1]),
		"delta_crypto_fees_usd": run.Fees[1].Sub(control.Fees[1]),
	}
	row.Metrics = make(map[string]money.WireDecimal, len(values))
	row.Exact = make(map[string][2]string, len(values))
	for key, value := range values {
		wire, err := money.NewWireDecimal(value, 12)
		q, ok := new(big.Rat).SetString(value.String())
		if err != nil || !ok {
			return errInvalid
		}
		row.Metrics[key] = wire
		row.Exact[key] = [2]string{q.Num().String(), q.Denom().String()}
	}
	return nil
}

// CryptoSizingScreen accepts only Batch 39's pinned calendar-first exports.
// The shared reader authenticates every calendar before the first price.
func CryptoSizingScreen(etf, cb, ap string) (CryptoSizingReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return CryptoSizingReport{}, err
	}
	return sizingScreen(tapes, pins)
}

func sizingScreen(tapes [3]Tape, pins map[string]string) (CryptoSizingReport, error) {
	var empty CryptoSizingReport
	synthetic := tapes[0].Source == "synthetic"
	for k, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return empty, errCutoff
			}
		}
		if synthetic && t.Source != "synthetic" || !synthetic && t.Source != [3]string{"macro", "coinbase", "alpaca"}[k] ||
			!calendarOK(t.Sessions, k > 0, synthetic) {
			return empty, errInvalid
		}
	}
	var panels [3]panel
	for k, t := range tapes {
		p, err := parseRows(t, k > 0)
		if err != nil {
			return empty, err
		}
		p.volCap = k > 0
		panels[k] = p
	}
	report := CryptoSizingReport{Schema: "gelt.batch44.crypto-sizing.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: synthetic, EnforceBreaker: true, Split: "trainval", First: "2023-03-05", Last: "2025-09-10",
		Allocator: "fixed_25bp", Width: len(sizingRules), Tapes: pins}
	e := panels[0]
	plan := planDefense(e, tapes[0].Sessions, cappedCore)
	for k, venue := range []string{"coinbase", "alpaca"} {
		c := panels[k+1]
		p := pathPolicy{defense: &plan, gate: btcSignedGate(c.rows["BTC/USD"]), window: 20}
		for stress := int64(1); stress <= 3; stress++ {
			var control Run
			for n, rule := range sizingRules {
				row := sizingRow{Venue: venue, ID: rule.id, Stress: stress, Days: len(c.index)}
				run, err := rule.replay(e, c, p, &row)
				if err != nil {
					return empty, err
				}
				if n == 0 {
					control = run
				}
				if err := row.display(run, control); err != nil {
					return empty, err
				}
				report.Rows = append(report.Rows, row)
			}
		}
	}
	return report, nil
}
