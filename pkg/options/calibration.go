package options

import (
	"maps"
	"slices"

	"gelt/internal/money"
)

// CalibrationQuote is a fresh, authenticated observation. The caller groups
// strikes by capture, root, expiry and right in ascending strike order.
type CalibrationQuote struct {
	Strike, Bid, Ask money.Decimal
}

// SpreadCalibration pools indicative widths, never fills. A nil minimum
// distinguishes an absent vertical from a locked, zero-width market.
type SpreadCalibration struct {
	Samples         int            `json:"samples"`
	RejectedZeroBid int            `json:"rejected_zero_bid"`
	RejectedWide    int            `json:"rejected_wide_spread"`
	Median          *money.Decimal `json:"median_spread_drag_bps"`
	P90             *money.Decimal `json:"p90_spread_drag_bps"`
	MinimumMove     *money.Decimal `json:"min_underlying_move_usd"`
	EntryDebit      *money.Decimal `json:"natural_debit_usd"`
	ExitCredit      *money.Decimal `json:"natural_close_usd"`
	widths          []money.Decimal
}

// ObserveChain uses the corpus ask denominator and entry spread limits.
// Wide quotes remain visible in the distribution but cannot form a pair.
func (s *SpreadCalibration) ObserveChain(rows []CalibrationQuote, put bool, dte, closeDTE int, percent, absolute money.Decimal) {
	if dte < 14 || dte > 45 || dte <= closeDTE {
		return
	}
	limitBPS := percent.Mul(money.Int(100))
	var legs []CalibrationQuote
	for _, q := range rows {
		if q.Bid.IsZero() {
			s.RejectedZeroBid++
			continue
		}
		if q.Bid.Sign() < 0 || q.Ask.Cmp(q.Bid) < 0 {
			continue
		}
		width := q.Ask.Sub(q.Bid)
		bps := width.Mul(money.Int(10000)).Quo(q.Ask)
		s.widths = append(s.widths, bps)
		if width.Cmp(absolute) > 0 || bps.Cmp(limitBPS) > 0 {
			s.RejectedWide++
			continue
		}
		if put {
			q.Strike = money.Int(0).Sub(q.Strike)
		}
		legs = append(legs, q)
	}
	if put {
		slices.Reverse(legs)
	}
	if len(legs) >= 2 {
		s.minimum(legs)
	}
}

// Rank exact prices once per chain. For a fixed long, the narrowest
// valid wing minimizes the sum of the two widths. No decimal allocation
// or floating-point comparisons inside the all-strikes loop.
func (s *SpreadCalibration) minimum(legs []CalibrationQuote) {
	type prices struct{ ask, bid, capBid, askK, bidK, width int }
	ids := make(map[money.Decimal]int)
	id := func(v money.Decimal) int {
		if i, ok := ids[v]; ok {
			return i
		}
		i := len(ids)
		ids[v] = i
		return i
	}
	capPerShare := money.MustParse("2.50")
	rows := make([]prices, len(legs))
	for i, q := range legs {
		rows[i] = prices{id(q.Ask), id(q.Bid), id(q.Bid.Add(capPerShare)),
			id(q.Ask.Add(q.Strike)), id(q.Bid.Add(q.Strike)), id(q.Ask.Sub(q.Bid))}
	}
	rank := make([]int, len(ids))
	for i, v := range slices.SortedFunc(maps.Keys(ids), money.Decimal.Cmp) {
		rank[ids[v]] = i
	}
	for i, long := range rows {
		best := -1
		for j := i + 1; j < len(rows); j++ {
			short := rows[j]
			// 0 < askL - bidS <= cap and askL - bidS < KS - KL.
			if rank[long.ask] > rank[short.bid] && rank[long.ask] <= rank[short.capBid] &&
				rank[long.askK] < rank[short.bidK] && (best < 0 || rank[short.width] < rank[rows[best].width]) {
				best = j
			}
		}
		if best < 0 {
			continue
		}
		debit := legs[i].Ask.Sub(legs[best].Bid)
		credit := legs[i].Bid.Sub(legs[best].Ask)
		// Best-case one dollar of vertical appreciation per favorable
		// underlying dollar. No spot, Greeks or forecast in the tape.
		move := debit.Sub(credit)
		if s.MinimumMove == nil || move.Cmp(*s.MinimumMove) < 0 {
			s.MinimumMove, s.EntryDebit, s.ExitCredit = &move, &debit, &credit
		}
	}
}

// Summarize uses the ordinary median and nearest-rank p90.
func (s *SpreadCalibration) Summarize() {
	n := len(s.widths)
	s.Samples = n
	if n == 0 {
		return
	}
	slices.SortFunc(s.widths, money.Decimal.Cmp)
	m := s.widths[n/2]
	if n%2 == 0 {
		m = m.Add(s.widths[n/2-1]).Quo(money.Int(2))
	}
	p := s.widths[(9*n-1)/10]
	s.Median, s.P90 = &m, &p
}
