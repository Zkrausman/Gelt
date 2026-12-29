package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

const (
	barbellForwardOp     = "simulate-barbell-forward"
	barbellForwardSchema = "gelt.barbell.forward.v1"
	fixedForwardName     = "barbell.forward.json"
	inverseForwardName   = "barbell.invvol.forward.json"
)

// Each private filename binds a single strategy and allocation mode.
// Keep the legacy lowvol names and wire identifiers byte-for-byte.
type forwardBook struct {
	name, strategy, mode, selector string
}

const (
	cappedCoreSelector = "lowvol-capped-core"
	er20Selector       = "er20-capped-core"
)

var forwardBooks = [...]forwardBook{
	{fixedForwardName, "barbell500-volcap-lowvol", "fixed", "lowvol"},
	{inverseForwardName, "barbell500-volcap-lowvol-invvol", "invvol", "lowvol"},
	{"barbell.120d.forward.json", "barbell500-120d-volcap-fixed", "fixed", "120d"},
	{"barbell.120d.invvol.forward.json", "barbell500-120d-volcap-invvol", "invvol", "120d"},
	{"barbell.120d.signedvar.forward.json", "barbell500-120d-signedvar-fixed", "fixed", "120d-signedvar"},
	{"barbell.120d.signedvar.invvol.forward.json", "barbell500-120d-signedvar-invvol", "invvol", "120d-signedvar"},
	{"barbell.lowvol.signedvar.forward.json", "barbell500-lowvol-signedvar-fixed", "fixed", "lowvol-signedvar"},
	{"barbell.lowvol.signedvar.invvol.forward.json", "barbell500-lowvol-signedvar-invvol", "invvol", "lowvol-signedvar"},
	{"barbell.120d.conjunction.forward.json", "barbell500-120d-signedvar-volcap-fixed", "fixed", "120d-conjunction"},
	{"barbell.120d.conjunction.invvol.forward.json", "barbell500-120d-signedvar-volcap-invvol", "invvol", "120d-conjunction"},
	{"barbell.lowvol.conjunction.forward.json", "barbell500-lowvol-signedvar-volcap-fixed", "fixed", "lowvol-conjunction"},
	{"barbell.lowvol.conjunction.invvol.forward.json", "barbell500-lowvol-signedvar-volcap-invvol", "invvol", "lowvol-conjunction"},
	{"barbell.cappedcore.forward.json", "barbell500-lowvol-capped-core-fixed", "fixed", cappedCoreSelector},
	{"barbell.cappedcore.invvol.forward.json", "barbell500-lowvol-capped-core-invvol", "invvol", cappedCoreSelector},
	{"barbell.er20.cappedcore.forward.json", "barbell500-er20-capped-core-fixed", "fixed", er20Selector},
	{"barbell.er20.cappedcore.invvol.forward.json", "barbell500-er20-capped-core-invvol", "invvol", er20Selector},
}

func barbellStrategyFlag(fs *flag.FlagSet, values map[string]string) {
	help := "lowvol (default), 120d, 120d-signedvar, lowvol-signedvar, 120d-conjunction, lowvol-conjunction or lowvol-capped-core"
	if fs.Name() == barbellForwardOp {
		help += " or " + er20Selector
	}
	fs.Func("strategy", help, func(v string) error {
		// The companion has no lifecycle or promotion operation.
		if v == er20Selector && fs.Name() != barbellForwardOp {
			return errOperator
		}
		if values["strategy"] != "" || v == "" || selectForwardBook(v, false).name == "" {
			return errOperator
		}
		values["strategy"] = v
		return nil
	})
}

func selectForwardBook(selector string, inverse bool) forwardBook {
	if selector == "" {
		selector = "lowvol"
	}
	for _, book := range forwardBooks {
		if book.selector == selector && (book.mode == "invvol") == inverse {
			return book
		}
	}
	return forwardBook{}
}

func (b forwardBook) use120d() bool {
	return b.selector == "120d" || b.selector == "120d-signedvar" || b.selector == "120d-conjunction"
}

