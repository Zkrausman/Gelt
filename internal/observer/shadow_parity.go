package observer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/barbellpaper"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

var errParity = errors.New("shadow parity audit failed")

type parityBook struct {
	name, strategy, mode string
	capped               bool
}

var parityBooks = [...]parityBook{
	{"barbell.forward.json", "barbell500-volcap-lowvol", "fixed", false},
	{"barbell.invvol.forward.json", "barbell500-volcap-lowvol-invvol", "invvol", false},
	{"barbell.cappedcore.forward.json", "barbell500-lowvol-capped-core-fixed", "fixed", true},
	{"barbell.cappedcore.invvol.forward.json", "barbell500-lowvol-capped-core-invvol", "invvol", true},
}

type ShadowParity struct {
	Schema      string `json:"schema"`
	Verdict     string `json:"verdict"`
	Coverage    string `json:"coverage"`
	Reason      string `json:"reason,omitempty"`
	Day         string `json:"as_of,omitempty"`
	Book        string `json:"receipt,omitempty"`
	ReplayBars  int    `json:"replay_bars"`
	Checkpoints int    `json:"matched_checkpoints"`
	Receipts    int    `json:"matched_receipts"`
	Precision   string `json:"equity_precision,omitempty"`
	Drift       string `json:"equity_drift_usd,omitempty"`
	Locked      bool   `json:"tier3_locked"`
	Route       string `json:"route,omitempty"`
	Floor       string `json:"owner_btc_floor,omitempty"`
}

// A producer v1 receipt is one mark. The caller supplies independent
// snapshot bytes at each requested close, never a path inferred from JSON.
type ShadowCheckpoint func(day, name string) ([]byte, error)

func AuditShadowParity(manifest []byte, terminal bool, read ShadowCheckpoint) (ShadowParity, error) {
	r := ShadowParity{Schema: "gelt.shadow.parity.v1", Verdict: "FAIL", Coverage: "daily"}
	if terminal {
		r.Coverage = "terminal_only"
	}
	fail := func(reason string) (ShadowParity, error) { r.Reason = reason; return r, errParity }
	var schema, start, end, route, floor string
	var locked bool
	if read == nil || !soakObject(manifest, map[string]any{
		"schema": &schema, "first_as_of": &start, "last_as_of": &end, "route": &route,
		"tier3_locked": &locked, "owner_btc_floor": &floor,
	}) || schema != "gelt.synthetic.shadow-parity.v1" || barbell500.Route != "ROUTE_SHADOW_ONLY" ||
		route != barbell500.Route || !locked || barbellpaper.OwnerBTCFloor != "0.000207247" || floor != barbellpaper.OwnerBTCFloor {
		return fail("invalid_manifest")
	}
	first, e1 := time.Parse(time.DateOnly, start)
	last, e2 := time.Parse(time.DateOnly, end)
	if e1 != nil || e2 != nil || first.After(last) || start < "2025-01-03" || end >= "2025-09-11" {
		return fail("invalid_window")
	}
	r.Locked, r.Route, r.Floor = locked, route, floor
	var previous parityInputs
	begin := first
	if terminal {
		begin = last
	}
	for at := begin; !at.After(last); at = at.AddDate(0, 0, 1) {
		r.Day = at.Format(time.DateOnly)
		etf, err := read(r.Day, "etf.json")
		if err != nil {
			return fail("missing_etf")
		}
		crypto, err := read(r.Day, "crypto.json")
		if err != nil {
			return fail("missing_crypto")
		}
		current, err := parityTapes(etf, crypto, first, at)
		if err != nil {
			return fail("invalid_tape")
		}
		if !current.extends(previous) {
			return fail("revised_history")
		}
		r.ReplayBars = len(current.crypto.Sessions)
		for _, book := range parityBooks {
			r.Book = book.name
			frozen, err := read(r.Day, r.Book)
			if err != nil {
				return fail("missing_receipt")
			}
			want, err := book.receipt(current)
			if err != nil {
				return fail("replay_failed")
			}
			if !bytes.Equal(bytes.Trim(frozen, " \t\r\n"), want) {
				return fail(parityDifference(frozen, want))
			}
			r.Receipts++
		}
		r.Book = ""
		r.Checkpoints++
		previous = current
	}
	r.Verdict = "PASS"
	if terminal {
		r.Verdict = "TERMINAL_MATCH"
	}
	r.Precision = "producer_cents"
	r.Drift = money.Int(0).Fixed(6)
	return r, nil
}

