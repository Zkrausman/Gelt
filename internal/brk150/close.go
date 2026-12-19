// Package brk150 compares already qualified native daily closes.
package brk150

import (
	"math/big"
	"regexp"
)

const Count = 150

var decimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]{1,2})?$`)

func positive(raw string) *big.Rat {
	if len(raw) > 48 || !decimal.MatchString(raw) {
		return nil
	}
	n, ok := new(big.Rat).SetString(raw)
	if !ok || n.Sign() <= 0 {
		return nil
	}
	return n
}

func Maximum(prior []string) string {
	if len(prior) != Count {
		return ""
	}
	best := ""
	var max *big.Rat
	for _, raw := range prior {
		n := positive(raw)
		if n == nil {
			return ""
		}
		if max == nil || n.Cmp(max) > 0 {
			best, max = raw, n
		}
	}
	return best
}

func Decision(high, close string) string {
	h, c := positive(high), positive(close)
	if h == nil || c == nil {
		return "NO_DECISION"
	}
	if c.Cmp(h) > 0 {
		return "LONG"
	}
	return "CASH"
}
