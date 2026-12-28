// Package barbellpaper reconciles an offline forward receipt and a frozen Paper snapshot.
package barbellpaper

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// Mirror the publisher's bound without pulling alert adapters into the CLI.
const maxBars = 3650
const cappedCore = "barbell500-lowvol-capped-core-invvol"

var (
	errInput = errors.New("invalid barbell receipt or account snapshot")
	digest   = regexp.MustCompile("^[0-9a-f]{64}$")
)

// Match the publisher's field order. Episodes are opaque reporting metadata.
type forward struct {
	Schema      string            `json:"schema"`
	CryptoSHA   string            `json:"crypto_tape_sha256"`
	ETFSHA      string            `json:"etf_tape_sha256"`
	Strategy    string            `json:"strategy"`
	Mode        string            `json:"mode"`
	State       string            `json:"state"`
	AsOf        time.Time         `json:"as_of"`
	Locked      bool              `json:"tier3_locked"`
	Route       string            `json:"route"`
	Status      string            `json:"status"`
	Equity      string            `json:"equity"`
	Reserve     string            `json:"reserve_cash"`
	ETF         string            `json:"etf_cap"`
	Crypto      string            `json:"crypto_cap"`
	MaxDD       string            `json:"max_dd_pct"`
	Trips       int               `json:"breaker_trips"`
	ETFHeld     string            `json:"etf_held"`
	CryptoHeld  string            `json:"crypto_held"`
	Bars        int               `json:"bars_processed"`
	ETFBars     int               `json:"etf_bars_processed"`
	CryptoFirst time.Time         `json:"crypto_first_date"`
	ETFFirst    time.Time         `json:"etf_first_date"`
	Episodes    []json.RawMessage `json:"drawdown_episodes,omitzero"`
}

type snapshot struct {
	At             time.Time  `json:"at"`
	Equity         string     `json:"equity"`
	Cash           string     `json:"free_cash"`
	Positions      []position `json:"positions"`
	PendingBuys    []string   `json:"pending_buys,omitzero"`
	PendingSource  *source    `json:"pending_source,omitempty"`
	PendingPricing *collars   `json:"pending_pricing,omitempty"`
}

// For a pending buy reported outside the current journal, reconstruct its
// original client ID from the decision inputs before attempting a cancel.
type source struct {
	Receipt forward  `json:"receipt"`
	Before  snapshot `json:"before"`
}

type position struct {
	Symbol    string `json:"symbol"`
	Qty       string `json:"qty"`
	Available string `json:"available"`
	Price     string `json:"price"`
}

func canonical(raw []byte, dest any) bool {
	if json.Unmarshal(raw, dest) != nil {
		return false
	}
	encoded, err := json.Marshal(dest)
	var compact bytes.Buffer
	return err == nil && json.Compact(&compact, raw) == nil && bytes.Equal(compact.Bytes(), encoded)
}

func amount(text string, scale int) (money.Decimal, bool) {
	if _, err := money.ParseWireDecimal(text); err != nil {
		return money.Decimal{}, false
	}
	d, err := money.Parse(text)
	return d, err == nil && d.Sign() >= 0 && d.Cmp(money.Int(1_000_000_000_000)) < 0 && d.Fixed(scale) == text
}

func isETF(s string) bool    { return s != "SPY" && slices.Contains(etfshadow.Symbols(), s) }
func isCrypto(s string) bool { return s == "BTC/USD" || s == "ETH/USD" }

func (f forward) valid() bool {
	equity, ok := amount(f.Equity, 2)
	dd, okDD := amount(f.MaxDD, 6)
	if !ok || equity.Cmp(money.Int(50)) < 0 || !okDD || dd.Cmp(money.Int(100)) > 0 ||
		f.Schema != "gelt.barbell.forward.v1" || f.Strategy != "barbell500-volcap-lowvol-invvol" && f.Strategy != cappedCore ||
		f.Mode != "invvol" || !f.Locked || f.Route != barbell500.Route || f.Status != "NOT_QUALIFIED" ||
		!digest.MatchString(f.ETFSHA) || !digest.MatchString(f.CryptoSHA) || f.Reserve != "50.00" ||
		f.ETFHeld != "" && !isETF(f.ETFHeld) || f.CryptoHeld != "" && !isCrypto(f.CryptoHeld) ||
		f.AsOf.Location() != time.UTC || f.AsOf != f.AsOf.Truncate(24*time.Hour) ||
		f.Bars < 1 || f.Bars > maxBars || f.CryptoFirst != f.AsOf.AddDate(0, 0, -f.Bars) ||
		f.ETFBars < 1 || !slices.Contains([]string{"warmup", "active", "breaker_halted"}, f.State) ||
		(f.State == "warmup") == barbell500.ForwardReady(f.ETFBars, f.Bars, f.Strategy == cappedCore) ||
		f.Trips < 0 || f.Trips > 1 || (f.State == "breaker_halted") != (f.Trips == 1) {
		return false
	}
	if f.State == "warmup" && (f.ETFHeld != "" || f.CryptoHeld != "" || f.ETF != "225.00" || !dd.IsZero() || equity != money.Int(500)) {
		return false
	}
	dates, err := sessions(f.AsOf)
	return err == nil && f.ETFBars <= len(dates) && f.ETFFirst.Location() == time.UTC &&
		f.ETFFirst.Equal(dates[len(dates)-f.ETFBars].Truncate(24*time.Hour))
}

// The publisher bootstraps the first 120 closes from July. No early closes
// precede that cutoff. Sessions returns midnight New York in UTC.
func sessions(at time.Time) ([]time.Time, error) {
	bootstrap := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	if !at.Before(bootstrap) {
		return etfshadow.Sessions(at)
	}
	dates, err := etfshadow.Sessions(bootstrap)
	for len(dates) > 0 && dates[len(dates)-1].Add(16*time.Hour).After(at) {
		dates = dates[:len(dates)-1]
	}
	return dates, err
}

func nyseOpen(at time.Time) bool {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		return false
	}
	local := at.In(ny)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, ny)
	if at.Before(day.Add(9*time.Hour+30*time.Minute)) || !at.Before(day.Add(16*time.Hour)) {
		return false
	}
	// A close exists today, and has not happened yet (including half days).
	through, err := sessions(day.Add(16 * time.Hour))
	if err != nil || len(through) == 0 || !through[len(through)-1].Equal(day) {
		return false
	}
	now, err := sessions(at)
	return err == nil && len(now) < len(through)
}