type parityInputs struct {
	etf               barbell500.ForwardETF
	crypto            barbell500.Tape
	frames            []parityFrame
	etfSHA, cryptoSHA string
}

func (p parityInputs) extends(old parityInputs) bool {
	if len(old.frames) == 0 {
		return true
	}
	if !p.etf.AsOf.Before(old.etf.AsOf) && len(p.frames) == len(old.frames)+1 {
		for i, f := range old.frames {
			if f.At != p.frames[i].At || !slices.Equal(f.Bars, p.frames[i].Bars) {
				return false
			}
		}
		for s, rows := range old.etf.Bars {
			current := p.etf.Bars[s]
			if len(current) < len(rows) || !slices.Equal(rows, current[:len(rows)]) {
				return false
			}
		}
		return true
	}
	return false
}

// Mirror CoinbaseFrame.Valid without linking the collector's alert and
// transport dependencies into either offline command. Tests encode actual
// collector structs, including their case-sensitive OHLCV fields.
type parityBar struct {
	Symbol                   string
	T                        time.Time
	O, H, L, C, V, Timeframe string
	Closed                   bool
	Provenance               string `json:"provenance"`
}

type parityFrame struct {
	At   time.Time   `json:"as_of"`
	Bars []parityBar `json:"bars"`
}

var parityNumber = regexp.MustCompile(`^[0-9]{1,18}([.][0-9]{1,18})?$`)

func (f parityFrame) valid(checkpoint time.Time) bool {
	symbols := [...]string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"}
	if len(f.Bars) != len(symbols) {
		return false
	}
	for i, b := range f.Bars {
		stamp, ok := strings.CutPrefix(b.Provenance, "coinbase-exchange received_at=")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if !ok || err != nil || at.Location() != time.UTC || at.Format(time.RFC3339Nano) != stamp ||
			at.Before(f.At.Add(time.Minute)) || !at.Before(checkpoint.AddDate(0, 0, 1)) ||
			b.Symbol != symbols[i] || b.T != f.At.AddDate(0, 0, -1) || !b.Closed || b.Timeframe != "1d" {
			return false
		}
		var prices [5]money.Decimal
		for j, text := range []string{b.O, b.H, b.L, b.C, b.V} {
			if !parityNumber.MatchString(text) {
				return false
			}
			prices[j], err = money.Parse(text)
			if err != nil || prices[j].String() != text {
				return false
			}
		}
		o, h, l, c := prices[0], prices[1], prices[2], prices[3]
		if l.Sign() <= 0 || l.Cmp(o) > 0 || l.Cmp(c) > 0 || h.Cmp(o) < 0 || h.Cmp(c) < 0 {
			return false
		}
	}
	return true
}

func parityFrames(raw []byte) ([]parityFrame, error) {
	raw = bytes.Trim(raw, " \t\r\n")
	if bytes.HasPrefix(raw, []byte("{")) {
		var lines [][]byte
		for line := range bytes.Lines(raw) {
			line = bytes.Trim(line, " \t\r\n")
			if len(line) > 4096 || len(lines) >= 3650 || !json.Valid(line) {
				return nil, errParity
			}
			lines = append(lines, line)
		}
		raw = append(append([]byte{'['}, bytes.Join(lines, []byte(","))...), ']')
	}
	var frames []parityFrame
	if json.Unmarshal(raw, &frames) != nil || len(frames) == 0 || len(frames) > 3650 {
		return nil, errParity
	}
	canonical, err := json.Marshal(frames)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, errParity
	}
	return frames, nil
}

// Mirror the producer's NYSE bootstrap. Before July the pinned calendar
// has no early closes but Sessions needs 120 completed sessions.
func parityCalendar(at time.Time) ([]time.Time, error) {
	bootstrap := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	if !at.Before(bootstrap) {
		return etfshadow.Sessions(at)
	}
	dates, err := etfshadow.Sessions(bootstrap)
	for len(dates) > 0 && dates[len(dates)-1].Add(16*time.Hour).After(at) {
		dates = dates[:len(dates)-1]
	}
	if err != nil || len(dates) == 0 {
		return nil, errParity
	}
	return dates, nil
}

