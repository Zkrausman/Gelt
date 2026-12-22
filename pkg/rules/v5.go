package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"time"
)

type hourlyPacket struct {
	Schema   string `json:"schema"`
	Venue    string `json:"venue"`
	Symbol   string `json:"symbol"`
	Frame    string `json:"timeframe"`
	Position string `json:"position"`
	Cash     string `json:"cash"`
	Hold     int    `json:"min_hold_hours"`
	Cooldown int    `json:"cooldown_hours"`
	Start    int    `json:"session_utc_start"`
	End      int    `json:"session_utc_end"`
	ATR      int    `json:"atr_period"`
	Trail    int    `json:"atr_trail_mult_bps"`
	Signals  []vote `json:"signals"`
}

// V5 is an offline hourly long/cash profile.
type V5 struct{ p hourlyPacket }

func validHourly(v vote, period int) bool {
	switch v.Kind {
	case "sma_cross", "ema_cross", "rsi14":
		return v.valid()
	case "donchian_channel":
		v.Kind = "channel"
		return v.valid()
	case "atr_breakout":
		return period > 0 && v.N >= 1 && v.N <= 365 && v.M >= 1 && v.M <= 100000
	}
	return false
}

// CompileV5 requires every field, including disabled controls.
func CompileV5(raw []byte) (V5, error) {
	var p hourlyPacket
	bad := errors.New("invalid v5 packet")
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !uniqueValue(d, true) || d.Decode(new(any)) != io.EOF || json.Unmarshal(raw, &p) != nil {
		return V5{}, bad
	}
	canonical, _ := json.Marshal(p)
	if !bytes.Equal(sortedJSON(raw), sortedJSON(canonical)) || p.Schema != "crypto-rules/v5" || p.Venue != "alpaca" || (p.Frame != "1h" && p.Frame != "1Hour") || p.Position != "LONG" ||
		!ShadowSymbol(p.Symbol) || (p.Cash != "zero" && p.Cash != "dated") || p.Hold < 0 || p.Cooldown < 0 ||
		p.Start < 0 || p.Start > 23 || p.End < 0 || p.End > 23 || len(p.Signals) < 1 || len(p.Signals) > 8 ||
		(p.ATR != 0 && (p.ATR < 7 || p.ATR > 72)) || (p.Trail != 0 && (p.ATR == 0 || p.Trail < 5000 || p.Trail > 100000)) {
		return V5{}, bad
	}
	seen := map[vote]bool{}
	for _, v := range p.Signals {
		if !validHourly(v, p.ATR) || seen[v] {
			return V5{}, bad
		}
		seen[v] = true
	}
	return V5{p}, nil
}

type HourV5 struct {
	Symbol                 string
	TS, Known              time.Time // UTC open and availability of the completed bar
	Open, High, Low, Close *big.Rat
}

type CarryV5 struct {
	TS, Known time.Time
	Return    *big.Rat
}

// StepV5 reports the previous close's raw majority, the resulting position
// and per-unit adverse fill and taker fee (both nil when unchanged).
type StepV5 struct {
	TS                    time.Time
	Signal, Long, Stopped bool
	Fill, Fee, Carry      *big.Rat
}

func (p hourlyPacket) inSession(h int) bool {
	if p.Start < p.End {
		return h >= p.Start && h < p.End
	}
	return h >= p.Start || h < p.End
}

func validHour(b HourV5, symbol string, prev, now time.Time) bool {
	end := b.TS.Add(time.Hour)
	_, offset := b.TS.Zone()
	return b.Symbol == symbol && !b.TS.IsZero() && offset == 0 && b.TS.Equal(b.TS.Truncate(time.Hour)) &&
		(prev.IsZero() || b.TS.Equal(prev.Add(time.Hour))) && !end.After(now) && !b.Known.IsZero() && !b.Known.Before(end) && !b.Known.After(now) &&
		b.Low != nil && b.Open != nil && b.Close != nil && b.High != nil && b.Low.Sign() > 0 && b.Low.Cmp(b.Open) <= 0 && b.Low.Cmp(b.Close) <= 0 && b.High.Cmp(b.Open) >= 0 && b.High.Cmp(b.Close) >= 0
}

func scaledV5(x *big.Rat, bp int) *big.Rat {
	return new(big.Rat).Mul(x, big.NewRat(int64(bp), 10000))
}

// Wilder smoothing seeded by the arithmetic mean, first range high-low.
func updateATR(b []DayV4, period int, prev *big.Rat) *big.Rat {
	if period == 0 {
		return nil
	}
	last := b[len(b)-1]
	hi, lo := last.High, last.Low
	if len(b) > 1 {
		c := b[len(b)-2].Close
		if c.Cmp(hi) > 0 {
			hi = c
		}
		if c.Cmp(lo) < 0 {
			lo = c
		}
	}
	tr := new(big.Rat).Sub(hi, lo)
	if prev == nil {
		return tr
	}
	return average(prev, tr, 1, int64(min(len(b), period)))
}

