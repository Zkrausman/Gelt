package execsim

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"gelt/internal/money"
)

var (
	errCollarSeal = errors.New("invalid synthetic collar calibration evidence or seal")
	collarNumber  = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)
	collarID      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
)

// This is the complete FLEET-922 output row, including the original units.
type collarAsk struct {
	Date       string `json:"session_date"`
	Feed       string `json:"feed"`
	Unit       string `json:"size_unit"`
	Era        string `json:"schema_era"`
	Ask        string `json:"ask"`
	Size       string `json:"size"`
	Shares     string `json:"shares"`
	Depth      string `json:"displayed_depth_usd"`
	Guaranteed bool   `json:"fill_guaranteed"`
}

type collarQuotes struct {
	Schema    string      `json:"schema"`
	Locked    bool        `json:"tier3_locked"`
	Synthetic bool        `json:"synthetic"`
	Quotes    []collarAsk `json:"quotes"`
}

type collarOutcome struct {
	ID      string `json:"order_id"`
	Side    string `json:"side"`
	Bid     string `json:"bid"`
	Limit   string `json:"limit_price"`
	Qty     string `json:"qty"`
	Status  string `json:"status"`
	Filled  string `json:"filled_qty"`
	Average string `json:"filled_avg_price"`
}

type collarObservations struct {
	QuotesSHA string          `json:"quotes_sha256"`
	Orders    []collarOutcome `json:"orders"`
}

type collarEvidence struct {
	Schema          string             `json:"schema"`
	Synthetic       bool               `json:"synthetic"`
	Locked          bool               `json:"tier3_locked"`
	Quotes          collarQuotes       `json:"normalized_quotes"`
	Observations    collarObservations `json:"observations"`
	ObservationsSHA string             `json:"observations_sha256"`
}

type collarSeal struct {
	Schema          string `json:"schema"`
	Synthetic       bool   `json:"synthetic"`
	Locked          bool   `json:"tier3_locked"`
	Normalized      bool   `json:"quote_units_normalized"`
	QuotesSHA       string `json:"quotes_sha256"`
	ObservationsSHA string `json:"observations_sha256"`
	Orders          int    `json:"orders"`
	Fills           int    `json:"fills"`
	FullFills       int    `json:"full_fills"`
	FillRate        string `json:"fill_rate_bps"`
	FullFillRate    string `json:"full_fill_rate_bps"`
	Intended        string `json:"intended_notional_usd"`
	Filled          string `json:"filled_notional_usd"`
	Unfinished      string `json:"unfinished_notional_usd"`
	Completion      string `json:"exposure_completion_bps"`
	Shortfall       string `json:"exposure_shortfall_bps"`
}

