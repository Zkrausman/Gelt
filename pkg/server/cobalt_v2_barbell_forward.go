package server

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

// Match the producer's canonical encoding, including its two history anchors.
// This type is private input. The console never exports holdings or tape hashes.
type barbellForwardReceipt struct {
	Schema           string            `json:"schema"`
	CryptoSHA        string            `json:"crypto_tape_sha256"`
	ETFSHA           string            `json:"etf_tape_sha256"`
	Strategy         string            `json:"strategy"`
	Mode             string            `json:"mode"`
	State            string            `json:"state"`
	AsOf             time.Time         `json:"as_of"`
	Tier3Locked      bool              `json:"tier3_locked"`
	Route            string            `json:"route"`
	Status           string            `json:"status"`
	Equity           money.WireDecimal `json:"equity"`
	Reserve          money.WireDecimal `json:"reserve_cash"`
	ETFCap           money.WireDecimal `json:"etf_cap"`
	CryptoCap        money.WireDecimal `json:"crypto_cap"`
	MaxDDPct         money.WireDecimal `json:"max_dd_pct"`
	BreakerTrips     int               `json:"breaker_trips"`
	ETFHeld          string            `json:"etf_held"`
	CryptoHeld       string            `json:"crypto_held"`
	BarsProcessed    int               `json:"bars_processed"`
	ETFBarsProcessed int               `json:"etf_bars_processed"`
	CryptoFirstDate  time.Time         `json:"crypto_first_date"`
	ETFFirstDate     time.Time         `json:"etf_first_date"`
	// Omit only a nil slice from legacy anchored receipts. A published
	// empty array must survive the canonical byte comparison.
	DrawdownEpisodes []barbellForwardEpisode `json:"drawdown_episodes,omitzero"`
}

// Decode only for canonical input validation. The public projection
// continues to carry the aggregate drawdown and no episode history.
type barbellForwardEpisode struct {
	PeakDate             string                  `json:"peak_date"`
	TroughDate           string                  `json:"trough_date"`
	RecoveryDate         string                  `json:"recovery_date"`
	Recovered            bool                    `json:"recovered"`
	PeakEquity           barbell500.EpisodeValue `json:"peak_equity"`
	TroughEquity         barbell500.EpisodeValue `json:"trough_equity"`
	DrawdownPct          barbell500.EpisodeValue `json:"drawdown_pct"`
	PeakToTroughSessions int                     `json:"peak_to_trough_sessions"`
	DurationSessions     int                     `json:"duration_sessions"`
}

type barbellForwardView struct {
	Tier3Locked bool               `json:"tier3_locked"`
	Route       string             `json:"route"`
	OwnerFloor  string             `json:"owner_btc_floor"`
	Fixed       barbellForwardBook `json:"fixed"`
	InvVol      barbellForwardBook `json:"invvol"`
}

type barbellForwardBook struct {
	Status       string            `json:"status"`
	State        string            `json:"state,omitempty"`
	AsOf         time.Time         `json:"as_of,omitzero"`
	Bars         int               `json:"bars_processed,omitempty"`
	Equity       money.WireDecimal `json:"equity_usd,omitzero"`
	NetReturnPct money.WireDecimal `json:"net_return_pct,omitzero"`
	MaxDDPct     money.WireDecimal `json:"max_dd_pct,omitzero"`
	Breaker      string            `json:"breaker_state,omitempty"`
}

func (c *console) barbellForward(now time.Time) barbellForwardView {
	return barbellForwardView{
		Tier3Locked: true, Route: router.ShadowOnly, OwnerFloor: router.OwnerBTCFloor,
		Fixed:  readForwardBook(c.fixedPath, "fixed", now),
		InvVol: readForwardBook(c.invVolPath, "invvol", now),
	}
}

// Match the forward publisher’s 512 KiB bound, independently of benchmarks.
const barbellForwardLimit = 512 << 10

// Pin the private directory across the read. Reopen from the absolute
// path afterwards to catch directory replacement as well as file changes.
func readForwardReceipt(path string) []byte {
	name := filepath.Base(path)
	root := forwardRoot(path, name)
	if root == nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	parent, err := root.Stat(".")
	if err != nil || !clockPrivate(parent, os.ModeDir|0700) {
		return nil
	}
	before, err := root.Lstat(name)
	if err != nil || !clockPrivate(before, 0600) || before.Size() <= 0 || before.Size() > barbellForwardLimit {
		return nil
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !clockPrivate(opened, 0600) || !clockUnchanged(before, opened) {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, opened.Size()+1))
	if err != nil || int64(len(raw)) != opened.Size() || !forwardUnchanged(path, parent, opened) {
		return nil
	}
	return raw
}

func forwardUnchanged(path string, parent, opened os.FileInfo) bool {
	name := filepath.Base(path)
	current := forwardRoot(path, name)
	if current == nil {
		return false
	}
	defer func() { _ = current.Close() }()
	after, err := current.Lstat(name)
	if err != nil || !clockPrivate(after, 0600) || !clockUnchanged(opened, after) {
		return false
	}
	dir, err := current.Stat(".")
	return err == nil && clockPrivate(dir, os.ModeDir|0700) && clockUnchanged(parent, dir)
}