func (b forwardBook) replay(etf barbell500.ForwardETF, crypto barbell500.Tape) (barbell500.Forward, []money.Decimal, []barbell500.DrawdownEpisode, error) {
	inverse := b.mode == "invvol"
	if b.selector == er20Selector {
		return barbell500.SimulateForwardER20WithEpisodes(etf, crypto, inverse)
	}
	if b.selector == cappedCoreSelector {
		return barbell500.SimulateForwardCappedCoreWithEpisodes(etf, crypto, inverse)
	}
	if b.selector == "120d-conjunction" || b.selector == "lowvol-conjunction" {
		return barbell500.SimulateForwardConjunctionWithEpisodes(etf, crypto, b.use120d(), inverse)
	}
	if b.selector == "120d-signedvar" || b.selector == "lowvol-signedvar" {
		return barbell500.SimulateForwardSignedVarWithEpisodes(etf, crypto, b.use120d(), inverse)
	}
	if b.use120d() {
		return barbell500.SimulateForward120dWithEpisodes(etf, crypto, inverse)
	}
	f, err := barbell500.SimulateForward(etf, crypto, inverse)
	if err != nil {
		return barbell500.Forward{}, nil, nil, err
	}
	marks, err := barbell500.ForwardEquities(etf, crypto, inverse, f)
	if err != nil {
		return barbell500.Forward{}, nil, nil, err
	}
	episodes, err := barbell500.ComputeDrawdownEpisodes(crypto.Sessions, marks)
	return f, marks, episodes, err
}

type barbellReceipt struct {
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
	DrawdownEpisodes episodeList       `json:"drawdown_episodes,omitempty"`
	OwnerBTCFloor    string            `json:"owner_btc_floor,omitempty"`
	HardStopUSD      string            `json:"hard_stop_usd,omitempty"`
}

// Episode values are lossless. Only the existing summary fields round.
type forwardEpisode struct {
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

func episodeWire(episodes []barbell500.DrawdownEpisode) (episodeList, error) {
	rows := make([]forwardEpisode, len(episodes))
	for i, e := range episodes {
		rows[i] = forwardEpisode{
			PeakDate: e.PeakDate, TroughDate: e.TroughDate, RecoveryDate: e.RecoveryDate, Recovered: e.Recovered,
			PeakEquity: barbell500.NewEpisodeValue(e.PeakEquity), TroughEquity: barbell500.NewEpisodeValue(e.TroughEquity),
			DrawdownPct:          barbell500.NewEpisodeValue(e.DrawdownPct),
			PeakToTroughSessions: e.PeakToTroughSessions, DurationSessions: e.DurationSessions,
		}
	}
	raw, err := json.Marshal(rows)
	return episodeList(raw), err
}

// The private receipt carries a typed JSON array. Store its canonical
// bytes as an immutable string so receipts remain comparable by value.
// Only pre-episode v1 receipts omit the field. New flat books emit [].
type episodeList string

func (e episodeList) MarshalJSON() ([]byte, error) { return []byte(e), nil }

func (e *episodeList) UnmarshalJSON(raw []byte) error {
	var rows []forwardEpisode
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return errCollection
	}
	canonical, err := json.Marshal(rows)
	if err != nil || !bytes.Equal(canonical, raw) {
		return errCollection
	}
	*e = episodeList(canonical)
	return nil
}

// Dates are daily crypto bucket starts, even over ETF closures. Validate
// every interval against the existing anchors and check its displayed loss.
func (r barbellReceipt) episodes() ([]forwardEpisode, error) {
	if r.DrawdownEpisodes == "" {
		return nil, nil
	}
	var rows []forwardEpisode
	if json.Unmarshal([]byte(r.DrawdownEpisodes), &rows) != nil || rows == nil {
		return nil, errCollection
	}
	earliest := r.CryptoFirstDate
	high := money.Int(500)
	var worst money.Decimal
	for i, row := range rows {
		peak, err := time.Parse(time.DateOnly, row.PeakDate)
		h, l, dd := row.PeakEquity.Decimal(), row.TroughEquity.Decimal(), row.DrawdownPct.Decimal()
		// Only ER20 can pay an entry fee at the very first open.
		firstEntry := i == 0 && row.PeakToTroughSessions == 0 && peak.Equal(r.CryptoFirstDate) &&
			r.OwnerBTCFloor == router.OwnerBTCFloor && r.ETFBarsProcessed >= 122 &&
			h == money.Int(500) && l == money.Int(275).Add(money.Int(225).Quo(money.MustParse("1.0005")))
		if err != nil || peak.Before(earliest) || !peak.Before(r.AsOf) ||
			row.PeakToTroughSessions < 1 && !firstEntry ||
			row.DurationSessions < row.PeakToTroughSessions || row.DurationSessions >= r.BarsProcessed ||
			peak.AddDate(0, 0, row.PeakToTroughSessions).Format(time.DateOnly) != row.TroughDate ||
			h.Cmp(high) < 0 || l.Cmp(money.Int(50)) < 0 || l.Cmp(h) >= 0 || h.Sub(l).Quo(h) != dd {
			return nil, errCollection
		}
		end := peak.AddDate(0, 0, row.DurationSessions)
		if row.Recovered {
			if row.DurationSessions <= row.PeakToTroughSessions || !end.Before(r.AsOf) || row.RecoveryDate != end.Format(time.DateOnly) {
				return nil, errCollection
			}
		} else if i != len(rows)-1 || row.RecoveryDate != "" || !end.AddDate(0, 0, 1).Equal(r.AsOf) {
			return nil, errCollection
		}
		if dd.Cmp(worst) > 0 {
			worst = dd
		}
		earliest, high = end, h
	}
	if worst.Mul(money.Int(100)).Fixed(6) != r.MaxDDPct.String() || r.State == "warmup" && len(rows) != 0 {
		return nil, errCollection
	}
	return rows, nil
}