func collarDigest(group any) string {
	raw, err := json.Marshal(group)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func collarAmount(s string) (money.Decimal, bool) {
	if len(s) > 128 || !collarNumber.MatchString(s) {
		return money.Decimal{}, false
	}
	d, err := money.Parse(s)
	return d, err == nil
}

func (q collarAsk) normalized() (money.Decimal, bool) {
	ask, priced := collarAmount(q.Ask)
	size, sized := collarAmount(q.Size)
	if !priced || !sized || q.Guaranteed || len(q.Shares) > 128 || len(q.Depth) > 128 {
		return money.Decimal{}, false
	}
	got, err := NormalizeEquityQuote(EquityQuote{
		SessionDate: q.Date, Feed: q.Feed, SizeUnit: q.Unit, SchemaEra: q.Era, Ask: ask, Size: size,
	})
	return ask, err == nil && got.Shares.String() == q.Shares && got.DisplayedDepthUSD.String() == q.Depth
}

// The default synthetic collar crosses to the opposite touch only within
// 20 bps of midpoint spread. Displayed size is never used as a fill.
func (o collarOutcome) exposure(ask money.Decimal) (money.Decimal, money.Decimal, bool) {
	var zero money.Decimal
	bid, bidOK := collarAmount(o.Bid)
	limit, limitOK := collarAmount(o.Limit)
	qty, qtyOK := collarAmount(o.Qty)
	filled, filledOK := collarAmount(o.Filled)
	average, averageOK := collarAmount(o.Average)
	if !bidOK || !limitOK || !qtyOK || !filledOK || !averageOK || !positive(bid, qty) || bid.Cmp(ask) >= 0 {
		return zero, zero, false
	}
	mid := ask.Add(bid).Quo(money.Int(2))
	if ask.Sub(bid).Mul(scale).Cmp(mid.Mul(money.Int(20))) > 0 {
		return zero, zero, false
	}
	switch o.Side {
	case "buy":
		if limit != ask || average.Cmp(limit) > 0 {
			return zero, zero, false
		}
	case "sell":
		if limit != bid || !filled.IsZero() && average.Cmp(limit) < 0 {
			return zero, zero, false
		}
	default:
		return zero, zero, false
	}
	status := "closed_partial"
	switch {
	case filled.IsZero():
		status = "expired"
	case filled == qty:
		status = "filled"
	}
	if filled.Cmp(qty) > 0 || filled.IsZero() != average.IsZero() || o.Status != status {
		return zero, zero, false
	}
	// Freeze both legs at the limit. Price improvement cannot erase missing units.
	return qty.Mul(limit), filled.Mul(limit), true
}

// SealCollarCalibration binds the complete ordered quote report into the
// terminal observations. The envelope pins the observations in turn.
func SealCollarCalibration(raw []byte) ([]byte, error) {
	var e collarEvidence
	var compact bytes.Buffer
	if len(raw) > 16<<10 || json.Compact(&compact, raw) != nil || json.Unmarshal(raw, &e) != nil {
		return nil, errCollarSeal
	}
	// Exact round trip rejects omitted false fields, nulls, aliases and duplicate keys.
	canonical, err := json.Marshal(e)
	obs := e.Observations
	n := len(obs.Orders)
	if err != nil || !bytes.Equal(canonical, compact.Bytes()) || e.Schema != "gelt.synthetic.collar_calibration.v1" ||
		!e.Synthetic || !e.Locked || e.Quotes.Schema != "gelt.execsim.equity_quotes.v1" ||
		!e.Quotes.Synthetic || !e.Quotes.Locked || n == 0 || len(e.Quotes.Quotes) != n ||
		obs.QuotesSHA == "" || obs.QuotesSHA != collarDigest(e.Quotes) ||
		e.ObservationsSHA == "" || e.ObservationsSHA != collarDigest(obs) {
		return nil, errCollarSeal
	}

	s := collarSeal{Schema: "gelt.execsim.collar_calibration.seal.v1", Synthetic: true, Locked: true,
		Normalized: true, QuotesSHA: obs.QuotesSHA, ObservationsSHA: e.ObservationsSHA, Orders: n}
	var target, done money.Decimal
	seen := make(map[string]bool, n)
	for i, o := range obs.Orders {
		ask, ok := e.Quotes.Quotes[i].normalized()
		if !ok || !collarID.MatchString(o.ID) || seen[o.ID] {
			return nil, errCollarSeal
		}
		seen[o.ID] = true
		requested, actual, valid := o.exposure(ask)
		if !valid {
			return nil, errCollarSeal
		}
		if !actual.IsZero() {
			s.Fills++
		}
		if actual == requested {
			s.FullFills++
		}
		target, done = target.Add(requested), done.Add(actual)
	}
	missing := target.Sub(done)
	count := money.Int(int64(n))
	s.FillRate = money.Int(int64(s.Fills)).Mul(scale).Quo(count).Fixed(12)
	s.FullFillRate = money.Int(int64(s.FullFills)).Mul(scale).Quo(count).Fixed(12)
	s.Intended, s.Filled, s.Unfinished = target.String(), done.String(), missing.String()
	if len(s.Intended) > 128 || len(s.Filled) > 128 || len(s.Unfinished) > 128 {
		return nil, errCollarSeal
	}
	s.Completion = done.Mul(scale).Quo(target).Fixed(12)
	s.Shortfall = missing.Mul(scale).Quo(target).Fixed(12)
	return json.Marshal(s)
}

// VerifyCollarCalibration recomputes every field from the supplied evidence.
// Hashes commit to content, not provenance. The caller must retain the seal.
func VerifyCollarCalibration(raw, seal []byte) error {
	want, err := SealCollarCalibration(raw)
	if err != nil || !bytes.Equal(want, bytes.TrimSuffix(seal, []byte("\n"))) {
		return errCollarSeal
	}
	return nil
}
