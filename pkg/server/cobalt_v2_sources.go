package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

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
