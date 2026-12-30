package options

import (
	"errors"
	"time"

	"gelt/internal/money"
)

// RollLimits are synthetic assumptions for one standard 100-share vertical.
// Move and quotes are USD/share. Fee is USD per leg contract per crossing.
type RollLimits struct {
	CloseDTE int           `json:"close_dte"`
	Fee      money.Decimal `json:"fee_per_leg_contract"`
	MaxMove  money.Decimal `json:"max_move_usd_per_share"`
	MaxZero  money.Decimal `json:"max_zero_bid_ratio"`
	MaxWide  money.Decimal `json:"max_wide_spread_ratio"`
	Width    money.Decimal `json:"max_spread_width"`
	Percent  money.Decimal `json:"max_spread_pct"`
}

type RollStress struct {
	Multiplier int           `json:"fee_multiplier"`
	Fees       money.Decimal `json:"fees_usd"`
	Move       money.Decimal `json:"required_move_usd_per_share"`
	Viable     bool          `json:"viable"`
}

// RollCycle pairs the original strikes with their observed natural close.
// A replacement is priced at that same observation, never on a later day.
type RollCycle struct {
	Entry     string        `json:"entry_date"`
	Expiry    string        `json:"expiry"`
	Right     OptionType    `json:"right"`
	Long      money.Decimal `json:"long_strike"`
	Short     money.Decimal `json:"short_strike"`
	Debit     money.Decimal `json:"entry_debit"`
	Spread    money.Decimal `json:"round_trip_spread"`
	Exit      string        `json:"exit_date"`
	DTE       int           `json:"exit_dte"`
	Credit    money.Decimal `json:"exit_credit"`
	Slippage  money.Decimal `json:"exit_slippage"`
	RollDebit money.Decimal `json:"roll_debit"`
}

type RollResult struct {
	Root      string        `json:"root"`
	Quotes    int           `json:"quotes"`
	ZeroBids  int           `json:"zero_bids"`
	Wide      int           `json:"wide_spreads"`
	ZeroRatio string        `json:"zero_bid_ratio"`
	WideRatio string        `json:"wide_spread_ratio"`
	Cycles    []RollCycle   `json:"cycles"`
	Friction  money.Decimal `json:"friction_usd_per_share"`
	Stress    [3]RollStress `json:"fee_stress"`
	Refusal   string        `json:"refusal,omitempty"`
	Viable    bool          `json:"viable"`
}

var errRoll = errors.New("invalid roll viability fixture")

func (l RollLimits) valid() bool {
	for _, d := range []money.Decimal{l.Fee, l.MaxMove, l.MaxZero, l.MaxWide, l.Width, l.Percent} {
		if !d.Valid() || d.Sign() < 0 {
			return false
		}
	}
	return l.CloseDTE >= 2 && l.CloseDTE < 45 && l.Fee.Sign() > 0 && l.MaxMove.Sign() > 0 &&
		l.Width.Sign() > 0 && l.Percent.Sign() > 0 && l.Percent.Cmp(money.Int(100)) <= 0 &&
		l.MaxZero.Cmp(money.Int(1)) <= 0 && l.MaxWide.Cmp(money.Int(1)) <= 0
}

func (l RollLimits) wide(q CalibrationQuote) bool {
	width := q.Ask.Sub(q.Bid)
	return width.Cmp(l.Width) > 0 || width.Mul(money.Int(100)).Cmp(q.Ask.Mul(l.Percent)) > 0
}

// RollViability evaluates every supplied root independently. The caller
// authenticates session continuity and OCC order before projecting chains.
func RollViability(days []TrendCapture, l RollLimits) ([]RollResult, error) {
	if !l.valid() || len(days) < 2 || len(days) > 256 {
		return nil, errRoll
	}
	roots := map[string]*RollResult{}
	var previous time.Time
	for _, day := range days {
		date := day.At.Truncate(24 * time.Hour)
		if day.At.Location() != time.UTC || !date.After(previous) || len(day.Chains) == 0 {
			return nil, errRoll
		}
		previous = date
		for i, c := range day.Chains {
			if c.Root != "IBIT" && c.Root != "QQQ" && c.Root != "SPY" || c.DTE < 1 || c.DTE > 45 || len(c.Quotes) == 0 {
				return nil, errRoll
			}
			if i > 0 {
				p := day.Chains[i-1]
				if p.Root > c.Root || p.Root == c.Root && (p.DTE > c.DTE || p.DTE == c.DTE && (p.Put || !c.Put)) {
					return nil, errRoll
				}
			}
			if roots[c.Root] == nil {
				roots[c.Root] = &RollResult{Root: c.Root}
			}
			r := roots[c.Root]
			var last money.Decimal
			for _, q := range c.Quotes {
				if !q.Strike.Valid() || !q.Bid.Valid() || !q.Ask.Valid() || q.Strike.Cmp(last) <= 0 ||
					q.Bid.Sign() < 0 || q.Ask.Sign() <= 0 || q.Ask.Cmp(q.Bid) < 0 {
					return nil, errRoll
				}
				last = q.Strike
				r.Quotes++
				if q.Bid.IsZero() {
					r.ZeroBids++
				} else if l.wide(q) {
					r.Wide++
				}
			}
		}
	}
	var results []RollResult
	for _, root := range []string{"IBIT", "QQQ", "SPY"} {
		if r := roots[root]; r != nil {
			r.Refusal = r.trace(days, l)
			if !r.stress(l) {
				return nil, errRoll
			}
			results = append(results, *r)
		}
	}
	return results, nil
}

