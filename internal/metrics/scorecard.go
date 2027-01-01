package metrics

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"time"

	"gelt/internal/money"
)

const ScorecardLimit = 1 << 20

var errScorecard = errors.New("invalid synthetic $500 scorecard fixture")

type scorecardFixture struct {
	Schema      string     `json:"schema"`
	Tier3Locked bool       `json:"tier3_locked"`
	InitialDate string     `json:"initial_date"`
	Bars        []scoreBar `json:"bars"`
}

type scoreBar struct {
	Date   string `json:"date"`
	Equity string `json:"net_equity_usd"`
	Cash   string `json:"cash_usd"`
	Fees   string `json:"fees_usd"`
	Sides  int64  `json:"sides_count"`
}

// Scorecard reports exact replay-period metrics. Strings preserve decimal
// precision and express nonterminating ratios as reduced fractions.
type Scorecard struct {
	Schema              string  `json:"schema"`
	Tier3Locked         bool    `json:"tier3_locked"`
	NetReturnPct        string  `json:"net_return_pct"`
	MaxDrawdownPct      string  `json:"max_drawdown_pct"`
	MaxDrawdownSessions int     `json:"max_drawdown_sessions"`
	CalmarRatio         *string `json:"calmar_ratio"`
	TotalFeesUSD        string  `json:"total_fees_usd"`
	FeeDragBPS          string  `json:"fee_drag_bps"`
	SidesCount          int64   `json:"sides_count"`
	IdleCashPct         string  `json:"idle_cash_pct"`
	BreakerBreaches     int     `json:"breaker_breaches"`
}

// Use the metrics package's bounded plain decimal grammar, unsigned here.
func scoreUSD(text string) (money.Decimal, bool) {
	if !decimal.MatchString(text) || text[0] == '-' {
		return money.Decimal{}, false
	}
	value, err := money.Parse(text)
	return value, err == nil
}

func decodeScorecard(raw []byte) (scorecardFixture, error) {
	var f scorecardFixture
	if len(raw) > ScorecardLimit || json.Unmarshal(raw, &f) != nil ||
		f.Schema != "gelt.synthetic.scorecard.v1" || !f.Tier3Locked || len(f.Bars) < 2 ||
		f.InitialDate != f.Bars[0].Date {
		return scorecardFixture{}, errScorecard
	}
	// A canonical round trip rejects unknown, duplicate, missing, aliased
	// and null fields, including missing evidence whose zero value is valid.
	encoded, err := json.Marshal(f)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), encoded) {
		return scorecardFixture{}, errScorecard
	}
	return f, nil
}

// ComputeScorecard scores a complete synthetic path from a flat $500 open.
// Session equity already includes all fees. Only closed sessions contribute
// to cash utilization, duration, breach and activity statistics.
func ComputeScorecard(raw []byte) (Scorecard, error) {
	f, err := decodeScorecard(raw)
	if err != nil {
		return Scorecard{}, err
	}
	start, breaker, hundred := money.Int(500), money.Int(425), money.Int(100)
	peak, last := start, start
	var maxDD, fees, cashSum, equitySum money.Decimal
	var underwater int
	result := Scorecard{Schema: "gelt.synthetic.scorecard_report.v1", Tier3Locked: true}
	for i, bar := range f.Bars {
		_, dateErr := time.Parse(time.DateOnly, bar.Date)
		equity, validEquity := scoreUSD(bar.Equity)
		cash, validCash := scoreUSD(bar.Cash)
		fee, validFee := scoreUSD(bar.Fees)
		if dateErr != nil || i > 0 && bar.Date <= f.Bars[i-1].Date ||
			!validEquity || !validCash || !validFee || cash.Cmp(equity) > 0 ||
			bar.Sides < 0 || bar.Sides > math.MaxInt64-result.SidesCount {
			return Scorecard{}, errScorecard
		}
		if i == 0 {
			if equity != start || cash != start || !fee.IsZero() || bar.Sides != 0 {
				return Scorecard{}, errScorecard
			}
			continue
		}
		last = equity
		fees = fees.Add(fee)
		result.SidesCount += bar.Sides
		cashSum = cashSum.Add(cash)
		equitySum = equitySum.Add(equity)
		if equity.Cmp(breaker) <= 0 {
			result.BreakerBreaches++
		}
		if equity.Cmp(peak) >= 0 {
			peak, underwater = equity, 0
			continue
		}
		underwater++
		result.MaxDrawdownSessions = max(result.MaxDrawdownSessions, underwater)
		if dd := peak.Sub(equity).Quo(peak); dd.Cmp(maxDD) > 0 {
			maxDD = dd
		}
	}
	net := last.Sub(start).Quo(start)
	result.NetReturnPct = net.Mul(hundred).String()
	result.MaxDrawdownPct = maxDD.Mul(hundred).String()
	if !maxDD.IsZero() {
		ratio := net.Quo(maxDD).String()
		result.CalmarRatio = &ratio
	}
	result.TotalFeesUSD = fees.String()
	result.FeeDragBPS = fees.Mul(money.Int(10000)).Quo(start).String()
	result.IdleCashPct = "0"
	if !equitySum.IsZero() {
		result.IdleCashPct = cashSum.Mul(hundred).Quo(equitySum).String()
	}
	return result, nil
}
