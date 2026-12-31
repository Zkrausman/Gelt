package execsim

import (
	"errors"
	"strings"
	"time"

	"gelt/internal/money"
)

var ErrUnavailableUnitConversion = errors.New("UNAVAILABLE_UNIT_CONVERSION")

// EquityQuote describes one synthetic SIP ask. SessionDate is the exchange
// session's calendar date, independent of the machine's time zone.
type EquityQuote struct {
	SessionDate, Feed, SizeUnit, SchemaEra string
	Ask, Size                              money.Decimal
}

// EquityDepth measures displayed liquidity only. It makes no fill prediction.
type EquityDepth struct {
	Shares, DisplayedDepthUSD money.Decimal
}

// NormalizeEquityQuote checks the unit and era independently against the
// session. Only the synthetic standard 100-share lot convention is supported.
func NormalizeEquityQuote(q EquityQuote) (EquityDepth, error) {
	date, err := time.Parse(time.DateOnly, q.SessionDate)
	if err != nil || date.Year() == 0 || q.Feed != "sip" ||
		!q.Ask.Valid() || !q.Size.Valid() || q.Ask.Sign() <= 0 || q.Size.Sign() <= 0 ||
		strings.Contains(q.Ask.String(), "/") || strings.Contains(q.Size.String(), "/") {
		return EquityDepth{}, ErrUnavailableUnitConversion
	}

	shares := q.Size
	if q.SessionDate < "2025-11-03" {
		if q.SchemaEra != "pre_2025_11_03_cta_utp" || q.SizeUnit != "round_lots" {
			return EquityDepth{}, ErrUnavailableUnitConversion
		}
		shares = shares.Mul(money.Int(100))
	} else if q.SchemaEra != "post_2025_11_03_shares" || q.SizeUnit != "shares" {
		return EquityDepth{}, ErrUnavailableUnitConversion
	}

	depth := q.Ask.Mul(shares)
	if !shares.Valid() || !depth.Valid() {
		return EquityDepth{}, ErrUnavailableUnitConversion
	}
	return EquityDepth{Shares: shares, DisplayedDepthUSD: depth}, nil
}
