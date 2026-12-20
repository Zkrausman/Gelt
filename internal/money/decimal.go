// Package money provides immutable exact values for execution and journals.
package money

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Decimal's zero value is zero. Canonical text makes copies comparable without
// sharing mutable big.Int storage. Recurring quotients retain their fraction.
type Decimal struct{ text string }

var (
	syntax     = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]{1,3})?$`)
	fraction   = regexp.MustCompile(`^-?[1-9][0-9]*/[1-9][0-9]*$`)
	errInvalid = errors.New("invalid or out-of-range decimal")
)

func Parse(s string) (Decimal, error) {
	if len(s) > 4096 || !syntax.MatchString(s) {
		return Decimal{}, errInvalid
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return Decimal{}, errInvalid
	}
	d := canonical(r)
	if !d.Valid() {
		return Decimal{}, errInvalid
	}
	return d, nil
}

// MustParse is for fixed decimal constants only.
func MustParse(s string) Decimal {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

func Int(n int64) Decimal {
	if n == 0 {
		return Decimal{}
	}
	return Decimal{strconv.FormatInt(n, 10)}
}

// Ratio converts an existing statistical or strategy ratio at its boundary.
func Ratio(v float64) Decimal {
	d, err := Parse(strconv.FormatFloat(v, 'g', -1, 64))
	if err != nil {
		return Decimal{"invalid"}
	}
	return d
}

func canonical(r *big.Rat) Decimal {
	if r.Sign() == 0 {
		return Decimal{}
	}
	places, finite := r.FloatPrec()
	if !finite {
		return Decimal{r.RatString()}
	}
	return Decimal{r.FloatString(places)}
}

func (d Decimal) String() string {
	if d.text == "" {
		return "0"
	}
	return d.text
}
func (d Decimal) IsZero() bool { return d.text == "" }
func (d Decimal) rat() *big.Rat {
	r, ok := new(big.Rat).SetString(d.String())
	if !ok {
		panic("invalid decimal operand")
	}
	return r
}

// Valid keeps journal values bounded and guards overflow at statistics edges.
func (d Decimal) Valid() bool {
	if d.text == "invalid" || len(d.text) > 4096 {
		return false
	}
	if len(d.text) < 309 {
		return true
	}
	return d.Abs().Cmp(maxValue) <= 0
}

var maxValue = Decimal{"17976931348623157" + strings.Repeat("0", 292)}

func (d Decimal) Sign() int {
	if d.IsZero() {
		return 0
	}
	if d.text[0] == '-' {
		return -1
	}
	return 1
}
func (d Decimal) Cmp(e Decimal) int       { return d.rat().Cmp(e.rat()) }
func (d Decimal) Add(e Decimal) Decimal   { return canonical(new(big.Rat).Add(d.rat(), e.rat())) }
func (d Decimal) Sub(e Decimal) Decimal   { return canonical(new(big.Rat).Sub(d.rat(), e.rat())) }
func (d Decimal) Mul(e Decimal) Decimal   { return canonical(new(big.Rat).Mul(d.rat(), e.rat())) }
func (d Decimal) Quo(e Decimal) Decimal   { return canonical(new(big.Rat).Quo(d.rat(), e.rat())) }
func (d Decimal) Abs() Decimal            { return canonical(new(big.Rat).Abs(d.rat())) }
func (d Decimal) Float64() float64        { v, _ := d.rat().Float64(); return v }
func (d Decimal) Fixed(places int) string { return d.rat().FloatString(places) }
func (d Decimal) Format(s fmt.State, verb rune) {
	if d.Valid() && (verb == 'f' || verb == 'g') {
		_, _ = fmt.Fprintf(s, fmt.FormatString(s, verb), d.Float64())
		return
	}
	_, _ = fmt.Fprint(s, d.String())
}

func (d Decimal) MarshalJSON() ([]byte, error) {
	if !d.Valid() {
		return nil, errInvalid
	}
	if strings.Contains(d.text, "/") {
		return json.Marshal(d.text)
	}
	return []byte(d.String()), nil
}
func (d *Decimal) UnmarshalJSON(raw []byte) error {
	s := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		// Only canonical non-terminating journal quotients use this encoding.
		if len(s) <= 4096 && fraction.MatchString(s) {
			r, ok := new(big.Rat).SetString(s)
			if ok {
				v := canonical(r)
				if v.text == s && v.Valid() {
					*d = v
					return nil
				}
			}
			return errInvalid
		}
	}
	v, err := Parse(s)
	if err == nil {
		*d = v
	}
	return err
}
