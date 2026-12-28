package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

var errCollarArgs = errors.New("usage: gelt-execsim collar -max-spread-bps N -collar-bps M")
var errCollarRecord = errors.New("invalid collar record")

func collarFlags(args []string) (execsim.CollarPolicy, error) {
	var p execsim.CollarPolicy
	fs := flag.NewFlagSet("collar", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for name, target := range map[string]*money.Decimal{"max-spread-bps": &p.MaxSpreadBPS, "collar-bps": &p.CollarOffsetBPS} {
		seen := false
		fs.Func(name, "", func(s string) error {
			v, err := money.Parse(s)
			if seen || err != nil || v.Sign() < 0 {
				return errCollarArgs
			}
			*target, seen = v, true
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || fs.NFlag() != 2 {
		return p, errCollarArgs
	}
	return p, nil
}

// A duplicate flag or a case alias must never override an emergency
// instruction. Decode only distinct, exact keys, including within quotes.
func collarObject(raw []byte, fields map[string]any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for dec.More() {
		tok, err := dec.Token()
		name, ok := tok.(string)
		var value json.RawMessage
		if !ok || err != nil || fields[name] == nil || dec.Decode(&value) != nil || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	tok, err := dec.Token()
	return err == nil && tok == json.Delim('}') && dec.Decode(new(json.RawMessage)) == io.EOF
}

func collarRecord(raw []byte, p execsim.CollarPolicy) (execsim.CollarReport, error) {
	var empty execsim.CollarReport
	var d execsim.Decision
	var quotes []json.RawMessage
	var qty json.RawMessage
	d.Participation = money.Int(1)
	if !utf8.Valid(raw) || !collarObject(raw, map[string]any{
		"strategy_id": &d.Strategy, "symbol": &d.Symbol, "side": &d.Side, "qty": &qty,
		"max_participation_pct": &d.Participation, "quotes": &quotes,
		"latency_quotes": &d.Offset, "k_bps": &d.Impact, "ideal_bps": &d.Ideal,
		"maker_bps": &p.MakerFeeBPS, "taker_bps": &p.TakerFeeBPS, "emergency_flatten": &p.EmergencyFlatten,
	}) || len(quotes) != 1 || (!p.EmergencyFlatten && d.Participation.IsZero()) {
		return empty, errCollarRecord
	}
	var err error
	d.Qty, err = number(qty)
	var q execsim.Quote
	if err != nil || !collarObject(quotes[0], map[string]any{
		"schema": &q.Schema, "ts_utc": &q.Time, "symbol": &q.Symbol, "source": &q.Source,
		"bid": &q.Bid, "ask": &q.Ask, "bid_size": &q.BidSize, "ask_size": &q.AskSize,
		"mid": &q.Mid, "spread_bps": &q.Spread, "imbalance": &q.Imbalance,
	}) {
		return empty, errCollarRecord
	}
	return execsim.EvaluateCollar(q, d, p)
}

func runCollar(args []string, input io.Reader, out io.Writer) error {
	p, err := collarFlags(args)
	if err != nil {
		return err
	}
	scan := bufio.NewScanner(input)
	scan.Buffer(nil, 4<<20)
	enc := json.NewEncoder(out)
	n := 0
	for scan.Scan() {
		n++
		report, err := collarRecord(scan.Bytes(), p)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		wire, err := collarDisplay(report)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		if err := enc.Encode(wire); err != nil {
			return err
		}
	}
	if scan.Err() != nil || n == 0 {
		return errors.New("empty, oversized or unreadable collar stream")
	}
	return nil
}

type collarTierJSON struct {
	Stress             int               `json:"stress"`
	FeeUSD             money.WireDecimal `json:"fee_usd"`
	MarketFeeUSD       money.WireDecimal `json:"market_fee_usd"`
	CashDeltaUSD       money.WireDecimal `json:"cash_delta_usd"`
	MarketCashDeltaUSD money.WireDecimal `json:"market_cash_delta_usd"`
	NetSavedBPS        money.WireDecimal `json:"net_saved_bps"`
}

type collarReportJSON struct {
	Schema      string            `json:"schema"`
	Strategy    string            `json:"strategy_id"`
	Symbol      string            `json:"symbol"`
	Side        string            `json:"side"`
	Time        time.Time         `json:"ts_utc"`
	Action      string            `json:"action"`
	Reason      string            `json:"reason"`
	SpreadBPS   money.WireDecimal `json:"spread_bps"`
	MarketPrice money.WireDecimal `json:"market_price"`
	FillPrice   money.WireDecimal `json:"fill_price"`
	FillQty     money.WireDecimal `json:"fill_qty"`
	UnfilledQty money.WireDecimal `json:"unfilled_qty"`
	Tiers       [3]collarTierJSON `json:"tiers"`
}

var errCollarRange = errors.New("collar report outside wire bounds")

// Keep rounding at the display boundary. Reject a positive price or
// quantity that would appear as zero, and require wire round trips.
func collarWire(dst *money.WireDecimal, d money.Decimal, places int) error {
	w, err := money.NewWireDecimal(d, places)
	if err != nil || len(w.String()) > 128 || places == 18 && !d.IsZero() && w.String() == (money.Decimal{}).Fixed(places) {
		return errCollarRange
	}
	*dst = w
	return nil
}

func collarDisplay(r execsim.CollarReport) (collarReportJSON, error) {
	out := collarReportJSON{Schema: "gelt.execsim.collar.v1", Strategy: r.Strategy, Symbol: r.Symbol, Side: r.Side, Time: r.Time, Action: r.Action, Reason: r.Reason}
	if collarWire(&out.SpreadBPS, r.SpreadBPS, 6) != nil ||
		collarWire(&out.MarketPrice, r.MarketPrice, 18) != nil ||
		collarWire(&out.FillPrice, r.FillPrice, 18) != nil ||
		collarWire(&out.FillQty, r.FillQty, 18) != nil ||
		collarWire(&out.UnfilledQty, r.UnfilledQty, 18) != nil {
		return collarReportJSON{}, errCollarRange
	}
	for i, t := range r.Tiers {
		o := &out.Tiers[i]
		o.Stress = t.Stress
		if collarWire(&o.FeeUSD, t.FeeUSD, 12) != nil ||
			collarWire(&o.MarketFeeUSD, t.MarketFeeUSD, 12) != nil ||
			collarWire(&o.CashDeltaUSD, t.CashDeltaUSD, 12) != nil ||
			collarWire(&o.MarketCashDeltaUSD, t.MarketCashDeltaUSD, 12) != nil ||
			collarWire(&o.NetSavedBPS, t.NetSavedBPS, 6) != nil {
			return collarReportJSON{}, errCollarRange
		}
	}
	return out, nil
}
