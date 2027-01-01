package barbellpaper

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"gelt/internal/money"
)

const SplitHold = "HOLD"

var splitSymbol = regexp.MustCompile(`^[A-Z][A-Z0-9.-]{0,15}$`)

type splitFixture struct {
	Schema string          `json:"schema"`
	Locked bool            `json:"tier3_locked"`
	Order  splitOrder      `json:"order"`
	Split  json.RawMessage `json:"split,omitempty"`
	After  string          `json:"post_split_fill,omitempty"`
}

type splitOrder struct {
	Side     string `json:"side"`
	Symbol   string `json:"symbol"`
	Date     string `json:"order_date"`
	Quantity string `json:"quantity"`
	Limit    string `json:"limit_price"`
	Filled   string `json:"filled_quantity"`
}

type splitRecord struct {
	Numerator   json.Number `json:"numerator"`
	Denominator json.Number `json:"denominator"`
	Effective   string      `json:"effective_date"`
	Evidence    string      `json:"evidence_id"`
}

// SplitCommitment reports unsigned limit notional for either side. A sell
// never credits cash. A hold retains the original order and its entire claim.
type SplitCommitment struct {
	Schema     string     `json:"schema"`
	Locked     bool       `json:"tier3_locked"`
	OwnerFloor string     `json:"owner_btc_floor"`
	Status     string     `json:"status"`
	Evidence   string     `json:"evidence_id,omitempty"`
	Order      splitOrder `json:"order"`
	Original   string     `json:"original_commitment_usd"`
	Remaining  string     `json:"remaining_commitment_usd"`
}

func splitDecimal(s string) (money.Decimal, bool) {
	if _, err := money.ParseWireDecimal(s); err != nil {
		return money.Decimal{}, false
	}
	d, err := money.Parse(s)
	return d, err == nil && d.Sign() >= 0
}

// settlementUSD pads finite dollar amounts to cents. A recurring limit
// or residual claim must instead retain its exact reduced fraction.
func splitUSD(d money.Decimal) string {
	if strings.Contains(d.String(), "/") {
		return d.String()
	}
	return settlementUSD(d)
}

// AdjustSplitCommitment applies one evidenced split to a synthetic open
// order. Only a subsequent fill in new units can reduce the open notional.
func AdjustSplitCommitment(raw []byte) (SplitCommitment, error) {
	if len(raw) > 4<<20 || !json.Valid(raw) {
		return SplitCommitment{}, errInput
	}
	// Marshal HTML-escapes even a nested RawMessage. Match that encoding
	// after syntax validation so malformed evidence reaches the HOLD path.
	var envelope bytes.Buffer
	json.HTMLEscape(&envelope, raw)
	var f splitFixture
	if !canonical(envelope.Bytes(), &f) || !f.Locked || f.Schema != "gelt.synthetic.split_commitment.v1" {
		return SplitCommitment{}, errInput
	}
	o := f.Order
	qty, qOK := splitDecimal(o.Quantity)
	price, pOK := splitDecimal(o.Limit)
	filled, fOK := splitDecimal(o.Filled)
	if (o.Side != "buy" && o.Side != "sell") || !splitSymbol.MatchString(o.Symbol) || !settlementDay(o.Date) ||
		!qOK || !pOK || !fOK || price.IsZero() || filled.Cmp(qty) >= 0 {
		return SplitCommitment{}, errInput
	}
	original := qty.Sub(filled).Mul(price)
	report := SplitCommitment{
		Schema: "gelt.synthetic.split_commitment_report.v1", Locked: true, OwnerFloor: OwnerBTCFloor,
		Status: SplitHold, Order: o, Original: splitUSD(original), Remaining: splitUSD(original),
	}
	if f.Split == nil {
		if f.After != "" {
			return SplitCommitment{}, errInput
		}
		report.Status = "UNCHANGED"
		return report, nil
	}
	var s splitRecord
	if !canonical(f.Split, &s) || !creditIdentity.MatchString(s.Evidence) ||
		!settlementDay(s.Effective) || s.Effective < o.Date {
		return report, nil
	}
	num, nOK := splitDecimal(s.Numerator.String())
	den, dOK := splitDecimal(s.Denominator.String())
	if !nOK || !dOK || num.IsZero() || den.IsZero() {
		return report, nil
	}

	// Scale cumulative fills with the order before adding any new fill.
	ratio := num.Quo(den)
	qty, filled, price = qty.Mul(ratio), filled.Mul(ratio), price.Quo(ratio)
	if f.After != "" {
		after, ok := splitDecimal(f.After)
		if !ok || after.Cmp(qty.Sub(filled)) > 0 {
			return SplitCommitment{}, errInput
		}
		filled = filled.Add(after)
	}
	o.Quantity, o.Filled, o.Limit = qty.String(), filled.String(), splitUSD(price)
	report.Status, report.Evidence, report.Order = "ADJUSTED", s.Evidence, o
	report.Remaining = splitUSD(qty.Sub(filled).Mul(price))
	return report, nil
}