var parityPrice = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,16})?$`)

func parityETF(raw []byte, at time.Time) (barbell500.ForwardETF, error) {
	var e barbell500.ForwardETF
	var tape etfshadow.Tape
	var source, feed, adjustment, frame string
	var inner json.RawMessage
	var books []json.RawMessage
	wrapped := soakObject(raw, map[string]any{"source": &source, "feed": &feed, "adjustment": &adjustment,
		"timeframe": &frame, "tape": &inner, "books": &books})
	if wrapped {
		if source != "https://data.alpaca.markets/v2/stocks/bars" || feed != "iex" || adjustment != "all" || frame != "1Day" {
			return e, errParity
		}
		raw = inner
	}
	if json.Unmarshal(raw, &tape) != nil || tape.Calendar != etfshadow.Calendar || !tape.Tier3Locked ||
		tape.Route != barbell500.Route || tape.AsOf.After(at) || tape.AsOf.Location() != time.UTC {
		return e, errParity
	}
	canonical, err := json.Marshal(tape)
	if err != nil || !bytes.Equal(bytes.Trim(raw, " \t\r\n"), canonical) {
		return e, errParity
	}
	dates, err := parityCalendar(tape.AsOf)
	required, calErr := parityCalendar(at)
	n := len(tape.Bars["SPY"])
	if err != nil || calErr != nil || !slices.Equal(dates, required) || n == 0 || n > len(dates) || wrapped && n < 120 {
		return e, errParity
	}
	e = barbell500.ForwardETF{Sessions: dates, AsOf: tape.AsOf, Route: tape.Route, Tier3Locked: true, Bars: map[string][]barbell500.ForwardBar{}}
	if len(tape.Bars) != len(etfshadow.Symbols()) {
		return e, errParity
	}
	for _, s := range etfshadow.Symbols() {
		rows := tape.Bars[s]
		if len(rows) != n {
			return e, errParity
		}
		for i, row := range rows {
			if row.At != dates[len(dates)-n+i] || !parityPrice.MatchString(row.Open.String()) || !parityPrice.MatchString(row.Close.String()) {
				return e, errParity
			}
			e.Bars[s] = append(e.Bars[s], barbell500.ForwardBar{At: row.At, Open: row.Open, Close: row.Close})
		}
	}
	return e, nil
}

func parityTapes(etf, crypto []byte, first, at time.Time) (parityInputs, error) {
	var p parityInputs
	var err error
	p.frames, err = parityFrames(crypto)
	if err != nil || !first.AddDate(0, 0, len(p.frames)-1).Equal(at) {
		return p, errParity
	}
	p.crypto = barbell500.Tape{Tier3Locked: true, Route: barbell500.Route, Source: "coinbase", Bars: map[string][][]string{}}
	for i, f := range p.frames {
		// A collector can receive closed bars only after the grace period.
		// No checkpoint may use data collected on a later UTC date.
		raw, err := json.Marshal(f)
		if err != nil || len(raw) > 4096 || f.At != first.AddDate(0, 0, i) ||
			!f.valid(at) {
			return p, errParity
		}
		p.crypto.Sessions = append(p.crypto.Sessions, f.Bars[0].T.Unix())
		for _, b := range f.Bars[:2] {
			p.crypto.Bars[b.Symbol] = append(p.crypto.Bars[b.Symbol], []string{b.O, b.C})
		}
	}
	p.etf, err = parityETF(etf, at)
	if err != nil {
		return p, errParity
	}
	p.etfSHA = fmt.Sprintf("%x", sha256.Sum256(etf))
	p.cryptoSHA = fmt.Sprintf("%x", sha256.Sum256(crypto))
	return p, nil
}

// Preserve producer field order, cents for dollar summaries, six places
// for maximum drawdown, and lossless episode numbers.
type parityReceipt struct {
	Schema      string          `json:"schema"`
	CryptoSHA   string          `json:"crypto_tape_sha256"`
	ETFSHA      string          `json:"etf_tape_sha256"`
	Strategy    string          `json:"strategy"`
	Mode        string          `json:"mode"`
	State       string          `json:"state"`
	AsOf        time.Time       `json:"as_of"`
	Locked      bool            `json:"tier3_locked"`
	Route       string          `json:"route"`
	Status      string          `json:"status"`
	Equity      string          `json:"equity"`
	Reserve     string          `json:"reserve_cash"`
	ETF         string          `json:"etf_cap"`
	Crypto      string          `json:"crypto_cap"`
	MaxDD       string          `json:"max_dd_pct"`
	Trips       int             `json:"breaker_trips"`
	ETFHeld     string          `json:"etf_held"`
	CryptoHeld  string          `json:"crypto_held"`
	Bars        int             `json:"bars_processed"`
	ETFBars     int             `json:"etf_bars_processed"`
	CryptoFirst time.Time       `json:"crypto_first_date"`
	ETFFirst    time.Time       `json:"etf_first_date"`
	Episodes    []parityEpisode `json:"drawdown_episodes"`
}

type parityEpisode struct {
	Peak      string                  `json:"peak_date"`
	Trough    string                  `json:"trough_date"`
	Recovery  string                  `json:"recovery_date"`
	Recovered bool                    `json:"recovered"`
	High      barbell500.EpisodeValue `json:"peak_equity"`
	Low       barbell500.EpisodeValue `json:"trough_equity"`
	Depth     barbell500.EpisodeValue `json:"drawdown_pct"`
	ToTrough  int                     `json:"peak_to_trough_sessions"`
	Duration  int                     `json:"duration_sessions"`
}

func (book parityBook) receipt(p parityInputs) ([]byte, error) {
	inverse := book.mode == "invvol"
	var f barbell500.Forward
	var marks []money.Decimal
	var episodes []barbell500.DrawdownEpisode
	var err error
	if book.capped {
		f, marks, episodes, err = barbell500.SimulateForwardCappedCoreWithEpisodes(p.etf, p.crypto, inverse)
	} else {
		f, err = barbell500.SimulateForward(p.etf, p.crypto, inverse)
		if err == nil {
			marks, err = barbell500.ForwardEquities(p.etf, p.crypto, inverse, f)
		}
		if err == nil {
			episodes, err = barbell500.ComputeDrawdownEpisodes(p.crypto.Sessions, marks)
		}
	}
	if err != nil || len(marks) != len(p.frames) || f.BarsProcessed != len(marks) ||
		f.AsOf != p.frames[len(marks)-1].At || f.Equity != marks[len(marks)-1] || f.Reserve != money.Int(50) {
		return nil, errParity
	}
	r := parityReceipt{
		Schema: "gelt.barbell.forward.v1", CryptoSHA: p.cryptoSHA, ETFSHA: p.etfSHA,
		Strategy: book.strategy, Mode: book.mode, State: f.State, AsOf: f.AsOf,
		Locked: true, Route: barbell500.Route, Status: "NOT_QUALIFIED", Equity: f.Equity.Fixed(2),
		Reserve: f.Reserve.Fixed(2), ETF: f.ETFCap.Fixed(2), Crypto: f.CryptoCap.Fixed(2),
		MaxDD: f.MaxDDPct.Fixed(6), Trips: f.BreakerTrips, ETFHeld: f.ETFHeld, CryptoHeld: f.CryptoHeld,
		Bars: f.BarsProcessed, ETFBars: f.ETFBarsProcessed, CryptoFirst: f.CryptoFirstDate,
		ETFFirst: f.ETFFirstDate, Episodes: []parityEpisode{},
	}
	for _, e := range episodes {
		r.Episodes = append(r.Episodes, parityEpisode{e.PeakDate, e.TroughDate, e.RecoveryDate, e.Recovered,
			barbell500.NewEpisodeValue(e.PeakEquity), barbell500.NewEpisodeValue(e.TroughEquity),
			barbell500.NewEpisodeValue(e.DrawdownPct), e.PeakToTroughSessions, e.DurationSessions})
	}
	return json.Marshal(r)
}

// Equality of the complete canonical receipt is the only success path.
// Decoding a mismatch is solely for a fixed, non-sensitive diagnostic.
func parityDifference(raw, want []byte) string {
	var got, expected parityReceipt
	if json.Unmarshal(raw, &got) != nil || json.Unmarshal(want, &expected) != nil {
		return "invalid_receipt"
	}
	switch {
	case !got.Locked || got.Route != expected.Route:
		return "lock_or_route"
	case got.ETFSHA != expected.ETFSHA || got.CryptoSHA != expected.CryptoSHA:
		return "hash_mismatch"
	case got.AsOf != expected.AsOf || got.Bars != expected.Bars || got.ETFBars != expected.ETFBars:
		return "bar_mismatch"
	case got.Equity != expected.Equity:
		return "equity_drift"
	case got.ETFHeld != expected.ETFHeld || got.CryptoHeld != expected.CryptoHeld:
		return "holding_drift"
	case got.Trips != expected.Trips || got.State != expected.State:
		return "breaker_or_state_drift"
	default:
		return "receipt_mismatch"
	}
}
