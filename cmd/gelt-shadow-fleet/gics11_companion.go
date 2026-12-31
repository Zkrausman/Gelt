package main

import (
	"encoding/json"
	"flag"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

const gics11Op = "simulate-gics11-forward"

var gics11Universe = [...]string{
	"BIL", "GLD", "IEF", "SPY", "TLT", "XLB", "XLC", "XLE",
	"XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY",
}

type gics11Receipt struct {
	Schema      string        `json:"schema"`
	Source      string        `json:"source"`
	Route       string        `json:"route"`
	Tier3Locked bool          `json:"tier3_locked"`
	Status      string        `json:"status"`
	Cap         string        `json:"etf_cap_usd"`
	Reserve     string        `json:"reserve_usd"`
	Breaker     string        `json:"breaker_usd"`
	Frames      []gics11Frame `json:"frames"`
}

type gics11Frame struct {
	Date      string            `json:"date"`
	Equity    string            `json:"equity_usd"`
	Peak      string            `json:"peak_usd"`
	Cash      string            `json:"cash_usd"`
	Requested map[string]string `json:"requested_usd"`
	Halted    bool              `json:"breaker_halted"`
	Targets   map[string]string `json:"targets_usd"`
	Allocated string            `json:"etf_usd"`
	Remaining string            `json:"remaining_cash_usd"`
}

var gics11USD = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,2})?$`)

func gics11Amount(s string) (money.Decimal, error) {
	if !gics11USD.MatchString(s) {
		return money.Decimal{}, errOperator
	}
	return money.Parse(s)
}

func gics11Targets(legs []string) (map[string]string, money.Decimal, error) {
	requested := make(map[string]string)
	var total money.Decimal
	for _, leg := range legs {
		symbol, value, ok := strings.Cut(leg, "=")
		if !ok || !slices.Contains(gics11Universe[:], symbol) || requested[symbol] != "" {
			return nil, money.Decimal{}, errOperator
		}
		amount, err := gics11Amount(value)
		if err != nil || amount.Cmp(money.Int(100)) < 0 {
			return nil, money.Decimal{}, errOperator
		}
		total = total.Add(amount)
		requested[symbol] = amount.Fixed(2)
	}
	return requested, total, nil
}

// Each snapshot supplies the whole proposed ETF book and the settled cash
// backing it, including the reserve. Only the peak and halt carry forward.
func gics11Forward(source string, frames []string) (gics11Receipt, error) {
	// Require a synthetic stamp even before 2025-09-11. There is no historical
	// or observed-data input path on either side of the sealed boundary.
	if source != "synthetic" || len(frames) == 0 {
		return gics11Receipt{}, errOperator
	}
	capUSD, reserve, breaker := money.Int(225), money.Int(50), money.Int(425)
	r := gics11Receipt{
		Schema: "gelt.gics11.forward.v1", Source: source, Route: barbell500.Route,
		Tier3Locked: true, Status: "NOT_QUALIFIED", Cap: capUSD.Fixed(2),
		Reserve: reserve.Fixed(2), Breaker: breaker.Fixed(2),
	}
	peak, halted := money.Int(500), false
	previous := ""
	for _, raw := range frames {
		fields := strings.Split(raw, ",")
		if len(fields) < 3 || len(fields) > 5 || fields[0] <= previous {
			return gics11Receipt{}, errOperator
		}
		date, err := time.Parse(time.DateOnly, fields[0])
		if err != nil || date.Year() == 0 {
			return gics11Receipt{}, errOperator
		}
		previous = fields[0]
		equity, err := gics11Amount(fields[1])
		if err != nil {
			return gics11Receipt{}, errOperator
		}
		cash, err := gics11Amount(fields[2])
		if err != nil || cash.Cmp(reserve) < 0 || cash.Cmp(equity) > 0 {
			return gics11Receipt{}, errOperator
		}
		requested, total, err := gics11Targets(fields[3:])
		if err != nil || total.Cmp(capUSD) > 0 {
			return gics11Receipt{}, errOperator
		}
		if equity.Cmp(peak) > 0 {
			peak = equity
		}
		halted = halted || equity.Cmp(breaker) <= 0 || equity.Cmp(peak.Mul(money.MustParse("0.85"))) <= 0
		targets := requested
		if halted {
			targets, total = map[string]string{}, money.Int(0)
		}
		remaining := cash.Sub(total)
		if remaining.Cmp(reserve) < 0 {
			return gics11Receipt{}, errOperator
		}
		r.Frames = append(r.Frames, gics11Frame{
			Date: previous, Equity: equity.Fixed(2), Peak: peak.Fixed(2), Cash: cash.Fixed(2),
			Requested: requested, Halted: halted, Targets: targets,
			Allocated: total.Fixed(2), Remaining: remaining.Fixed(2),
		})
	}
	return r, nil
}

func simulateGICS11(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(gics11Op, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"op", "source"} {
		fs.Func(name, "", func(value string) error {
			if value == "" || values[name] != "" {
				return errOperator
			}
			values[name] = value
			return nil
		})
	}
	var frames []string
	fs.Func("frame", "date,equity,cash[,ETF=USD[,ETF=USD]]", func(v string) error {
		frames = append(frames, v)
		return nil
	})
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != gics11Op || args[len(args)-1] == "--" {
		return errOperator
	}
	r, err := gics11Forward(values["source"], frames)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(r)
}
