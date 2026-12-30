//go:build legacy_batches

package barbell500

import (
	"math/big"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

type reboundRule struct {
	ID   string `json:"id"`
	Low  int    `json:"prior_closes"`
	Drop int64  `json:"drop_pct"`
	Hold int    `json:"hold_bars"`
}

// Index zero is a previously evaluated control. Only the other six
// entries contribute to the batch-local dispersion and trial count.
var reboundGrid = [...]reboundRule{
	{"btc_5", 20, 8, 5},
	{"drop_6_hold_5", 20, 6, 5},
	{"drop_10_hold_5", 20, 10, 5},
	{"drop_8_hold_4", 20, 8, 4},
	{"drop_8_hold_7", 20, 8, 7},
	{"low15_drop_8_hold_5", 15, 8, 5},
	{"low25_drop_8_hold_5", 25, 8, 5},
}

type WashoutPlateauReport struct {
	Schema        string            `json:"schema"`
	Status        string            `json:"status"`
	Route         string            `json:"route"`
	Locked        bool              `json:"tier3_locked"`
	Synthetic     bool              `json:"synthetic"`
	Holdout       bool              `json:"holdout_materialized"`
	Split         string            `json:"split"`
	First         string            `json:"first_utc"`
	Last          string            `json:"last_utc"`
	Bars          int               `json:"observations"`
	MacroFirst    string            `json:"macro_first_utc"`
	MacroLast     string            `json:"macro_last_utc"`
	MacroBars     int               `json:"macro_sessions"`
	Crypto2022    string            `json:"crypto_2022"`
	Pins          map[string]string `json:"tape_sha256"`
	Lead          string            `json:"lead"`
	Width         int               `json:"batch_width"`
	CumulativeDSR *string           `json:"cumulative_dsr"`
	Grid          []reboundRule     `json:"grid"`
	Rows          []reboundCell     `json:"cells"`
	Screened      int               `json:"neighbors_passing_batch36"`
	Resilient     int               `json:"neighbors_also_positive_3x"`
	Plateau       bool              `json:"broad_cost_resilient_plateau"`
}

type reboundCell struct {
	Venue      string         `json:"venue"`
	Stress     int64          `json:"stress"`
	Rule       string         `json:"rule"`
	Trades     int            `json:"trades"`
	Net        money.Decimal  `json:"net_pct"`
	DD         money.Decimal  `json:"max_dd_pct"`
	Fees       money.Decimal  `json:"fees_usd"`
	Trips      int            `json:"breaker_trips"`
	Delta      money.Decimal  `json:"net_delta_pp"`
	Agree      bool           `json:"venue_net_sign_agrees"`
	DeltaAgree bool           `json:"venue_delta_sign_agrees"`
	Full       washoutWindow  `json:"full"`
	Underwater washoutWindow  `json:"lead_drawdown"`
	Hurdle     string         `json:"daily_dsr_hurdle"`
	DSR        *string        `json:"batch_local_dsr"`
	Omissions  []omission     `json:"leave_one_trade_out,omitempty"`
	Worst      *money.Decimal `json:"worst_replay_net_pct,omitempty"`
}

type omission struct {
	Entry  string        `json:"entry_utc"`
	Exit   string        `json:"exit_utc"`
	PnL    money.Decimal `json:"net_pnl_usd"`
	Fixed  money.Decimal `json:"fixed_other_trades_net_pct"`
	Replay money.Decimal `json:"replayed_net_pct"`
}

func (r reboundRule) signal(rows []bar, i int) bool {
	if i < 56 {
		return false
	}
	last := rows[i-1].close
	if last.Mul(money.Int(100)).Cmp(rows[i-4].close.Mul(money.Int(100-r.Drop))) > 0 {
		return false
	}
	for _, b := range rows[i-1-r.Low : i-1] {
		if last.Cmp(b.close) >= 0 {
			return false
		}
	}
	return true
}

type reboundTrade struct {
	in, out int
	pnl     money.Decimal
}

type reboundPath struct {
	marks  []money.Decimal
	run    Run
	trades []reboundTrade
}

// The omitted interval is inclusive. No signal inside it can replace
// the removed trade. All later buys use the actual remaining cash.
func (r reboundRule) replay(c panel, flat []bool, stress int64, skip *reboundTrade) (reboundPath, error) {
	books := invPair(panel{}, c, stress)
	spot := books[1]
	a := audit{Run: Run{Stress: stress}}
	path := reboundPath{marks: make([]money.Decimal, len(flat))}
	total := money.Int(500)
	for i, idle := range flat {
		held, entered := spot.held, spot.entered
		target := ""
		if !a.Halted && idle && i+1 < len(flat) && (skip == nil || i < skip.in || i > skip.out) {
			if held != "" {
				if i-entered < r.Hold {
					target = held
				}
			} else if r.signal(c.rows["BTC/USD"], i) {
				target = "BTC/USD"
			}
		}
		index := [2]int{-1, i}
		if err := books.execute(index, [2]string{"", target}, invLimits{capUSD, capUSD}, false); err != nil {
			return reboundPath{}, err
		}
		equity := books.equity(index)
		path.marks[i] = equity
		if err := a.record(start+int64(i)*day, equity); err != nil {
			return reboundPath{}, err
		}
		a.Halted = a.Halted || a.hard || a.peak
		if held != "" && spot.held == "" {
			pnl := equity.Sub(path.marks[entered-1])
			total = total.Add(pnl)
			path.trades = append(path.trades, reboundTrade{entered, i, pnl})
		}
	}
	if spot.held != "" || !spot.units.IsZero() || spot.cash != spot.mark || spot.sides != 2*len(path.trades) || total != a.Final {
		return reboundPath{}, errInvalid
	}
	a.Sides[1], a.Fees[1] = spot.sides, spot.fees
	path.run = a.Run
	return path, nil
}

func reboundDate(ts int64) string {
	return time.Unix(ts, 0).UTC().Format(time.DateOnly)
}

func (cell *reboundCell) checkControl(c panel, flat []bool, path reboundPath) error {
	marks, run, err := washoutPath(c, flat, washoutRule{"btc_5", "BTC/USD", 5}, cell.Stress)
	if err != nil || !slices.Equal(marks, path.marks) || run.Sides != path.run.Sides || run.Fees != path.run.Fees ||
		run.MaxDD != path.run.MaxDD || run.Halted != path.run.Halted {
		return errInvalid
	}
	for _, tr := range path.trades {
		reduced, err := reboundGrid[0].replay(c, flat, cell.Stress, &tr)
		if err != nil {
			return err
		}
		net := reduced.run.Final.Sub(money.Int(500)).Quo(money.Int(5))
		cell.Omissions = append(cell.Omissions, omission{
			Entry: reboundDate(start + int64(tr.in)*day), Exit: reboundDate(start + int64(tr.out)*day),
			PnL: tr.pnl, Fixed: cell.Net.Sub(tr.pnl.Quo(money.Int(5))), Replay: net})
		if cell.Worst == nil || net.Cmp(*cell.Worst) < 0 {
			cell.Worst = &net
		}
	}
	return nil
}

// Only the statistical approximation uses fixed precision. Compute
// the exact scaled power sums before extracting dimensionless ratios.
type reboundMoments struct {
	sharpe, variance money.Decimal
}

func reboundRoot(num, den *big.Int) money.Decimal {
	// Floor sqrt(num/den) at 40 decimal places using integer arithmetic.
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	n := dipProduct(num, dipProduct(scale, scale))
	n.Quo(n, den)
	n.Sqrt(n)
	d, _ := money.Parse(new(big.Rat).SetFrac(n, scale).FloatString(40))
	return d
}

func reboundMoment(x []money.Decimal) *reboundMoments {
	if len(x) < 2 {
		return nil
	}
	p := crisisPowers(x)
	n := big.NewInt(int64(len(x)))
	s := p[1]
	mul := func(args ...*big.Int) *big.Int {
		z := big.NewInt(1)
		for _, a := range args {
			z.Mul(z, a)
		}
		return z
	}
	// Central sums of (n*x - sum x) to powers two through four.
	v := new(big.Int).Sub(mul(n, n, p[2]), mul(n, s, s))
	if v.Sign() <= 0 {
		return nil
	}
	m3 := new(big.Int).Sub(mul(n, n, n, p[3]), mul(big.NewInt(3), n, n, s, p[2]))
	m3.Add(m3, mul(big.NewInt(2), n, s, s, s))
	m4 := new(big.Int).Sub(mul(n, n, n, n, p[4]), mul(big.NewInt(4), n, n, n, s, p[3]))
	m4.Add(m4, mul(big.NewInt(6), n, n, s, s, p[2]))
	m4.Sub(m4, mul(big.NewInt(3), n, s, s, s, s))
	sr := reboundRoot(mul(big.NewInt(int64(len(x)-1)), s, s), v).Mul(money.Int(int64(s.Sign())))
	skew := reboundRoot(mul(n, m3, m3), mul(v, v, v)).Mul(money.Int(int64(m3.Sign())))
	kurt, _ := money.Parse(new(big.Rat).SetFrac(mul(n, m4), mul(v, v)).FloatString(40))
	variance := one.Sub(skew.Mul(sr)).Add(kurt.Sub(one).Mul(sr).Mul(sr).Quo(money.Int(4)))
	return &reboundMoments{sr, variance}
}

// Integrate the normal density's power series in fixed-point integers.
// Beyond seven standard deviations the nine-place display is saturated.
func reboundCDF(z money.Decimal) string {
	if z.Cmp(money.Int(7)) >= 0 {
		return "1.000000000"
	}
	if z.Cmp(money.Int(-7)) <= 0 {
		return "0.000000000"
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	q, _ := new(big.Rat).SetString(z.Fixed(40))
	x := new(big.Int).Quo(dipProduct(q.Num(), scale), q.Denom())
	negSquare := new(big.Int).Neg(dipProduct(x, x))
	unit := dipProduct(scale, scale)
	sum := new(big.Int).Set(x)
	for k := int64(1); x.Sign() != 0; k++ {
		x.Mul(x, negSquare)
		x.Quo(x, dipProduct(big.NewInt(2*k), unit))
		sum.Add(sum, new(big.Int).Quo(x, big.NewInt(2*k+1)))
	}
	integral, _ := money.Parse(new(big.Rat).SetFrac(sum, scale).FloatString(40))
	density := money.MustParse("0.3989422804014326779399460599343818684759")
	return money.MustParse("0.5").Add(integral.Mul(density)).Fixed(9)
}

func reboundDSR(rows []reboundCell, moments []*reboundMoments, days int) {
	var sum, squares money.Decimal
	count := int64(0)
	for _, m := range moments[1:] {
		if m != nil {
			sum = sum.Add(m.sharpe)
			squares = squares.Add(m.sharpe.Mul(m.sharpe))
			count++
		}
	}
	t := money.Int(int64(days - 1))
	variance := one.Quo(t)
	if count > 1 {
		v := squares.Sub(sum.Mul(sum).Quo(money.Int(count))).Quo(money.Int(count - 1))
		if v.Cmp(variance) > 0 {
			variance = v
		}
	}
	root := func(d money.Decimal) money.Decimal {
		q, _ := new(big.Rat).SetString(d.String())
		return reboundRoot(q.Num(), q.Denom())
	}
	// (1-gamma)*Phi^-1(5/6) + gamma*Phi^-1(1-1/(6e)).
	hurdle := root(variance).Mul(money.MustParse("1.3001407878455839735881035699896789993277"))
	for i, m := range moments {
		rows[i].Hurdle = hurdle.Fixed(12)
		if m != nil && m.variance.Sign() > 0 {
			score := reboundCDF(m.sharpe.Sub(hurdle).Mul(root(t.Quo(m.variance))))
			rows[i].DSR = &score
		}
	}
}

func (r *WashoutPlateauReport) scoreRebounds(e, c panel, plan defensePlan, venue string) error {
	flat := washoutFlat(c)
	policy := pathPolicy{defense: &plan, window: 20, gate: btcSignedGate(c.rows["BTC/USD"])}
	for stress := int64(1); stress <= 3; stress++ {
		marks, run, err := policy.path(e, c, plan.symbols, nil, "invvol", EnforceBreaker, stress)
		if err != nil {
			return err
		}
		lead := washoutSummary(marks, run)
		dd := belowPeak(marks)
		underwater := selectDays(lead.Returns, dd)
		rows := make([]reboundCell, len(r.Grid))
		moments := make([]*reboundMoments, len(rows))
		for i, rule := range r.Grid {
			path, err := rule.replay(c, flat, stress, nil)
			if err != nil {
				return err
			}
			m := washoutSummary(path.marks, path.run)
			rows[i] = reboundCell{Venue: venue, Stress: stress, Rule: rule.ID, Trades: len(path.trades),
				Net: m.Net.Mul(money.Int(100)), DD: m.MaxDD.Mul(money.Int(100)), Fees: m.Fees, Trips: m.Trips,
				Full:       washoutCorrelation(lead.Returns, m.Returns),
				Underwater: washoutCorrelation(underwater, selectDays(m.Returns, dd))}
			rows[i].Delta = rows[i].Net.Sub(rows[0].Net)
			if i == 0 {
				if err := rows[i].checkControl(c, flat, path); err != nil {
					return err
				}
			}
			moments[i] = reboundMoment(m.Returns)
		}
		reboundDSR(rows, moments, len(flat))
		r.Rows = append(r.Rows, rows...)
	}
	return nil
}

func (r *WashoutPlateauReport) compareRebounds() {
	half := len(r.Rows) / 2
	for i := range half {
		a, b := &r.Rows[i], &r.Rows[i+half]
		a.Agree = a.Net.Sign() == b.Net.Sign()
		a.DeltaAgree = a.Delta.Sign() == b.Delta.Sign()
		b.Agree, b.DeltaAgree = a.Agree, a.DeltaAgree
	}
	for _, rule := range r.Grid[1:] {
		pass, positive := true, true
		for _, row := range r.Rows {
			if row.Rule != rule.ID {
				continue
			}
			pass = pass && row.Full.Pass && row.Underwater.Pass && row.Trips == 0 && (row.Stress != 2 || row.Net.Sign() > 0)
			positive = positive && (row.Stress != 3 || row.Net.Sign() > 0)
		}
		if pass {
			r.Screened++
		}
		if pass && positive {
			r.Resilient++
		}
	}
	r.Plateau = r.Resilient == r.Width
}

// WashoutPlateauScreen accepts only the three authenticated calendar-first
// exports, or the separate all-synthetic pin set used by CLI tests.
func WashoutPlateauScreen(etf, cb, ap string) (WashoutPlateauReport, error) {
	paths := [3]string{etf, cb, ap}
	for _, p := range paths {
		if strings.Contains(strings.ToLower(p), "holdout") {
			return WashoutPlateauReport{}, errStage
		}
	}
	tapes, pins, err := readSwitchInputs(paths)
	if err != nil {
		return WashoutPlateauReport{}, err
	}
	return reboundScreen(tapes, pins)
}

func reboundScreen(tapes [3]Tape, pins map[string]string) (WashoutPlateauReport, error) {
	var zero WashoutPlateauReport
	var panels [3]panel
	for k, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return zero, errCutoff
			}
		}
		p, err := parse(t, k != 0)
		if err != nil {
			return zero, err
		}
		p.volCap = k != 0
		panels[k] = p
	}
	s := tapes[0].Sessions
	dates := tapes[1].Sessions
	r := WashoutPlateauReport{Schema: "gelt.batch50.washout-plateau.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", Split: "trainval", First: reboundDate(dates[0]), Last: reboundDate(dates[len(dates)-1]), Bars: len(dates),
		MacroFirst: reboundDate(s[0]), MacroLast: reboundDate(s[len(s)-1]), MacroBars: len(s), Crypto2022: "UNAVAILABLE",
		Pins: pins, Lead: cappedCore + "/signedvar_volcap_55_20/invvol", Width: len(reboundGrid) - 1, Grid: slices.Clone(reboundGrid[:])}
	e := panels[0]
	winners := make([]string, len(s))
	for _, j := range e.index {
		winners[j] = lowVolWinner(e, j)
	}
	plan := corePlan(winners, e.rows["SPY"], 200, true)
	for i, venue := range []string{"coinbase", "alpaca"} {
		if err := r.scoreRebounds(e, panels[i+1], plan, venue); err != nil {
			return zero, err
		}
	}
	r.compareRebounds()
	return r, nil
}