func (l RollLimits) entry(day TrendCapture, root string, right OptionType) (RollCycle, bool) {
	for _, c := range day.Chains {
		side := Call
		if c.Put {
			side = Put
		}
		if c.Root != root || c.DTE < 14 || c.DTE <= l.CloseDTE || right != "" && side != right {
			continue
		}
		for i := 1; i < len(c.Quotes); i++ {
			long, short := c.Quotes[i-1], c.Quotes[i]
			if c.Put {
				long, short = short, long
			}
			if long.Bid.IsZero() || short.Bid.IsZero() || l.wide(long) || l.wide(short) {
				continue
			}
			debit := long.Ask.Sub(short.Bid)
			if debit.Sign() <= 0 || debit.Cmp(long.Strike.Sub(short.Strike).Abs()) >= 0 {
				continue
			}
			return RollCycle{Entry: day.At.Format(time.DateOnly), Expiry: day.At.AddDate(0, 0, c.DTE).Format(time.DateOnly),
				Right: side, Long: long.Strike, Short: short.Strike, Debit: debit, Spread: debit.Sub(long.Bid.Sub(short.Ask))}, true
		}
	}
	return RollCycle{}, false
}

func (x RollCycle) mark(day TrendCapture, root string) (int, CalibrationQuote, CalibrationQuote) {
	var long, short CalibrationQuote
	for _, c := range day.Chains {
		if c.Root != root || (x.Right == Put) != c.Put || day.At.AddDate(0, 0, c.DTE).Format(time.DateOnly) != x.Expiry {
			continue
		}
		for _, q := range c.Quotes {
			switch q.Strike {
			case x.Long:
				long = q
			case x.Short:
				short = q
			}
		}
		return c.DTE, long, short
	}
	return 0, long, short
}

func (r *RollResult) trace(days []TrendCapture, l RollLimits) string {
	x, ok := l.entry(days[0], r.Root, "")
	if !ok {
		return "no_entry"
	}
	for i := 1; i < len(days); i++ {
		day := days[i]
		dte, long, short := x.mark(day, r.Root)
		if long.Strike.IsZero() || short.Strike.IsZero() {
			return "missing_held_quote"
		}
		final := i == len(days)-1
		if dte > l.CloseDTE && !final {
			continue
		}
		if dte < 2 {
			return "late_exit"
		}
		x.Exit, x.DTE = day.At.Format(time.DateOnly), dte
		x.Credit = long.Bid.Sub(short.Ask)
		if long.Bid.IsZero() || x.Credit.Sign() < 0 || x.Credit.Cmp(x.Long.Sub(x.Short).Abs()) > 0 {
			return "unusable_exit"
		}
		// A favorable mark never cancels crossing costs. Charge the larger
		// of the entry and exit natural widths, plus positive roll debits.
		x.Slippage = long.Ask.Sub(short.Bid).Sub(x.Credit)
		cost := x.Spread
		if x.Slippage.Cmp(cost) > 0 {
			cost = x.Slippage
		}
		r.Friction = r.Friction.Add(cost)
		var next RollCycle
		if !final {
			next, ok = l.entry(day, r.Root, x.Right)
			if ok && next.Debit.Cmp(x.Credit) > 0 {
				x.RollDebit = next.Debit.Sub(x.Credit)
				r.Friction = r.Friction.Add(x.RollDebit)
			}
		}
		r.Cycles = append(r.Cycles, x)
		if !ok {
			return "no_replacement"
		}
		x = next
	}
	if len(r.Cycles) < 2 {
		return "no_roll"
	}
	return ""
}

func (r *RollResult) stress(l RollLimits) bool {
	total := money.Int(int64(r.Quotes))
	zero, wide := money.Int(int64(r.ZeroBids)).Quo(total), money.Int(int64(r.Wide)).Quo(total)
	r.ZeroRatio, r.WideRatio = zero.Fixed(18), wide.Fixed(18)
	if r.Refusal == "" && (zero.Cmp(l.MaxZero) > 0 || wide.Cmp(l.MaxWide) > 0) {
		r.Refusal = "liquidity_limits"
	}
	r.Viable = true
	for i := range r.Stress {
		s := &r.Stress[i]
		s.Multiplier = i + 1
		perCycle := l.Fee.Mul(money.Int(int64(4 * s.Multiplier)))
		s.Fees = perCycle.Mul(money.Int(int64(len(r.Cycles))))
		s.Move = r.Friction.Add(s.Fees.Quo(money.Int(100)))
		if !r.Friction.Valid() || !s.Fees.Valid() || !s.Move.Valid() {
			return false
		}
		s.Viable = r.Refusal == "" && s.Move.Cmp(l.MaxMove) <= 0
		for _, x := range r.Cycles {
			if x.Debit.Add(perCycle.Quo(money.Int(100))).Cmp(x.Long.Sub(x.Short).Abs()) >= 0 {
				s.Viable = false
			}
		}
		r.Viable = r.Viable && s.Viable
	}
	return true
}