func barbellInput(path string, crypto bool) ([]byte, error) {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(name, ".") ||
		!strings.HasSuffix(name, ".json") && (!crypto || !strings.HasSuffix(name, ".jsonl")) {
		return nil, errCollection
	}
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return nil, errCollection
	}
	defer func() { _ = root.Close() }()
	if crypto {
		return readPrivate(root, name, tapeBytes)
	}
	raw, err := readPrivate(root, name, snapshotLimit)
	if err != nil || snapshotName.MatchString(name) && name != fmt.Sprintf("%x.json", sha256.Sum256(raw)) {
		return nil, errCollection
	}
	return raw, nil
}

// Keep the original bytes for the receipt. JSONL is one complete collector
// frame per line and passes exactly the same six-product validation as JSON.
func barbellCrypto(raw []byte, now time.Time) (barbell500.Tape, error) {
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("{")) {
		var array bytes.Buffer
		array.WriteByte('[')
		for line := range bytes.Lines(raw) {
			line = bytes.TrimSpace(line)
			if len(line) > 4096 || !json.Valid(line) {
				return barbell500.Tape{}, errCollection
			}
			if array.Len() > 1 {
				array.WriteByte(',')
			}
			array.Write(line)
		}
		array.WriteByte(']')
		raw = array.Bytes()
	}
	frames, err := resumeFrames(raw, "1d", now)
	if err != nil || len(frames) == 0 || len(frames) > shadowfleet.CoinbaseLimit {
		return barbell500.Tape{}, errCollection
	}
	t := barbell500.Tape{Tier3Locked: true, Route: barbell500.Route, Source: "coinbase", Bars: map[string][][]string{}}
	for _, f := range frames {
		t.Sessions = append(t.Sessions, f.Bars[0].T.Unix())
		for _, b := range f.Bars {
			if b.Symbol == "BTC/USD" || b.Symbol == "ETH/USD" {
				t.Bars[b.Symbol] = append(t.Bars[b.Symbol], []string{b.O, b.C})
			}
		}
	}
	return t, nil
}

// forwardTape requires 120 rows per symbol. Accept shorter standalone
// histories with the same field and price grammar, without changing the
// ETF operator or allowing a broken collector envelope to fall through.
func barbellETF(raw []byte) (etfshadow.Tape, error) {
	t, err := forwardTape(raw)
	if err == nil {
		return t, nil
	}
	fields, err := decodeChainPage(raw)
	if err != nil || len(fields) != 5 || fields["calendar"] != etfshadow.Calendar || fields["tier3_locked"] != true ||
		fields["route"] != etfshadow.Route || fields["as_of"] == nil || fields["bars"] == nil {
		return etfshadow.Tape{}, errCollection
	}
	var wire struct {
		Bars map[string][]map[string]json.RawMessage `json:"bars"`
	}
	if json.Unmarshal(raw, &wire) != nil || len(wire.Bars) != len(etfshadow.Symbols()) {
		return etfshadow.Tape{}, errCollection
	}
	for _, s := range etfshadow.Symbols() {
		rows := wire.Bars[s]
		if len(rows) == 0 || len(rows) >= 120 {
			return etfshadow.Tape{}, errCollection
		}
		for _, row := range rows {
			if len(row) != 3 || row["t"] == nil || !optionPrice.Match(row["o"]) || !optionPrice.Match(row["c"]) {
				return etfshadow.Tape{}, errCollection
			}
		}
	}
	if json.Unmarshal(raw, &t) != nil {
		return etfshadow.Tape{}, errCollection
	}
	return t, nil
}

