package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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
		if err := enc.Encode(report); err != nil {
			return err
		}
	}
	if scan.Err() != nil || n == 0 {
		return errors.New("empty, oversized or unreadable collar stream")
	}
	return nil
}
