package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/pkg/notify"
)

// Cap expanded struct slices as well as input bytes.
type opsRows[T any] []T

func (rows *opsRows[T]) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*rows = nil
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('[') {
		return errors.New("expected rows")
	}
	*rows = opsRows[T]{}
	for d.More() {
		var row T
		if len(*rows) >= 4096 || d.Decode(&row) != nil {
			return errors.New("invalid rows")
		}
		*rows = append(*rows, row)
	}
	return nil
}

type fleetCard struct {
	ID, Mode, Freshness string
	At                  time.Time
	Equity, Drawdown    money.WireDecimal
	Legs                []legView
}
type legView struct {
	Symbol, Unit, Regime string
	Cash, Qty, Realized  money.WireDecimal
}

// big.Rat emits even terminating values as fractions. Use exact
// decimal text for finite values and canonical journal text otherwise.
func fleetNumber(s string, scale int) (money.WireDecimal, error) {
	var empty money.WireDecimal
	if len(s) > 4096 || !amountSyntax.MatchString(s) {
		return empty, errors.New("invalid fleet number")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return empty, errors.New("invalid fleet ratio")
	}
	d := money.Int(0)
	places, finite := r.FloatPrec()
	if finite {
		v, err := money.Parse(r.FloatString(places))
		if err != nil {
			return empty, err
		}
		d = v
	} else if err := json.Unmarshal([]byte(`"`+r.RatString()+`"`), &d); err != nil {
		return empty, err
	}
	return money.NewWireDecimal(d, scale)
}

// Read a bounded set of input fields without retaining arbitrary metadata.
// Callers supply a complete JSON value from UnmarshalJSON or RawMessage.
// Source tokens may be ratios, so never decode them as wire decimals.
type sourceField struct {
	name string
	dst  any
}

func readSourceFields(raw []byte, fields ...sourceField) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("expected report object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		var skip json.RawMessage
		var dst any = &skip
		for i, f := range fields {
			if strings.EqualFold(key.(string), f.name) {
				if f.dst == nil {
					return errors.New("duplicate report field")
				}
				dst = f.dst
				fields[i].dst = nil
				break
			}
		}
		if err := dec.Decode(dst); err != nil {
			return err
		}
	}
	_, err := dec.Token()
	return err
}

func decodeFleet(raw []byte) *[]fleetCard {
	var x struct {
		Schema, Mode string
		Source       struct{ Mode string }
		Fleet        opsRows[json.RawMessage]
	}
	if json.Unmarshal(raw, &x) != nil || len(x.Fleet) == 0 {
		return nil
	}
	mode := x.Source.Mode
	forward := x.Schema == "gelt.shadowfleet.forward.v1" && mode == "live-forward" && x.Mode == mode
	replay := x.Schema == "gelt.synthetic.replay.v1" && mode == "replay" && x.Mode == ""
	if !forward && !replay {
		return nil
	}
	var cards []fleetCard
	seen := map[string]bool{}
	for _, row := range x.Fleet {
		var card fleetCard
		var bars *int
		var equityText, drawdownText string
		var legs opsRows[json.RawMessage]
		err := readSourceFields(row, sourceField{"strategy_id", &card.ID}, sourceField{"Mode", &card.Mode},
			sourceField{"Freshness", &card.Freshness}, sourceField{"bar_ts", &card.At}, sourceField{"Bars", &bars},
			sourceField{"Equity", &equityText}, sourceField{"Drawdown", &drawdownText}, sourceField{"Legs", &legs})
		if err != nil || card.Mode != mode || card.ID == "" || seen[card.ID] || bars == nil || *bars < 0 || len(legs) == 0 ||
			(*bars > 0 && card.At.IsZero()) || (card.Freshness != "gap" && card.Freshness != "current" && card.Freshness != "halted") {
			return nil
		}
		seen[card.ID] = true
		card.Mode = strings.ToUpper(mode)
		equity, e1 := fleetNumber(equityText, 2)
		dd, e2 := fleetNumber(drawdownText, 8)
		if e1 != nil || e2 != nil {
			return nil
		}
		card.Equity, card.Drawdown = equity, dd
		for _, leg := range legs {
			var symbol, regime, cashText, qtyText, realizedText string
			if readSourceFields(leg, sourceField{"Symbol", &symbol}, sourceField{"Regime", &regime},
				sourceField{"Cash", &cashText}, sourceField{"Qty", &qtyText}, sourceField{"Realized", &realizedText}) != nil {
				return nil
			}
			unit, quote, _ := strings.Cut(symbol, "/")
			cash, e1 := fleetNumber(cashText, 2)
			qty, e2 := fleetNumber(qtyText, 9)
			realized, e3 := fleetNumber(realizedText, 2)
			if unit == "" || quote != "USD" || e1 != nil || e2 != nil || e3 != nil {
				return nil
			}
			card.Legs = append(card.Legs, legView{symbol, unit, regime, cash, qty, realized})
		}
		cards = append(cards, card)
	}
	return &cards
}