func readForwardBook(path, mode string, now time.Time) barbellForwardBook {
	missing := barbellForwardBook{Status: "UNAVAILABLE"}
	raw := readForwardReceipt(path)
	var r barbellForwardReceipt
	if len(raw) == 0 || json.Unmarshal(raw, &r) != nil {
		return missing
	}
	// As in readBarbellForward, the exact byte comparison rejects omitted,
	// duplicate, unknown, case-folded and null fields, even for zero values.
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, canonical) || !r.valid(mode, now) {
		return missing
	}
	return r.project()
}

func (r barbellForwardReceipt) valid(mode string, now time.Time) bool {
	strategy := "barbell500-volcap-lowvol"
	if mode == "invvol" {
		strategy += "-invvol"
	}
	return r.Schema == "gelt.barbell.forward.v1" && r.Mode == mode && r.Strategy == strategy &&
		r.Tier3Locked && r.Route == router.ShadowOnly && r.Status == "NOT_QUALIFIED" &&
		datasetDigest.MatchString(r.CryptoSHA) && datasetDigest.MatchString(r.ETFSHA) &&
		slices.Contains([]string{"warmup", "active", "breaker_halted"}, r.State) &&
		r.BreakerTrips >= 0 && r.BreakerTrips <= 1 && (r.State == "breaker_halted") == (r.BreakerTrips == 1) &&
		slices.Contains([]string{"", "BTC/USD", "ETH/USD"}, r.CryptoHeld) &&
		(r.ETFHeld == "" || r.ETFHeld != "SPY" && slices.Contains(etfshadow.Symbols(), r.ETFHeld)) &&
		!r.AsOf.After(now) && r.validHistory()
}

func (r barbellForwardReceipt) validHistory() bool {
	if r.AsOf.Location() != time.UTC || r.AsOf != r.AsOf.Truncate(24*time.Hour) ||
		r.BarsProcessed < 1 || r.BarsProcessed > shadowfleet.CoinbaseLimit ||
		r.CryptoFirstDate != r.AsOf.AddDate(0, 0, -r.BarsProcessed) || r.ETFBarsProcessed < 1 ||
		(r.State == "warmup") != (r.BarsProcessed < 55 || r.ETFBarsProcessed < 60) {
		return false
	}
	// Sessions needs at least 120 closes. Match the publisher's bootstrap
	// window before July 2025, where there are no early closes.
	through := r.AsOf
	bootstrap := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	if through.Before(bootstrap) {
		through = bootstrap
	}
	dates, err := etfshadow.Sessions(through)
	if err != nil {
		return false
	}
	for len(dates) > 0 && dates[len(dates)-1].After(r.AsOf) {
		dates = dates[:len(dates)-1]
	}
	return r.ETFBarsProcessed <= len(dates) &&
		r.ETFFirstDate.Location() == time.UTC &&
		r.ETFFirstDate.Equal(dates[len(dates)-r.ETFBarsProcessed].Truncate(24*time.Hour))
}

func (r barbellForwardReceipt) project() barbellForwardBook {
	missing := barbellForwardBook{Status: "UNAVAILABLE"}
	equity, err := money.Parse(r.Equity.String())
	if err != nil || equity.Fixed(2) != r.Equity.String() || equity.Cmp(money.Int(50)) < 0 || r.Reserve.String() != "50.00" {
		return missing
	}
	etf, err := money.Parse(r.ETFCap.String())
	if err != nil || etf.Fixed(2) != r.ETFCap.String() || etf.Cmp(money.Int(150)) < 0 ||
		etf.Cmp(money.Int(300)) > 0 || r.Mode == "fixed" && etf != money.Int(225) ||
		money.Int(450).Sub(etf).Fixed(2) != r.CryptoCap.String() {
		return missing
	}
	dd, err := money.Parse(r.MaxDDPct.String())
	if err != nil || dd.Fixed(6) != r.MaxDDPct.String() || dd.Sign() < 0 || dd.Cmp(money.Int(100)) > 0 ||
		r.State == "warmup" && (equity != money.Int(500) || !dd.IsZero() || etf != money.Int(225) || r.ETFHeld != "" || r.CryptoHeld != "") {
		return missing
	}
	// One cent on the published $500 base is exactly 0.002 percentage points.
	net, err := money.NewWireDecimal(equity.Sub(money.Int(500)).Quo(money.Int(5)), 3)
	if err != nil {
		return missing
	}
	breaker := "ARMED"
	if r.BreakerTrips == 1 {
		breaker = "TRIPPED" // The latch says nothing about remaining holdings.
	}
	return barbellForwardBook{
		Status: r.Status, AsOf: r.AsOf, State: r.State, Bars: r.BarsProcessed,
		Equity: r.Equity, NetReturnPct: net, MaxDDPct: r.MaxDDPct, Breaker: breaker,
	}
}