// Sessions normally needs 120 closes. For the first months of the pinned
// calendar, request a longer calendar and trim it at the actual close.
// All early closes in 2025 occur after this bootstrap interval.
func forwardSessions(at time.Time) ([]time.Time, error) {
	until := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	if !at.Before(until) {
		return etfshadow.Sessions(at)
	}
	dates, err := etfshadow.Sessions(until)
	n := sort.Search(len(dates), func(i int) bool { return dates[i].Add(16 * time.Hour).After(at) })
	if err != nil || n == 0 {
		return nil, errCollection
	}
	return dates[:n], nil
}

func forwardMacro(t etfshadow.Tape, through time.Time) (barbell500.ForwardETF, error) {
	dates, err := forwardSessions(t.AsOf)
	if err != nil {
		return barbell500.ForwardETF{}, errCollection
	}
	if through.After(t.AsOf) {
		required, err := forwardSessions(through)
		if err != nil || len(required) != len(dates) {
			return barbell500.ForwardETF{}, errCollection
		}
	}
	e := barbell500.ForwardETF{Sessions: dates, AsOf: t.AsOf, Route: t.Route, Tier3Locked: t.Tier3Locked, Bars: map[string][]barbell500.ForwardBar{}}
	for s, rows := range t.Bars {
		for _, r := range rows {
			e.Bars[s] = append(e.Bars[s], barbell500.ForwardBar{At: r.At, Open: r.Open, Close: r.Close})
		}
	}
	return e, nil
}

func barbellRecord(etfRaw, cryptoRaw []byte, inverse bool, now time.Time) (barbellReceipt, error) {
	return selectForwardBook("lowvol", inverse).record(etfRaw, cryptoRaw, now)
}

func (b forwardBook) record(etfRaw, cryptoRaw []byte, now time.Time) (barbellReceipt, error) {
	var r barbellReceipt
	etf, err := barbellETF(etfRaw)
	if err != nil || etf.AsOf.After(now) {
		return r, errCollection
	}
	crypto, err := barbellCrypto(cryptoRaw, now)
	if err != nil {
		return r, errCollection
	}
	through := time.Unix(crypto.Sessions[len(crypto.Sessions)-1], 0).UTC().AddDate(0, 0, 1)
	macro, err := forwardMacro(etf, through)
	if err != nil {
		return r, errCollection
	}
	f, _, episodes, err := b.replay(macro, crypto)
	if err != nil {
		return r, errCollection
	}
	wire, err := episodeWire(episodes)
	if err != nil {
		return r, errCollection
	}
	r = barbellReceipt{
		DrawdownEpisodes: wire,
		Schema:           barbellForwardSchema, CryptoSHA: fmt.Sprintf("%x", sha256.Sum256(cryptoRaw)), ETFSHA: fmt.Sprintf("%x", sha256.Sum256(etfRaw)),
		Strategy: b.strategy, Mode: b.mode, State: f.State, AsOf: f.AsOf,
		Tier3Locked: true, Route: barbell500.Route, Status: "NOT_QUALIFIED",
		BreakerTrips: f.BreakerTrips, ETFHeld: f.ETFHeld, CryptoHeld: f.CryptoHeld, BarsProcessed: f.BarsProcessed,
		ETFBarsProcessed: f.ETFBarsProcessed, CryptoFirstDate: f.CryptoFirstDate, ETFFirstDate: f.ETFFirstDate,
	}
	if b.selector == er20Selector {
		r.OwnerBTCFloor, r.HardStopUSD = router.OwnerBTCFloor, "425.00"
	}
	for _, field := range []struct {
		dest  *money.WireDecimal
		value money.Decimal
		scale int
	}{
		{&r.Equity, f.Equity, 2}, {&r.Reserve, f.Reserve, 2}, {&r.ETFCap, f.ETFCap, 2}, {&r.CryptoCap, f.CryptoCap, 2}, {&r.MaxDDPct, f.MaxDDPct, 6},
	} {
		*field.dest, err = money.NewWireDecimal(field.value, field.scale)
		if err != nil {
			return barbellReceipt{}, errCollection
		}
	}
	return r, nil
}