type transitionView struct {
	At   time.Time `json:"ts_utc"`
	ID   string    `json:"strategy_id"`
	From string    `json:"from_stage"`
	To   string    `json:"to_stage"`
}
type allocationView struct {
	Loop    *loopView
	Mode    string
	Locked  bool `json:"tier3_locked"`
	Weights map[string]money.WireDecimal
	Reserve money.WireDecimal
	Recent  opsRows[transitionView]
}

func decodeAllocation(raw []byte) *allocationView {
	var x struct {
		Schema, Mode    string
		Locked          *bool `json:"tier3_locked"`
		Allocations     map[string]json.RawMessage
		ReserveFraction json.RawMessage         `json:"cash_reserve"`
		Recent          opsRows[transitionView] `json:"recent_receipts"`
	}
	if json.Unmarshal(raw, &x) != nil || x.Schema != "gelt.lifecycle.snapshot.v1" || x.Locked == nil || !*x.Locked ||
		(x.Mode != "replay" && x.Mode != "live-forward") || x.ReserveFraction == nil || x.Allocations == nil || len(x.Allocations) > 4096 {
		return nil
	}
	v := allocationView{Mode: x.Mode, Locked: *x.Locked, Weights: map[string]money.WireDecimal{}, Recent: x.Recent}
	reserve := money.Int(0)
	if json.Unmarshal(x.ReserveFraction, &reserve) != nil || reserve.Sign() < 0 {
		return nil
	}
	total := reserve
	for id, weight := range x.Allocations {
		d := money.Int(0)
		if id == "" || json.Unmarshal(weight, &d) != nil || d.Sign() < 0 || d.Cmp(money.Int(1)) > 0 {
			return nil
		}
		total = total.Add(d)
		if !total.Valid() {
			return nil
		}
		weightWire, err := money.NewWireDecimal(d, 8)
		if err != nil {
			return nil
		}
		v.Weights[id] = weightWire
	}
	if total.Cmp(money.Int(1)) != 0 {
		return nil
	}
	reserveWire, err := money.NewWireDecimal(reserve, 8)
	if err != nil {
		return nil
	}
	v.Reserve = reserveWire
	for _, r := range x.Recent {
		if r.At.IsZero() || r.ID == "" || r.From == "" || r.To == "" {
			return nil
		}
	}
	v.Loop = decodeLoop(raw)
	if v.Loop != nil {
		v.Loop.Factory = readFactory(os.Getenv("GELT_COBALT_FACTORY_DIR"))
	}
	sort.SliceStable(v.Recent, func(i, j int) bool { return v.Recent[i].At.Before(v.Recent[j].At) })
	return &v
}

