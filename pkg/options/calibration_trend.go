package options

import (
	"errors"
	"time"

	"gelt/internal/money"
)

const TrendWindow = 5

// TrendCapture holds authenticated chains from one observation. Each chain
// contains ascending strikes for a single root, expiry and right.
type TrendCapture struct {
	At     time.Time
	Chains []TrendChain
}

type TrendChain struct {
	Root   string
	DTE    int
	Put    bool
	Quotes []CalibrationQuote
}

type TrendStats struct {
	SpreadCalibration
	ZeroBidRate  *money.Decimal `json:"zero_bid_rate"`
	WideRate     *money.Decimal `json:"wide_spread_rate"`
	MovePctDebit *money.Decimal `json:"min_move_pct_of_natural_debit"`
	ShadowViable bool           `json:"shadow_viable"`
}

type TrendRow struct {
	Root    string     `json:"root"`
	Bucket  string     `json:"dte_bucket"`
	Session TrendStats `json:"session"`
	Rolling TrendStats `json:"rolling"`
}

type TrendSession struct {
	Date        string     `json:"utc_date"`
	Captures    int        `json:"captures"`
	WindowStart string     `json:"window_start"`
	Rows        []TrendRow `json:"rows"`
}

var errTrend = errors.New("invalid calibration trend observations")

type trendGrid [3][3]SpreadCalibration

func (g *trendGrid) observe(chain TrendChain, closeDTE int, percent, absolute money.Decimal) error {
	var root, bucket int
	switch chain.Root {
	case "IBIT":
	case "QQQ":
		root = 1
	case "SPY":
		root = 2
	default:
		return errTrend
	}
	switch {
	case chain.DTE < 1 || chain.DTE > 45:
		return errTrend
	case chain.DTE >= 36:
		bucket = 2
	case chain.DTE >= 22:
		bucket = 1
	}
	var previous money.Decimal
	for _, q := range chain.Quotes {
		if !q.Strike.Valid() || !q.Bid.Valid() || !q.Ask.Valid() ||
			q.Strike.Cmp(previous) <= 0 || q.Ask.Sign() <= 0 || q.Bid.Sign() < 0 || q.Bid.Cmp(q.Ask) > 0 {
			return errTrend
		}
		previous = q.Strike
	}
	if len(chain.Quotes) == 0 {
		return errTrend
	}
	g[root][bucket].ObserveChain(chain.Quotes, chain.Put, chain.DTE, closeDTE, percent, absolute)
	return nil
}

// Pool observations, never percentiles or legs. Keep the earliest minimum
// and both of its matching natural prices together when the window slides.
func poolTrend(window []trendGrid, root, bucket int) TrendStats {
	var s TrendStats
	for i := range window {
		cell := &window[i][root][bucket]
		s.widths = append(s.widths, cell.widths...)
		s.RejectedZeroBid += cell.RejectedZeroBid
		s.RejectedWide += cell.RejectedWide
		if cell.MinimumMove != nil && (s.MinimumMove == nil || cell.MinimumMove.Cmp(*s.MinimumMove) < 0) {
			s.MinimumMove, s.EntryDebit, s.ExitCredit = cell.MinimumMove, cell.EntryDebit, cell.ExitCredit
		}
	}
	s.Summarize()
	s.widths = nil
	if n := s.Samples + s.RejectedZeroBid; n > 0 {
		total := money.Int(int64(n))
		zero := money.Int(int64(s.RejectedZeroBid)).Quo(total)
		wide := money.Int(int64(s.RejectedWide)).Quo(total)
		s.ZeroBidRate, s.WideRate = &zero, &wide
	}
	if s.MinimumMove != nil {
		pct := s.MinimumMove.Mul(money.Int(100)).Quo(*s.EntryDebit)
		s.MovePctDebit, s.ShadowViable = &pct, true
	}
	return s
}

// CalibrationTrend groups strictly ordered captures by observed UTC date.
// Missing dates do not create synthetic sessions or extend the sample.
func CalibrationTrend(captures []TrendCapture, closeDTE int, percent, absolute money.Decimal) ([]TrendSession, error) {
	if closeDTE < 2 || closeDTE >= 45 || !percent.Valid() || percent.Sign() <= 0 ||
		percent.Cmp(money.Int(100)) > 0 || !absolute.Valid() || absolute.Sign() <= 0 {
		return nil, errTrend
	}
	var sessions []TrendSession
	var grids []trendGrid
	var previous time.Time
	for _, c := range captures {
		if c.At.Location() != time.UTC || !c.At.After(previous) || len(c.Chains) == 0 {
			return nil, errTrend
		}
		date := c.At.Format(time.DateOnly)
		if len(sessions) == 0 || sessions[len(sessions)-1].Date != date {
			sessions = append(sessions, TrendSession{Date: date})
			grids = append(grids, trendGrid{})
		}
		i := len(sessions) - 1
		sessions[i].Captures++
		for _, chain := range c.Chains {
			if err := grids[i].observe(chain, closeDTE, percent, absolute); err != nil {
				return nil, err
			}
		}
		previous = c.At
	}
	if len(sessions) < 2 {
		return nil, errTrend
	}
	for i := range sessions {
		start := max(0, i+1-TrendWindow)
		sessions[i].WindowStart = sessions[start].Date
		for r, root := range [...]string{"IBIT", "QQQ", "SPY"} {
			for b, bucket := range [...]string{"14-21", "22-35", "36-45"} {
				sessions[i].Rows = append(sessions[i].Rows, TrendRow{
					Root: root, Bucket: bucket, Session: poolTrend(grids[i:i+1], r, b),
					Rolling: poolTrend(grids[start:i+1], r, b),
				})
			}
		}
	}
	return sessions, nil
}