// The two counts and the exclusive end determine both starts. Require
// UTC explicitly because equal instants can have different offsets.
func (r barbellReceipt) validHistory(allowETFPreRoll bool) bool {
	if r.AsOf.Location() != time.UTC || r.AsOf.Unix() <= 0 || r.AsOf != r.AsOf.Truncate(24*time.Hour) ||
		r.BarsProcessed < 1 || r.BarsProcessed > shadowfleet.CoinbaseLimit ||
		r.CryptoFirstDate.Location() != time.UTC || !r.CryptoFirstDate.Equal(r.AsOf.AddDate(0, 0, -r.BarsProcessed)) ||
		r.ETFFirstDate.Location() != time.UTC || r.ETFBarsProcessed < 1 ||
		(r.State == "warmup") == barbell500.ForwardReady(r.ETFBarsProcessed, r.BarsProcessed, allowETFPreRoll) {
		return false
	}
	dates, err := forwardSessions(r.AsOf)
	return err == nil && r.ETFBarsProcessed <= len(dates) &&
		r.ETFFirstDate.Equal(dates[len(dates)-r.ETFBarsProcessed].Truncate(24*time.Hour))
}

// Only admit our canonical, locked wire format for replacement or digest
// projection. A malformed companion must never contribute display text.
func readBarbellForward(root *os.Root, name string) (barbellReceipt, []byte, error) {
	var r barbellReceipt
	data, err := readPrivate(root, name, forwardLimit)
	if err != nil || json.Unmarshal(data, &r) != nil {
		return r, nil, errCollection
	}
	var book forwardBook
	for _, b := range forwardBooks {
		if name == b.name {
			book = b
			break
		}
	}
	capped := book.selector == cappedCoreSelector || book.selector == er20Selector
	if book.selector == er20Selector {
		if r.OwnerBTCFloor != router.OwnerBTCFloor || r.HardStopUSD != "425.00" {
			return r, nil, errCollection
		}
	} else if r.OwnerBTCFloor != "" || r.HardStopUSD != "" {
		return r, nil, errCollection
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(canonical, data) || r.Schema != barbellForwardSchema ||
		book.name == "" || r.Mode != book.mode || r.Strategy != book.strategy || !r.Tier3Locked || r.Route != barbell500.Route || r.Status != "NOT_QUALIFIED" ||
		!snapshotName.MatchString(r.ETFSHA+".json") || !snapshotName.MatchString(r.CryptoSHA+".json") ||
		!r.validHistory(book.use120d() || capped) ||
		book.selector != "lowvol" && r.DrawdownEpisodes == "" ||
		!slices.Contains([]string{"active", "warmup", "breaker_halted"}, r.State) ||
		r.BreakerTrips < 0 || r.BreakerTrips > 1 || (r.State == "breaker_halted") != (r.BreakerTrips == 1) ||
		!slices.Contains([]string{"", "BTC/USD", "ETH/USD"}, r.CryptoHeld) ||
		r.ETFHeld != "" && (r.ETFHeld == "SPY" || !slices.Contains(etfshadow.Symbols(), r.ETFHeld)) {
		return r, nil, errCollection
	}
	var amounts [5]money.Decimal
	for i, w := range []money.WireDecimal{r.Equity, r.Reserve, r.ETFCap, r.CryptoCap, r.MaxDDPct} {
		scale := 2
		if i == 4 {
			scale = 6
		}
		d, err := money.Parse(w.String())
		if err != nil || d.Fixed(scale) != w.String() {
			return r, nil, errCollection
		}
		amounts[i] = d
	}
	equity, reserve, etf, crypto, dd := amounts[0], amounts[1], amounts[2], amounts[3], amounts[4]
	balanced := etf.Add(crypto) == money.Int(450)
	if capped && book.mode == "invvol" && r.State != "warmup" {
		// Only a binding ETF ceiling can leave part of the budget idle.
		balanced = etf.Cmp(money.Int(225)) <= 0 && (balanced ||
			etf == money.Int(225) && crypto.Cmp(money.Int(225)) < 0)
	}
	if reserve != money.Int(50) || equity.Cmp(reserve) < 0 || dd.Sign() < 0 || dd.Cmp(money.Int(100)) > 0 ||
		!balanced || etf.Cmp(money.Int(150)) < 0 || crypto.Cmp(money.Int(150)) < 0 ||
		r.Mode == "fixed" && etf != money.Int(225) ||
		r.State == "warmup" && (equity != money.Int(500) || !dd.IsZero() || r.ETFHeld != "" || r.CryptoHeld != "" || etf != money.Int(225)) {
		return r, nil, errCollection
	}
	if _, err := r.episodes(); err != nil {
		return r, nil, errCollection
	}
	return r, data, nil
}

func priorBarbell(root *os.Root, name string, next barbellReceipt) ([]byte, error) {
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	old, data, err := readBarbellForward(root, name)
	if err != nil || old.AsOf.After(next.AsOf) || old.BreakerTrips > next.BreakerTrips ||
		next.BarsProcessed < old.BarsProcessed || next.ETFBarsProcessed < old.ETFBarsProcessed ||
		next.CryptoFirstDate.After(old.CryptoFirstDate) || next.ETFFirstDate.After(old.ETFFirstDate) ||
		old.State == "active" && next.State == "warmup" ||
		old.AsOf.Equal(next.AsOf) && (old.CryptoSHA != next.CryptoSHA || old.ETFSHA != next.ETFSHA) {
		return nil, errCollection
	}
	previous, err := old.episodes()
	if err != nil {
		return nil, errCollection
	}
	current, err := next.episodes()
	if err != nil {
		return nil, errCollection
	}
	for i, episode := range previous {
		if episode.Recovered && (i >= len(current) || current[i] != episode) {
			return nil, errCollection
		}
	}
	return data, nil
}

// Serialize with the ETF writer. Revalidate the private directory, prior
// receipt and staged bytes under the lock before the single atomic rename.
func publishBarbellForward(path, name string, r barbellReceipt, data []byte) error {
	root, err := etfPrivateRoot(path)
	if err != nil {
		return errCollection
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return errCollection
	}
	defer func() { _ = dir.Close() }()
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errCollection
	}
	prior, err := priorBarbell(root, name, r)
	if err != nil {
		return errCollection
	}
	u := forwardUpdate{name: name, data: data}
	defer func() {
		if u.tmp != "" {
			_ = root.Remove(u.tmp)
		}
	}()
	if !bytes.Equal(prior, data) && u.stage(root) != nil {
		return errCollection
	}
	current, err := etfPrivateRoot(path)
	if err != nil {
		return errCollection
	}
	defer func() { _ = current.Close() }()
	a, e1 := dir.Stat()
	b, e2 := current.Stat(".")
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		return errCollection
	}
	check, err := priorBarbell(current, name, r)
	if err != nil || !bytes.Equal(prior, check) {
		return errCollection
	}
	if u.tmp == "" {
		return nil
	}
	staged, err := readPrivate(current, u.tmp, forwardLimit)
	if err != nil || !bytes.Equal(staged, data) || commitForward(dir, u.tmp, name, prior == nil) != nil {
		return errCollection
	}
	u.tmp = ""
	return dir.Sync()
}