type blockerView struct {
	Tag   string
	Count *int
}
type funnelView struct {
	Schema     string
	Counts     map[string]*int      `json:"stage_counts"`
	Total      *int                 `json:"total_count"`
	Duplicates *int                 `json:"duplicate_count"`
	Blockers   opsRows[blockerView] `json:"top_blockers"`
	Cost       string               `json:"paid_llm_cost_usd"`
}

func decodeFunnel(raw []byte) *funnelView {
	var f funnelView
	if json.Unmarshal(raw, &f) != nil || f.Schema != "gelt.research.funnel.v1" || f.Total == nil || *f.Total < 0 || f.Duplicates == nil || *f.Duplicates < 0 || *f.Duplicates > *f.Total || f.Cost != "0" || f.Blockers == nil || len(f.Counts) != 7 {
		return nil
	}
	remaining := *f.Total
	for _, stage := range []string{"discovered", "screened", "extracted", "compiled", "qualified", "rejected", "not_representable"} {
		count := f.Counts[stage]
		if count == nil || *count < 0 || *count > remaining {
			return nil
		}
		remaining -= *count
	}
	if remaining != 0 {
		return nil
	}
	for _, b := range f.Blockers {
		if b.Tag == "" || b.Count == nil || *b.Count < 0 || *b.Count > *f.Total {
			return nil
		}
	}
	return &f
}

type alertView struct {
	notify.Event
	Timestamp time.Time      `json:"timestamp"`
	Decision  string         `json:"decision"`
	Counts    map[string]int `json:"counts,omitempty"`
}

func decodeAlerts(raw []byte) []alertView {
	raw = bytes.TrimSuffix(raw, []byte("\n"))
	var rows []alertView
	for len(raw) > 0 && len(rows) < 25 {
		i := bytes.LastIndexByte(raw, '\n')
		line := raw[i+1:]
		var a alertView
		if !utf8.Valid(line) || json.Unmarshal(line, &a) != nil || a.Timestamp.IsZero() || a.Type == "" || a.Decision == "" || a.Severity == "" {
			return nil
		}
		a.StrategyID = notify.Redact(a.StrategyID)
		a.Message = notify.Redact(a.Message)
		rows = append(rows, a)
		raw = raw[:max(0, i)]
	}
	return rows
}

const factoryLimit = 1 << 20

func readFactory(dir string) *factoryView {
	// Reuse the offline export directory walk (absolute, no symlinks).
	root := exportJournal(dir).open()
	if root == nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	ledger := factoryFile(root, "ledger.jsonl")
	if len(ledger) == 0 {
		return nil
	}
	receipts := factoryFile(root, "missing_primitives.jsonl")
	if receipts == nil {
		return nil
	}
	return decodeFactory(ledger, receipts)
}

func factoryFile(root *os.Root, name string) []byte {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > factoryLimit {
		return nil
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(file, factoryLimit+1))
	if err != nil || int64(len(raw)) != info.Size() || !utf8.Valid(raw) {
		return nil
	}
	return raw
}

type barbellView struct {
	Status, CryptoStatus, ETFStatus            string
	CryptoAt, ETFAt, Held, Target              string
	Crypto, ETF, NAV, Drawdown, Since, Breaker string
	Reserve                                    string
}

