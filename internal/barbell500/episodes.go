package barbell500

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"gelt/internal/money"
)

// DrawdownEpisode spans a high-water mark and the first return to that
// equity or higher. DrawdownPct is a fraction of peak equity (0.1 is 10%).
type DrawdownEpisode struct {
	PeakDate             string        `json:"peak_date"`
	TroughDate           string        `json:"trough_date"`
	RecoveryDate         string        `json:"recovery_date"`
	Recovered            bool          `json:"recovered"`
	PeakEquity           money.Decimal `json:"peak_equity"`
	TroughEquity         money.Decimal `json:"trough_equity"`
	DrawdownPct          money.Decimal `json:"drawdown_pct"`
	PeakToTroughSessions int           `json:"peak_to_trough_sessions"`
	DurationSessions     int           `json:"duration_sessions"`
}

// ComputeDrawdownEpisodes consumes strictly increasing UTC bucket starts
// (Unix seconds) and exact post-cost marks. Count elapsed observations,
// including the recovery or last observation, excluding the peak itself.
// Use the last high before a decline and the first occurrence of a low.
func ComputeDrawdownEpisodes(dates []int64, equities []money.Decimal) ([]DrawdownEpisode, error) {
	if len(dates) != len(equities) || !validDates(dates, false) {
		return nil, errInvalid
	}
	date := func(i int) string { return time.Unix(dates[i], 0).UTC().Format(time.DateOnly) }
	episodes := []DrawdownEpisode{}
	peak, trough := 0, 0
	for i, equity := range equities {
		if !equity.Valid() || equity.Sign() <= 0 {
			return nil, errInvalid
		}
		recovered := equity.Cmp(equities[peak]) >= 0
		if equity.Cmp(equities[trough]) < 0 {
			trough = i
		}
		if trough != peak && (recovered || i == len(equities)-1) {
			high, low := equities[peak], equities[trough]
			depth := high.Sub(low).Quo(high)
			if !depth.Valid() {
				return nil, errInvalid
			}
			episode := DrawdownEpisode{
				PeakDate: date(peak), TroughDate: date(trough), Recovered: recovered,
				PeakEquity: high, TroughEquity: low, DrawdownPct: depth,
				PeakToTroughSessions: trough - peak, DurationSessions: i - peak,
			}
			if recovered {
				episode.RecoveryDate = date(i)
			}
			episodes = append(episodes, episode)
		}
		if recovered {
			peak, trough = i, i
		}
	}
	return episodes, nil
}

// ForwardEquities observes a separate pair of books. SimulateForward owns
// the summary and exposes only its final mark. Use the same sleeve, signal,
// control and latch functions in one linear pass, with no prefix replays.
// Refuse to publish if the observed account diverges from the summary.
func ForwardEquities(etf ForwardETF, crypto Tape, inverse bool, summary Forward) ([]money.Decimal, error) {
	days := crypto.Sessions
	if !validDates(days, true) || (crypto.Source != "coinbase" && crypto.Source != "synthetic") {
		return nil, errInvalid
	}
	c, err := parseRows(crypto, true)
	if err != nil {
		return nil, err
	}
	c.volCap = true
	through := time.Unix(days[len(days)-1]+day, 0).UTC()
	e, dates, err := forwardETF(etf, through)
	if err != nil {
		return nil, err
	}
	books := invBooks{book(e, 1), book(c, 1)}
	if inverse {
		books = invPair(e, c, 1)
	}
	control := invPair(e, c, 1)
	equal := invLimits{capUSD, capUSD}
	limits := equal
	var history [2][]money.Decimal
	var signal string
	a := audit{high: money.Int(500)}
	completed := 0
	for completed < len(dates) && dates[completed].Unix() < days[0] {
		completed++
	}
	marks := make([]money.Decimal, len(days))
	for i, ts := range days {
		j, session := e.index[ts]
		if !session {
			j = -1
		}
		index := [2]int{j, i}
		var targets [2]string
		resize := false
		if !a.Halted {
			if completed >= 60 && i >= 55 {
				if session {
					targets[0] = lowVolWinner(e, j)
				}
				targets[1] = c.choose(i, books[1].held)
			}
			if inverse {
				if session && i > 20 && a.Final == a.high && books.equity(index).Cmp(a.high) >= 0 {
					limits = invSplit(invVariance(history[0]), invVariance(history[1]))
					resize = true
				}
				if completed >= 60 && i >= 55 {
					signal = c.choose(i, signal)
				}
				if err := control.executeForward(index, [2]string{targets[0], signal}, equal, false); err != nil {
					return nil, err
				}
				for k, b := range control {
					history[k] = append(history[k], b.mark)
				}
			}
		}
		if err := books.executeForward(index, targets, limits, resize); err != nil {
			return nil, err
		}
		marks[i] = books.equity(index)
		if err := a.record(ts, marks[i]); err != nil {
			return nil, err
		}
		a.Halted = a.Halted || a.hard || a.peak
		if session {
			completed++
		}
	}
	if summary.AsOf != through || summary.Equity != a.Final || summary.MaxDDPct != a.MaxDD.Mul(money.Int(100)) ||
		summary.ETFCap != limits[0] || summary.CryptoCap != limits[1] || summary.ETFHeld != books[0].held ||
		summary.CryptoHeld != books[1].held || (summary.BreakerTrips == 1) != a.Halted || summary.ETFBarsProcessed != completed {
		return nil, errInvalid
	}
	return marks, nil
}

// EpisodeValue is an exact positive wire value. Finite decimals are
// canonical decimal strings. Recurring values use two integer strings,
// keeping both binary rounding and slash fractions out of the display.
type EpisodeValue struct{ value money.Decimal }

type episodeRatio struct {
	Numerator   string `json:"numerator"`
	Denominator string `json:"denominator"`
}

func NewEpisodeValue(d money.Decimal) EpisodeValue { return EpisodeValue{d} }

func (v EpisodeValue) Decimal() money.Decimal { return v.value }

func (v EpisodeValue) MarshalJSON() ([]byte, error) {
	if !v.value.Valid() || v.value.Sign() <= 0 {
		return nil, errInvalid
	}
	n, d, recurring := strings.Cut(v.value.String(), "/")
	if recurring {
		return json.Marshal(episodeRatio{n, d})
	}
	return json.Marshal(n)
}

func (v *EpisodeValue) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 || len(raw) > 4200 {
		return errInvalid
	}
	var d money.Decimal
	if raw[0] == '{' {
		var ratio episodeRatio
		if json.Unmarshal(raw, &ratio) != nil {
			return errInvalid
		}
		// The journal decoder checks the reduced form and rejects zero
		// denominators, decimal aliases and out-of-range values.
		encoded, err := json.Marshal(ratio.Numerator + "/" + ratio.Denominator)
		if err != nil || json.Unmarshal(encoded, &d) != nil {
			return errInvalid
		}
	} else if json.Unmarshal(raw, &d) != nil {
		return errInvalid
	}
	next := NewEpisodeValue(d)
	canonical, err := next.MarshalJSON()
	if err != nil || !bytes.Equal(raw, canonical) {
		return errInvalid
	}
	*v = next
	return nil
}
