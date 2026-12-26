package barbell500

import (
	"sort"
	"time"

	"gelt/internal/money"
)

// Forward is the last open mark of an accumulating account. Unlike the
// historical benchmark, the tape boundary never forces a liquidation.
type Forward struct {
	AsOf                                         time.Time
	State                                        string
	Equity, Reserve, ETFCap, CryptoCap, MaxDDPct money.Decimal
	ETFHeld, CryptoHeld                          string
	BreakerTrips, BarsProcessed                  int
	ETFBarsProcessed                             int
	CryptoFirstDate, ETFFirstDate                time.Time
}

// ForwardETF separates the expected exchange calendar from observed bars.
// Sessions must cover the later of the ETF snapshot and crypto bucket end.
type ForwardETF struct {
	Sessions    []time.Time
	AsOf        time.Time
	Route       string
	Tier3Locked bool
	Bars        map[string][]ForwardBar
}

type ForwardBar struct {
	At          time.Time
	Open, Close money.Decimal
}

// A partial history must be an unbroken suffix ending at its claimed as-of.
// Each ETF timestamp is New York midnight. Match its date to the crypto
// bucket open, never to the following UTC midnight on the collector frame.
func forwardETF(t ForwardETF, through time.Time) (panel, []time.Time, error) {
	dates := t.Sessions
	n := len(t.Bars["SPY"])
	if !t.Tier3Locked || t.Route != Route ||
		len(t.Bars) != len(funds) || n == 0 || n > len(dates) {
		return panel{}, nil, errInvalid
	}
	if dates[len(dates)-1].After(t.AsOf) {
		return panel{}, nil, errInvalid
	}
	dates = dates[len(dates)-n:]
	if !dates[0].Before(through) {
		return panel{}, nil, errInvalid
	}
	p := panel{symbols: funds, rows: map[string][]bar{}, index: map[int64]int{}}
	for i, at := range dates {
		if at.IsZero() || i > 0 && !at.Truncate(24*time.Hour).After(dates[i-1]) {
			return panel{}, nil, errInvalid
		}
		p.index[at.Truncate(24*time.Hour).Unix()] = i
	}
	for _, symbol := range funds {
		rows := t.Bars[symbol]
		if len(rows) != n {
			return panel{}, nil, errInvalid
		}
		for i, r := range rows {
			if !r.At.Equal(dates[i]) || !r.Open.Valid() || !r.Close.Valid() || r.Open.Sign() <= 0 || r.Close.Sign() <= 0 ||
				!price.MatchString(r.Open.String()) || !price.MatchString(r.Close.String()) {
				return panel{}, nil, errInvalid
			}
			p.rows[symbol] = append(p.rows[symbol], bar{r.Open, r.Close})
		}
	}
	return p, dates, nil
}

// A forward book can wait for a saleable open. Keep marking any position
// below the minimum instead of inventing proceeds or losing the latch.
// Freeze resizing on a blocked exit so it cannot fund a replacement or
// top up the unwanted holding. The other sleeve can still exit normally.
func (books invBooks) saleableTargets(index [2]int, targets [2]string) [2]string {
	for j, b := range books {
		i := index[j]
		if i >= 0 && b.held != "" && targets[j] != b.held && b.units.Mul(b.rows[b.held][i].open).Cmp(money.Int(10)) < 0 {
			targets[j] = b.held
		}
	}
	return targets
}

func (books invBooks) executeForward(index [2]int, targets [2]string, limits invLimits, resize bool) error {
	allowed := books.saleableTargets(index, targets)
	return books.execute(index, allowed, limits, resize && allowed == targets)
}

// SimulateForward uses only synthetic starting cash. No owner inventory is
// credited. Both modes enforce the combined latch at the 1x cost tier.
func SimulateForward(etf ForwardETF, crypto Tape, inverse bool) (Forward, error) {
	return simulateForward(etf, crypto, inverse, false, nil)
}

func simulateForward(etf ForwardETF, crypto Tape, inverse, use120d bool, marks []money.Decimal) (Forward, error) {
	days := crypto.Sessions
	if !validDates(days, true) || (crypto.Source != "coinbase" && crypto.Source != "synthetic") {
		return Forward{}, errInvalid
	}
	c, err := parseRows(crypto, true)
	if err != nil {
		return Forward{}, err
	}
	c.volCap = true
	through := time.Unix(days[len(days)-1]+day, 0).UTC()
	e, dates, err := forwardETF(etf, through)
	if err != nil {
		return Forward{}, err
	}

	var plan []string
	if use120d {
		plan = forwardPlan120d(e, etf.Sessions, dates, days[0], through)
	}
	books := invBooks{book(e, 1), book(c, 1)}
	control := invPair(e, c, 1)
	if inverse {
		books = invPair(e, c, 1)
	}
	equal := invLimits{capUSD, capUSD}
	limits := equal
	var history [2][]money.Decimal
	var signal string
	a := audit{high: money.Int(500)}
	result := Forward{
		AsOf: through, State: "warmup", Reserve: money.Int(50),
		CryptoFirstDate: time.Unix(days[0], 0).UTC(),
		ETFFirstDate:    dates[0].UTC().Truncate(24 * time.Hour),
	}
	completed := sort.Search(len(dates), func(i int) bool { return dates[i].Unix() >= days[0] })
	for i, ts := range days {
		j, session := e.index[ts]
		if !session {
			j = -1
		}
		index := [2]int{j, i}
		var targets [2]string
		resize := false
		if !a.Halted {
			if result.State == "active" {
				if session && use120d {
					targets[0] = plan[j]
				} else if session {
					targets[0] = lowVolWinner(e, j)
				}
				targets[1] = c.choose(i, books[1].held)
			}
			if inverse {
				// In 120d, freeze caps before sizing even an ordinary switch
				// in the other sleeve. Preserve the legacy lowvol cap clock.
				if session && i > 20 && a.Final == a.high && books.equity(index).Cmp(a.high) >= 0 &&
					(!use120d || books.saleableTargets(index, targets) == targets) {
					limits = invSplit(invVariance(history[0]), invVariance(history[1]))
					resize = true
				}
				if result.State == "active" {
					signal = c.choose(i, signal)
				}
				if err := control.executeForward(index, [2]string{targets[0], signal}, equal, false); err != nil {
					return Forward{}, err
				}
				for k, b := range control {
					history[k] = append(history[k], b.mark)
				}
			}
		}
		// execute checks cash, units and pre/post-fee conservation, carrying
		// the last ETF mark through weekends and exchange closures.
		if err := books.executeForward(index, targets, limits, resize); err != nil {
			return Forward{}, err
		}
		if err := a.record(ts, books.equity(index)); err != nil {
			return Forward{}, err
		}
		if marks != nil {
			marks[i] = a.Final
		}
		if session {
			completed++
		}
		result.BarsProcessed++
		if a.hard || a.peak {
			a.Halted = true
		}
		if a.Halted {
			result.State, result.BreakerTrips = "breaker_halted", 1
		} else if ForwardReady(completed, result.BarsProcessed, use120d) {
			result.State = "active"
		}
	}
	// Include pre-roll closes used by the strategy, but never count rows
	// from an ETF snapshot beyond the last completed crypto bucket.
	result.ETFBarsProcessed = completed
	result.Equity, result.MaxDDPct = a.Final, a.MaxDD.Mul(money.Int(100))
	result.ETFCap, result.CryptoCap = limits[0], limits[1]
	result.ETFHeld, result.CryptoHeld = books[0].held, books[1].held
	return result, nil
}