// Only the operator's canonical fleet layout opts into sibling discovery.
func etfPublication(fleet string) ([]byte, string) {
	const suffix = "state/forward/current/fleet.export.json"
	const name = "etf.forward.json"
	const limit = 512 << 10
	if filepath.Clean(fleet) != fleet || strings.Contains("/"+fleet+"/", "/../") {
		return nil, "absent"
	}
	path, err := filepath.Abs(fleet)
	if err != nil || !strings.HasSuffix(path, "/"+suffix) {
		return nil, "absent"
	}
	base := exportJournal(strings.TrimSuffix(path, suffix)).open()
	if base == nil {
		return nil, "unsafe"
	}
	defer func() { _ = base.Close() }()
	folder, err := base.Lstat("etf-forward")
	if os.IsNotExist(err) {
		return nil, "absent"
	}
	if err != nil || !folder.IsDir() {
		return nil, "unsafe"
	}
	root := openJournalChild(base, "etf-forward", folder)
	if root == nil {
		return nil, "unsafe"
	}
	defer func() { _ = root.Close() }()
	private := func(info os.FileInfo, mode os.FileMode) bool {
		st, ok := info.Sys().(*syscall.Stat_t)
		return ok && int(st.Uid) == os.Geteuid() && info.Mode() == mode && (info.IsDir() || st.Nlink == 1)
	}
	parent, err := root.Stat(".")
	if err != nil || !private(parent, os.ModeDir|0700) {
		return nil, "unsafe"
	}
	info, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil, "absent"
	}
	if err != nil || !private(info, 0600) || info.Size() > limit {
		return nil, "unsafe"
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, "unsafe"
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !private(opened, 0600) || !os.SameFile(info, opened) {
		return nil, "unsafe"
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != info.Size() || !utf8.Valid(data) {
		return nil, "invalid"
	}
	return data, "current"
}

// Reject ambiguous keys before decoding structs, including case aliases.
func uniquePublication(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 16 {
			return false
		}
		token, err := d.Token()
		if err != nil {
			return false
		}
		if token != json.Delim('{') && token != json.Delim('[') {
			return true
		}
		keys := map[string]bool{}
		for d.More() {
			if token == json.Delim('{') {
				k, err := d.Token()
				key, ok := k.(string)
				if err != nil || !ok || strings.IndexFunc(key, func(r rune) bool { return r > 127 }) >= 0 {
					return false
				}
				key = strings.ToLower(key)
				if keys[key] {
					return false
				}
				keys[key] = true
			}
			if !value(depth + 1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return value(0)
}

var tapeDigest = regexp.MustCompile("^[a-f0-9]{64}$")

func (v *barbellView) etfMark(raw []byte, now time.Time) (*big.Rat, time.Time) {
	var doc struct {
		Schema, Calendar, Route string
		Locked                  bool      `json:"tier3_locked"`
		AsOf                    time.Time `json:"as_of"`
		Digest                  string    `json:"tape_sha256"`
		Books                   opsRows[json.RawMessage]
	}
	v.ETFStatus = "invalid"
	if !uniquePublication(raw) || json.Unmarshal(raw, &doc) != nil || doc.Schema != "gelt.etf.forward.v1" || !doc.Locked || doc.Route != etfshadow.Route || doc.Calendar != etfshadow.Calendar || !tapeDigest.MatchString(doc.Digest) || len(doc.Books) != 6 || doc.AsOf.After(now) {
		return nil, time.Time{}
	}
	sessions, err := etfshadow.Sessions(doc.AsOf)
	if err != nil {
		return nil, time.Time{}
	}
	session := sessions[len(sessions)-1].UTC().Truncate(24 * time.Hour)
	valid := map[string]bool{"": true, "QQQ": true, "GLD": true, "TLT": true, "SMH": true, "XLE": true}
	seen := map[[2]int]bool{}
	equity := money.Int(0)
	var held, target, common string
	var signal time.Time
	for i, book := range doc.Books {
		var fields map[string]json.RawMessage
		var cap, bps int
		var h, t *string
		eq, spy := money.Int(0), money.Int(0)
		var d *etfshadow.Decision
		if json.Unmarshal(book, &fields) != nil || len(fields) != 7 ||
			json.Unmarshal(fields["sleeve"], &cap) != nil || json.Unmarshal(fields["bps"], &bps) != nil ||
			json.Unmarshal(fields["held"], &h) != nil || json.Unmarshal(fields["target"], &t) != nil ||
			json.Unmarshal(fields["equity"], &eq) != nil || json.Unmarshal(fields["spy_equity"], &spy) != nil ||
			json.Unmarshal(fields["latest_decision"], &d) != nil {
			return nil, time.Time{}
		}
		key := [2]int{cap, bps}
		if seen[key] || (cap != 225 && cap != 450) || (bps != 5 && bps != 10 && bps != 15) || eq.Sign() <= 0 || spy.Sign() <= 0 || h == nil || t == nil || !valid[*h] || !valid[*t] || i > 0 && common != *t {
			return nil, time.Time{}
		}
		common = *t
		seen[key] = true
		if d == nil {
			if *h != "" || *t != "" || eq != money.Int(int64(cap)) || spy != eq {
				return nil, time.Time{}
			}
		} else if d.Held != *h || d.Target != *t || d.Signal.IsZero() || d.Signal.After(doc.AsOf) || d.Cash.Sign() < 0 ||
			(*h == "" && (d.Cash != eq || !d.Shares.IsZero())) || (*h != "" && (d.Shares.Sign() <= 0 || d.Cash.Cmp(eq) >= 0)) {
			return nil, time.Time{}
		}
		var at time.Time
		if d != nil {
			at = d.Signal
			if d.Execution != nil && (d.Execution.After(doc.AsOf) || !d.Execution.After(at)) {
				return nil, time.Time{}
			}
		}
		if i > 0 && !signal.Equal(at) {
			return nil, time.Time{}
		}
		signal = at
		if key == [2]int{225, 5} {
			equity = eq
			held, target = *h, *t
		}
	}
	v.Held, v.Target = held, target
	v.ETFAt = doc.AsOf.UTC().Format(time.RFC3339)
	v.ETF = equity.Fixed(2)
	due := now.Truncate(24 * time.Hour).Add(22*time.Hour + 5*time.Minute)
	for due.After(now) || due.Weekday() == time.Saturday || due.Weekday() == time.Sunday {
		due = due.AddDate(0, 0, -1)
	}
	v.ETFStatus = "current"
	if doc.AsOf.Before(due) {
		v.ETFStatus = "stale"
	}
	mark, _ := new(big.Rat).SetString(equity.String())
	return mark, session
}

// The two independent Donchian books are a 50/50 return proxy only.
// Preserve the exported ratios until the final display boundary.
func (v *barbellView) cryptoMark(raw []byte, rows []fleetCard, now time.Time) (*big.Rat, time.Time) {
	var doc struct {
		Expected time.Time `json:"expected_bar_ts"`
		Fleet    []json.RawMessage
	}
	v.CryptoStatus = "invalid"
	if len(raw) == 0 {
		v.CryptoStatus = "absent"
		return nil, time.Time{}
	}
	if len(rows) != 2 || len(raw) > 512<<10 || !uniquePublication(raw) || json.Unmarshal(raw, &doc) != nil || len(doc.Fleet) != 2 || doc.Expected.IsZero() || !doc.Expected.Equal(doc.Expected.UTC().Truncate(24*time.Hour)) {
		return nil, time.Time{}
	}
	total := new(big.Rat)
	symbols := map[string]string{"btc-donchian-55-20": "BTC/USD", "eth-donchian-55-20": "ETH/USD"}
	for i, r := range rows {
		var initial, value, high string
		var bars int
		var legs []map[string]string
		if readSourceFields(doc.Fleet[i], sourceField{"Initial", &initial}, sourceField{"Equity", &value}, sourceField{"Peak", &high}, sourceField{"Bars", &bars}, sourceField{"Legs", &legs}) != nil {
			return nil, time.Time{}
		}
		if r.Mode != "LIVE-FORWARD" || r.Freshness != "current" || bars <= 0 || len(r.Legs) != 1 || symbols[r.ID] != r.Legs[0].Symbol || len(legs) != 1 {
			return nil, time.Time{}
		}
		if !r.At.Equal(doc.Expected) {
			v.CryptoStatus = "misaligned"
			return nil, time.Time{}
		}
		l := legs[0]
		var seed, equity, peak, cash, qty, basis, profit, open, mark big.Rat
		for dst, s := range map[*big.Rat]string{&seed: l["Initial"], &equity: value, &peak: high, &cash: l["Cash"], &qty: l["Qty"], &basis: l["Basis"], &profit: l["Realized"], &open: l["Unrealized"], &mark: l["Mark"]} {
			if len(s) > 1024 || !amountSyntax.MatchString(s) {
				return nil, time.Time{}
			}
			if _, ok := dst.SetString(s); !ok {
				return nil, time.Time{}
			}
		}
		balance := new(big.Rat).Add(&seed, &profit)
		if l["Initial"] != initial || seed.Cmp(big.NewRat(10000, 1)) != 0 || cash.Sign() < 0 || qty.Sign() < 0 || basis.Sign() < 0 || mark.Sign() <= 0 || equity.Cmp(&peak) > 0 ||
			new(big.Rat).Add(&cash, &basis).Cmp(balance) != 0 || balance.Add(balance, &open).Cmp(&equity) != 0 ||
			new(big.Rat).Add(&cash, new(big.Rat).Mul(&qty, &mark)).Cmp(&equity) != 0 {
			return nil, time.Time{}
		}
		total.Add(total, &equity)
	}
	yesterday := now.Truncate(24*time.Hour).AddDate(0, 0, -1)
	if doc.Expected.After(yesterday) {
		return nil, time.Time{}
	}
	v.CryptoAt = doc.Expected.UTC().Format(time.DateOnly)
	v.CryptoStatus = "current"
	if doc.Expected.Before(yesterday) {
		v.CryptoStatus = "stale"
	}
	total.Mul(total, big.NewRat(225, 20000))
	v.Crypto = total.FloatString(2)
	return total, doc.Expected
}

func (c *console) barbell(raw []byte, rows []fleetCard, now time.Time) barbellView {
	v := barbellView{Status: "unavailable", Breaker: "unknown", Reserve: "50.00"}
	crypto, day := v.cryptoMark(raw, rows, now)
	data, status := etfPublication(c.files.Fleet)
	v.ETFStatus = status
	if data == nil {
		return v
	}
	etf, session := v.etfMark(data, now)
	if v.CryptoStatus != "current" || v.ETFStatus != "current" {
		return v
	}
	if !day.Equal(session) {
		v.Status = "misaligned"
		return v
	}
	nav := new(big.Rat).Add(crypto, etf)
	nav.Add(nav, big.NewRat(50, 1))
	// Only consecutive observed daily marks share a peak. Never infer a
	// historical high from the sum of independent sleeve highs.
	c.mu.Lock()
	defer c.mu.Unlock()
	if day.Before(c.last) {
		v.Status = "misaligned"
		return v
	}
	if c.peak == nil || day.After(c.last.AddDate(0, 0, 1)) {
		c.first = day
		c.peak = new(big.Rat).Set(nav)
	}
	c.last = day
	if nav.Cmp(c.peak) > 0 {
		c.peak.Set(nav)
	}
	v.Status = "aligned"
	v.NAV = nav.FloatString(2)
	if day.After(c.first) {
		dd := new(big.Rat).Sub(nav, c.peak)
		dd.Mul(dd, big.NewRat(100, 1)).Quo(dd, c.peak)
		v.Drawdown = dd.FloatString(2)
		v.Since = c.first.UTC().Format(time.DateOnly)
		if dd.Cmp(big.NewRat(-15, 1)) <= 0 {
			v.Breaker = "DD hit"
		}
	}
	if nav.Cmp(big.NewRat(425, 1)) <= 0 {
		v.Breaker = "floor hit"
	}
	// Only aligned observations reach this point. Recovery cannot clear
	// the first observed breach, even if a later gap restarts the DD window.
	if v.Breaker != "unknown" && c.observedBreach == "" {
		c.observedBreach = v.Breaker + " on " + v.CryptoAt
	} else if v.Breaker == "unknown" && c.observedBreach != "" {
		v.Breaker = c.observedBreach
	}
	return v
}
