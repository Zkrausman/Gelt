package lifecycle

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

const OwnerBTCFloor = "0.000207247"

// time.Parse silently truncates fractional seconds beyond nanoseconds.
var carryExcessPrecision = regexp.MustCompile(`[.,][0-9]{10}`)

type carrySnapshot struct {
	At          string         `json:"at"`
	Tier3Locked bool           `json:"tier3_locked"`
	Settled     *money.Decimal `json:"settled_cash_usd"`
	Sweep       *money.Decimal `json:"pending_sweep_usd"`
	Dividend    *money.Decimal `json:"pending_dividend_usd"`
	ETF         *money.Decimal `json:"etf_value_usd"`
	Crypto      *money.Decimal `json:"crypto_strategy_value_usd"`
	OwnerBTC    *money.Decimal `json:"owner_btc"`
	TotalBTC    *money.Decimal `json:"total_btc"`
}

// CarryDecision separates the book mark from the balance that can trip the
// breaker. SleeveAvailable is the maximum for one new sleeve, never a grant.
type CarryDecision struct {
	At              time.Time     `json:"at"`
	Settled         money.Decimal `json:"settled_cash_usd"`
	Pending         money.Decimal `json:"pending_usd"`
	BookEquity      money.Decimal `json:"book_equity_usd"`
	BreakerEquity   money.Decimal `json:"breaker_equity_usd"`
	BreakerLatched  bool          `json:"breaker_latched"`
	SleeveAvailable money.Decimal `json:"sleeve_available_usd"`
	StrategyBTC     money.Decimal `json:"strategy_btc"`
}

type CarryReport struct {
	Tier3Locked    bool            `json:"tier3_locked"`
	OwnerBTC       string          `json:"owner_btc"`
	BreakerLatched bool            `json:"breaker_latched"`
	Decisions      []CarryDecision `json:"decisions"`
}

// EvaluateCarryGuard checks complete synthetic balances, not cash deltas.
// A falling pending balance never implies a credit. Persist the final latch
// as prior_breaker_latched when continuing with another fixture.
func EvaluateCarryGuard(raw []byte) (CarryReport, error) {
	var input struct {
		Source    string          `json:"source"`
		Prior     *bool           `json:"prior_breaker_latched"`
		Snapshots []carrySnapshot `json:"snapshots"`
	}
	// All fixture tokens are plain ASCII. Unicode case folding in encoding/json
	// can otherwise map a second key (e.g. long s) onto an existing balance
	// even when the lowercase duplicate check in decode sees different keys.
	nonPlain := bytes.IndexFunc(raw, func(r rune) bool { return r == '\\' || r >= utf8.RuneSelf })
	if nonPlain >= 0 || decode(raw, &input, true) != nil || input.Source != "synthetic" || input.Prior == nil || len(input.Snapshots) == 0 {
		return CarryReport{}, errors.New("invalid synthetic carry guard fixture")
	}
	report := CarryReport{Tier3Locked: true, OwnerBTC: OwnerBTCFloor, BreakerLatched: *input.Prior}
	var previous time.Time
	for i, s := range input.Snapshots {
		if carryExcessPrecision.MatchString(s.At) {
			return CarryReport{}, fmt.Errorf("snapshot %d: timestamp exceeds nanosecond precision", i)
		}
		at, err := time.Parse(time.RFC3339Nano, s.At)
		if err != nil || !at.After(previous) {
			return CarryReport{}, fmt.Errorf("snapshot %d: expected increasing timestamp", i)
		}
		d, err := s.evaluate(report.BreakerLatched)
		if err != nil {
			return CarryReport{}, fmt.Errorf("snapshot %d: %w", i, err)
		}
		d.At = at.UTC()
		report.Decisions = append(report.Decisions, d)
		report.BreakerLatched = d.BreakerLatched
		previous = at
	}
	return report, nil
}

func (s carrySnapshot) evaluate(latched bool) (CarryDecision, error) {
	if !s.Tier3Locked {
		return CarryDecision{}, ErrTier3
	}
	for _, v := range []*money.Decimal{s.Settled, s.Sweep, s.Dividend, s.ETF, s.Crypto, s.OwnerBTC, s.TotalBTC} {
		// Exclude journal-only recurring fractions from the decimal fixture.
		if v == nil || v.Sign() < 0 || strings.Contains(v.String(), "/") {
			return CarryDecision{}, errors.New("expected nonnegative decimal balances")
		}
	}
	if *s.OwnerBTC != money.MustParse(OwnerBTCFloor) || s.TotalBTC.Cmp(*s.OwnerBTC) < 0 {
		return CarryDecision{}, errors.New("invalid owner BTC custody")
	}
	profile := Small500()
	free := s.Settled.Sub(profile.ReserveUSD())
	if free.Sign() < 0 {
		return CarryDecision{}, errors.New("settled cash below reserve")
	}
	equity := s.Settled.Add(*s.ETF).Add(*s.Crypto)
	pending := s.Sweep.Add(*s.Dividend)
	book := equity.Add(pending)
	if !equity.Valid() || !pending.Valid() || !book.Valid() {
		return CarryDecision{}, errors.New("carry balance out of range")
	}
	d := CarryDecision{
		Settled: *s.Settled, Pending: pending, BookEquity: book, BreakerEquity: equity,
		BreakerLatched: latched || equity.Cmp(profile.Halt) <= 0, StrategyBTC: s.TotalBTC.Sub(*s.OwnerBTC),
	}
	if !d.BreakerLatched {
		d.SleeveAvailable = free
		if free.Cmp(money.Int(225)) > 0 {
			d.SleeveAvailable = money.Int(225)
		}
	}
	return d, nil
}