func simulateBarbellForward(args []string, w io.Writer, now time.Time) error {
	fs := flag.NewFlagSet(barbellForwardOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	barbellStrategyFlag(fs, values)
	for _, key := range []string{"op", "etf-tape", "crypto-tape", "out"} {
		fs.Func(key, "", func(v string) error {
			if v == "" || strings.HasPrefix(v, "-") || values[key] != "" {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	for _, key := range []string{"invvol", "json"} {
		fs.BoolFunc(key, "", func(v string) error {
			if v != "true" || values[key] != "" {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != barbellForwardOp || args[len(args)-1] == "--" {
		return errOperator
	}
	path := values["out"]
	book := selectForwardBook(values["strategy"], values["invvol"] != "")
	name := book.name
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || values["etf-tape"] == "" || values["crypto-tape"] == "" ||
		values["etf-tape"] == filepath.Join(path, name) || values["crypto-tape"] == filepath.Join(path, name) {
		return errOperator
	}
	etf, err := barbellInput(values["etf-tape"], false)
	if err != nil {
		return errCollection
	}
	crypto, err := barbellInput(values["crypto-tape"], true)
	if err != nil {
		return errCollection
	}
	r, err := book.record(etf, crypto, now)
	if err != nil {
		return errCollection
	}
	data, err := json.Marshal(r)
	if err != nil || publishBarbellForward(path, name, r, data) != nil {
		return errCollection
	}
	if values["json"] != "" {
		_, err = fmt.Fprintf(w, "%s\n", data)
	} else {
		_, err = fmt.Fprintf(w, "{\"sha256\":\"%x\"}\n", sha256.Sum256(data))
	}
	return err
}
