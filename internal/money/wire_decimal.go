package money

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strings"
)

// WireDecimal is a base-10 wire/display DTO that NEVER emits raw "num/den"
// rational strings on JSON boundaries (use Decimal inside lossless journals).
type WireDecimal struct {
	text string
}

var (
	wireSyntax  = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
	errBadWire  = errors.New("invalid wire decimal")
)

// NewWireDecimal rounds an exact Decimal to the requested fixed base-10 scale
// using big.Rat.FloatString (round half to even / shortest valid decimal).
func NewWireDecimal(d Decimal, scale int) (WireDecimal, error) {
	if !d.Valid() || scale < 0 || scale > 18 {
		return WireDecimal{}, errBadWire
	}
	r, ok := new(big.Rat).SetString(d.String())
	if !ok {
		return WireDecimal{}, errBadWire
	}
	out := r.FloatString(scale)
	if !wireSyntax.MatchString(out) {
		return WireDecimal{}, errBadWire
	}
	return WireDecimal{text: out}, nil
}

// ParseWireDecimal parses a canonical base-10 wire string (rejects "50/3").
func ParseWireDecimal(s string) (WireDecimal, error) {
	if len(s) > 128 || !wireSyntax.MatchString(s) || strings.Contains(s, "/") {
		return WireDecimal{}, errBadWire
	}
	return WireDecimal{text: s}, nil
}

func (w WireDecimal) String() string {
	if w.text == "" {
		return "0"
	}
	return w.text
}

func (w WireDecimal) MarshalJSON() ([]byte, error) {
	s := w.String()
	if !wireSyntax.MatchString(s) || strings.Contains(s, "/") {
		return nil, errBadWire
	}
	return json.Marshal(s)
}

func (w *WireDecimal) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return errBadWire
	}
	parsed, err := ParseWireDecimal(s)
	if err != nil {
		return err
	}
	*w = parsed
	return nil
}