func hourlyVote(s *latch, b []DayV4, v vote, priorATR *big.Rat, period int) bool {
	if v.Kind == "donchian_channel" {
		v.Kind = "channel"
	}
	if v.Kind != "atr_breakout" {
		return s.update(b, v)
	}
	i := len(b) - 1
	if i < v.N || i < period {
		return false
	}
	c := b[i].Close
	prior := b[i-v.N : i]
	if s.long {
		s.long = channel(prior, c, vote{Kind: "channel", N: v.N, M: v.N}, true)
	} else {
		threshold := new(big.Rat).Sub(c, scaledV5(priorATR, v.M))
		s.long = channel(prior, threshold, vote{Kind: "channel", N: v.N, M: v.N}, false)
	}
	return true
}

type hourlyBook struct {
	long        bool
	entry, exit int
	peak, stop  *big.Rat
}

func (book *hourlyBook) trade(p hourlyPacket, i int, b HourV5, prior DayV4, atr *big.Rat, signal bool, slip int) StepV5 {
	step := StepV5{TS: b.TS, Signal: signal, Long: book.long, Carry: new(big.Rat)}
	if book.long && p.Trail > 0 {
		if prior.High.Cmp(book.peak) > 0 {
			book.peak = prior.High
		}
		candidate := new(big.Rat).Sub(book.peak, scaledV5(atr, p.Trail))
		if book.stop == nil || candidate.Cmp(book.stop) > 0 {
			book.stop = candidate
		}
		step.Stopped = prior.Close.Cmp(book.stop) <= 0
	}
	if book.long {
		if step.Stopped || (!signal && i-book.entry >= p.Hold) {
			book.long = false
			book.exit = i
			step.Fill = scaledV5(b.Open, 10000-slip)
		}
	} else if signal && p.inSession(b.TS.Hour()) && (book.exit == 0 || i-book.exit >= p.Cooldown) {
		book.long = true
		book.entry = i
		book.peak, book.stop = b.Open, nil
		step.Fill = scaledV5(b.Open, 10000+slip)
	}
	if step.Fill != nil {
		step.Fee = scaledV5(step.Fill, 25)
	}
	step.Long = book.long
	return step
}

// Replay models H-1 close to H open. Fail closed if a required completed
// candle was actually known later. Start is the first scored open index.
func (r V5) Replay(b []HourV5, start, slip int, rates []CarryV5, now time.Time) ([]StepV5, error) {
	p := r.p
	bad := errors.New("invalid v5 tape, costs, carry or warmup")
	if len(p.Signals) == 0 || start < 1 || start >= len(b) || start < p.ATR || (slip != 5 && slip != 10 && slip != 15) ||
		(p.Cash == "zero" && len(rates) != 0) || (p.Cash == "dated" && len(rates) != len(b)-start) {
		return nil, bad
	}
	states := make([]latch, len(p.Signals))
	history := make([]DayV4, 0, len(b))
	var book hourlyBook
	var atr *big.Rat
	var prev time.Time
	var steps []StepV5
	for i, bar := range b {
		if !validHour(bar, p.Symbol, prev, now) {
			return nil, bad
		}
		prev = bar.TS
		if i == 0 {
			continue
		}
		prior := b[i-1]
		if prior.Known.After(bar.TS) {
			return nil, bad
		}
		candle := DayV4{High: prior.High, Low: prior.Low, Close: prior.Close}
		history = append(history, candle)
		count := 0
		for j, v := range p.Signals {
			if !hourlyVote(&states[j], history, v, atr, p.ATR) && i >= start {
				return nil, bad
			}
			if states[j].long {
				count++
			}
		}
		atr = updateATR(history, p.ATR, atr)
		if i < start {
			continue
		}
		step := book.trade(p, i, bar, candle, atr, count*2 > len(states), slip)
		if p.Cash == "dated" {
			rate := rates[i-start]
			if !rate.TS.Equal(bar.TS) || rate.Known.IsZero() || rate.Known.After(bar.TS) || rate.Return == nil || rate.Return.Cmp(big.NewRat(-1, 1)) <= 0 {
				return nil, bad
			}
			if !step.Long {
				step.Carry.Set(rate.Return)
			}
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// ShadowSignal consumes one completed prior candle per open. It shares the
// vote, ATR and trading latches with Replay, warming until all votes are ready.
// The shadow ledger prices and charges the resulting trade from its manifest.
func (r V5) ShadowSignal() (func(DayV4, time.Time, *big.Rat) bool, error) {
	p := r.p
	if p.Cash != "zero" {
		return nil, errors.New("shadow has no dated carry tape")
	}
	states := make([]latch, len(p.Signals))
	var history []DayV4
	var index int
	var book hourlyBook
	var atr *big.Rat
	return func(prior DayV4, at time.Time, open *big.Rat) bool {
		index++
		history = append(history[max(0, len(history)-365):], prior)
		ready, count := len(history) >= p.ATR, 0
		for j, v := range p.Signals {
			if !hourlyVote(&states[j], history, v, atr, p.ATR) {
				ready = false
			}
			if states[j].long {
				count++
			}
		}
		atr = updateATR(history, p.ATR, atr)
		if !ready {
			return false
		}
		return book.trade(p, index, HourV5{TS: at, Open: open}, prior, atr, count*2 > len(states), 0).Long
	}, nil
}
