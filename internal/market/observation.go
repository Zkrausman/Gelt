// Package market defines provider-independent observations and bounded validation.
package market

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const ReadTimeout = 20 * time.Second
const PageCap = 3

var (
	optionsRoot   = regexp.MustCompile(`^[A-Z]{1,6}$`)
	optionsDate   = regexp.MustCompile(`^20[0-9]{2}-[0-9]{2}-[0-9]{2}$`)
	optionsNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// MarketRead records completion of each response body, before decoding it.
// Page numbers are one-based. AsOf is sampled after the terminal page has
// been checked. No caller can backdate an observation in the network API.
type MarketRead struct {
	Started  time.Time   `json:"started_utc"`
	Receipts []time.Time `json:"page_receipts_utc"`
	AsOf     time.Time   `json:"as_of_utc"`
}

// ValidTiming checks only the chronology of a completed bounded read.
func (r MarketRead) ValidTiming() bool {
	if r.Started.IsZero() || r.AsOf.Sub(r.Started) > ReadTimeout ||
		len(r.Receipts) < 1 || len(r.Receipts) > PageCap {
		return false
	}
	previous := r.Started
	for _, received := range r.Receipts {
		if received.Before(previous) || received.After(r.AsOf) {
			return false
		}
		previous = received
	}
	return true
}

// ChainQuote preserves missing sides and exact numbers. A missing row is
// distinct from a returned snapshot without latestQuote.
type ChainQuote struct {
	Symbol           string
	Page             int
	QuotePresent     bool
	Bid, Ask         string
	QuoteAt, TradeAt time.Time
}

type IndicativeChain struct {
	MarketRead
	Underlying, Expiry, Feed string
	Rows                     map[string]ChainQuote
}

// CryptoBar contains the original JSON numbers from one US five-minute
// aggregate. A bar can include quote midpoints and can be revised later.
type CryptoBar struct {
	Start  time.Time   `json:"start_utc"`
	Page   int         `json:"page"`
	Open   json.Number `json:"open"`
	High   json.Number `json:"high"`
	Low    json.Number `json:"low"`
	Close  json.Number `json:"close"`
	Volume json.Number `json:"volume"`
}

// ValidOHLCV compares the bounded decimal values without float rounding.
func (bar CryptoBar) ValidOHLCV() bool {
	o, okO := Number(bar.Open.String(), true)
	h, okH := Number(bar.High.String(), true)
	l, okL := Number(bar.Low.String(), true)
	c, okC := Number(bar.Close.String(), true)
	v, okV := Number(bar.Volume.String(), true)
	return okO && okH && okL && okC && okV && l.Sign() > 0 && v.Sign() >= 0 &&
		l.Cmp(o) <= 0 && o.Cmp(h) <= 0 && l.Cmp(c) <= 0 && c.Cmp(h) <= 0
}

type CryptoWindow struct {
	MarketRead
	Pair string
	Bars []CryptoBar
}

func ValidDate(value string) bool {
	if !optionsDate.MatchString(value) {
		return false
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

func ValidFeed(feed string) bool { return feed == "indicative" || feed == "opra" }

func Number(raw string, allowExponent bool) (*big.Rat, bool) {
	if len(raw) == 0 || len(raw) > 48 || !optionsNumber.MatchString(raw) {
		return nil, false
	}
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		if !allowExponent {
			return nil, false
		}
		exponent, err := strconv.Atoi(raw[i+1:])
		if err != nil || exponent < -32 || exponent > 32 {
			return nil, false
		}
	}
	n, ok := new(big.Rat).SetString(raw)
	return n, ok
}

func ValidSelection(underlying, expiry, feed string) bool {
	return ValidRoot(underlying) && ValidDate(expiry) && ValidFeed(feed)
}

func ValidRoot(root string) bool { return optionsRoot.MatchString(root) }
