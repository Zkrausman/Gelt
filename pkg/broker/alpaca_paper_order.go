package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"gelt/internal/money"
	"gelt/pkg/config"
)

const (
	paperOrderBodyLimit = 256 * 1024
	paperOrderListLimit = 50
	maxPaperOrderQty    = 1000
	maxPaperOrderPrice  = 10000
)

var (
	ErrPaperOrderConfig      = errors.New("invalid paper order configuration or request")
	ErrPaperOrderResponse    = errors.New("invalid paper order response; outcome may be unknown")
	ErrPaperOrderUnavailable = errors.New("paper order request unavailable; outcome may be unknown")
	paperClientOrderID       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
	paperOrderInteger        = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
)

// PaperOrderHTTPError intentionally excludes provider text and credentials.
// A non-success response is not a confirmed order lifecycle state.
type PaperOrderHTTPError struct{ StatusCode int }

func (e *PaperOrderHTTPError) Error() string {
	return "paper order HTTP status " + strconv.Itoa(e.StatusCode)
}

// PaperOrderLeg represents an option contract, not an equity leg. PositionIntent
// is explicit; Ratio is one for a single leg.
type PaperOrderLeg struct {
	Symbol         string `json:"symbol"`
	Side           string `json:"side"`
	Ratio          int64  `json:"ratio"`
	PositionIntent string `json:"position_intent"`
}

// PaperOrderRequest is a bounded day limit order. The client ID is caller
// supplied and must be reused to reconcile an ambiguous submission, not changed
// to retry it. Positive spread prices are debit; negative prices are credit.
type PaperOrderRequest struct {
	ClientOrderID string          `json:"client_order_id"`
	Quantity      int64           `json:"quantity"`
	LimitPrice    money.Decimal   `json:"limit_price"`
	Legs          []PaperOrderLeg `json:"legs"`
}

func validOrderSideIntent(side, intent string) bool {
	return (side == "buy" || side == "sell") && (intent == side+"_to_open" || intent == side+"_to_close")
}

// ValidatePaperOrderRequest performs no I/O and is used by dry-run and submit.
func ValidatePaperOrderRequest(r PaperOrderRequest) error {
	if !paperClientOrderID.MatchString(r.ClientOrderID) || r.Quantity <= 0 || r.Quantity > maxPaperOrderQty ||
		len(r.Legs) < 1 || len(r.Legs) > 4 || !validLimitPrice(r.LimitPrice) {
		return ErrPaperOrderConfig
	}
	if len(r.Legs) == 1 && (r.LimitPrice.Sign() < 0 || r.Legs[0].Ratio != 1) {
		return ErrPaperOrderConfig
	}
	seen := map[string]bool{}
	root := ""
	gcd := int64(0)
	for _, leg := range r.Legs {
		identity, ok := parseOptionIdentity(leg.Symbol)
		if !ok || seen[leg.Symbol] || !validOrderSideIntent(leg.Side, leg.PositionIntent) ||
			leg.Ratio <= 0 || leg.Ratio > 8 || r.Quantity*leg.Ratio > maxPaperOrderQty ||
			(root != "" && identity.root != root) {
			return ErrPaperOrderConfig
		}
		root = identity.root
		for n := leg.Ratio; n != 0; {
			gcd, n = n, gcd%n
		}
		seen[leg.Symbol] = true
	}
	if gcd != 1 {
		return ErrPaperOrderConfig
	}
	return nil
}

type paperWireLeg struct {
	Symbol string `json:"symbol"`
	Side   string `json:"side"`
	Ratio  string `json:"ratio_qty"`
	Intent string `json:"position_intent"`
}

type paperWireRequest struct {
	ClientOrderID string         `json:"client_order_id"`
	Quantity      string         `json:"qty"`
	LimitPrice    string         `json:"limit_price"`
	Type          string         `json:"type"`
	TimeInForce   string         `json:"time_in_force"`
	OrderClass    string         `json:"order_class"`
	Symbol        string         `json:"symbol,omitempty"`
	Side          string         `json:"side,omitempty"`
	Intent        string         `json:"position_intent,omitempty"`
	Legs          []paperWireLeg `json:"legs,omitempty"`
}

func paperOrderPayload(r PaperOrderRequest) ([]byte, error) {
	if err := ValidatePaperOrderRequest(r); err != nil {
		return nil, err
	}
	w := paperWireRequest{ClientOrderID: r.ClientOrderID, Quantity: strconv.FormatInt(r.Quantity, 10), LimitPrice: r.LimitPrice.Fixed(2), Type: "limit", TimeInForce: "day"}
	if len(r.Legs) == 1 {
		w.OrderClass = "simple"
		w.Symbol, w.Side, w.Intent = r.Legs[0].Symbol, r.Legs[0].Side, r.Legs[0].PositionIntent
	} else {
		w.OrderClass = "mleg"
		for _, l := range r.Legs {
			w.Legs = append(w.Legs, paperWireLeg{l.Symbol, l.Side, strconv.FormatInt(l.Ratio, 10), l.PositionIntent})
		}
	}
	return json.Marshal(w)
}

// PaperOrderObservation is a sanitized broker snapshot. FilledQuantity is
// cumulative, not an inferred series of executions or an accounting record.
type PaperOrderObservation struct {
	OrderID            string          `json:"order_id"`
	ClientOrderID      string          `json:"client_order_id"`
	Status             string          `json:"status"`
	Quantity           int64           `json:"quantity"`
	FilledQuantity     int64           `json:"filled_quantity"`
	LimitPrice         money.Decimal   `json:"limit_price"`
	FilledAveragePrice *money.Decimal  `json:"filled_average_price,omitempty"`
	Legs               []PaperOrderLeg `json:"legs"`
}

// PaperOrderAdapter has no public transport override and never reads an
// environment variable. Methods may run concurrently; configuration is immutable.
type PaperOrderAdapter struct {
	baseURL, key, secret string
	client               *http.Client
}

func NewPaperOrderAdapter(rawBase, key, secret string) (*PaperOrderAdapter, error) {
	base, err := config.NormalizePaperAlpacaBaseURL(rawBase)
	if err != nil || !validPaperHeader(key) || !validPaperHeader(secret) {
		return nil, ErrPaperOrderConfig
	}
	return &PaperOrderAdapter{baseURL: base, key: key, secret: secret, client: newAlpacaReadOnlyHTTPClient()}, nil
}

func validPaperOrderID(id string) bool {
	return paperAccountID.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}

func (a *PaperOrderAdapter) validate(ctx context.Context) error {
	if a == nil || a.client == nil || ctx == nil || !validPaperHeader(a.key) || !validPaperHeader(a.secret) {
		return ErrPaperOrderConfig
	}
	base, err := config.NormalizePaperAlpacaBaseURL(a.baseURL)
	if err != nil || base != a.baseURL {
		return ErrPaperOrderConfig
	}
	if ctx.Err() != nil {
		return ErrPaperOrderUnavailable
	}
	return nil
}

func (a *PaperOrderAdapter) request(ctx context.Context, method, path string, query url.Values, payload []byte, expected int) ([]byte, error) {
	if err := a.validate(ctx); err != nil {
		return nil, err
	}
	base := a.baseURL
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, ErrPaperOrderConfig
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("APCA-API-KEY-ID", a.key)
	req.Header.Set("APCA-API-SECRET-KEY", a.secret)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
		// Never automatically replay a POST after a transport failure.
		req.GetBody = nil
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, ErrPaperOrderUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != expected {
		return nil, &PaperOrderHTTPError{StatusCode: resp.StatusCode}
	}
	if expected == http.StatusNoContent {
		return nil, nil
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	encoding := resp.Header.Values("Content-Encoding")
	if err != nil || media != "application/json" || len(resp.Header.Values("Content-Type")) != 1 ||
		(len(encoding) != 0 && (len(encoding) != 1 || encoding[0] != "identity")) || resp.ContentLength > paperOrderBodyLimit {
		return nil, ErrPaperOrderResponse
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, paperOrderBodyLimit+1))
	if err != nil {
		return nil, ErrPaperOrderUnavailable
	}
	if len(data) > paperOrderBodyLimit || !utf8.Valid(data) || !json.Valid(data) {
		return nil, ErrPaperOrderResponse
	}
	return data, nil
}

// Submit makes exactly one POST. A failed or malformed response is ambiguous;
// use GetByClientOrderID to reconcile instead of retrying with another ID.
func (a *PaperOrderAdapter) Submit(ctx context.Context, r PaperOrderRequest) (PaperOrderReceipt, error) {
	payload, err := paperOrderPayload(r)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	data, err := a.request(ctx, http.MethodPost, "/v2/orders", nil, payload, http.StatusOK)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	o, err := decodePaperOrder(data)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	receipt := newPaperReceipt(&r, &o)
	if err := validatePaperReceipt(receipt); err != nil {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	return receipt, nil
}

func (a *PaperOrderAdapter) GetStatus(ctx context.Context, id string) (PaperOrderReceipt, error) {
	if !validPaperOrderID(id) {
		return PaperOrderReceipt{}, ErrPaperOrderConfig
	}
	return a.get(ctx, "/v2/orders/"+id, url.Values{"nested": {"true"}}, id, "")
}

func (a *PaperOrderAdapter) GetByClientOrderID(ctx context.Context, id string) (PaperOrderReceipt, error) {
	if !paperClientOrderID.MatchString(id) {
		return PaperOrderReceipt{}, ErrPaperOrderConfig
	}
	data, err := a.request(ctx, http.MethodGet, "/v2/orders:by_client_order_id", url.Values{"client_order_id": {id}}, nil, http.StatusOK)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	// Client-ID lookup does not document a nested parameter. If it returns
	// an unnested multi-leg order, follow its validated ID with a nested GET.
	m, err := orderObject(data)
	if err != nil || orderString(m, "client_order_id") != id {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	if orderString(m, "order_class") == "mleg" && (len(m["legs"]) == 0 || string(m["legs"]) == "null") {
		p, err := a.GetStatus(ctx, orderString(m, "id"))
		if err != nil {
			return PaperOrderReceipt{}, err
		}
		if p.Observation.ClientOrderID != id || len(p.Observation.Legs) < 2 {
			return PaperOrderReceipt{}, ErrPaperOrderResponse
		}
		return p, nil
	}
	o, err := decodePaperOrder(data)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	return newPaperReceipt(nil, &o), nil
}

func (a *PaperOrderAdapter) get(ctx context.Context, path string, query url.Values, id, clientID string) (PaperOrderReceipt, error) {
	data, err := a.request(ctx, http.MethodGet, path, query, nil, http.StatusOK)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	o, err := decodePaperOrder(data)
	if err != nil || (id != "" && o.OrderID != id) || (clientID != "" && o.ClientOrderID != clientID) {
		return PaperOrderReceipt{}, ErrPaperOrderResponse
	}
	return newPaperReceipt(nil, &o), nil
}

// ListOpen returns one bounded page only; a full page is not a complete list.
func (a *PaperOrderAdapter) ListOpen(ctx context.Context) ([]PaperOrderReceipt, error) {
	query := url.Values{"status": {"open"}, "limit": {strconv.Itoa(paperOrderListLimit)}, "nested": {"true"}, "asset_class": {"us_option"}}
	data, err := a.request(ctx, http.MethodGet, "/v2/orders", query, nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil || items == nil || len(items) > paperOrderListLimit {
		return nil, ErrPaperOrderResponse
	}
	out := make([]PaperOrderReceipt, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		o, err := decodePaperOrder(item)
		if err != nil || seen[o.OrderID] || !paperOpenStatus(o.Status) {
			return nil, ErrPaperOrderResponse
		}
		seen[o.OrderID] = true
		out = append(out, newPaperReceipt(nil, &o))
	}
	return out, nil
}

// Cancel targets one validated paper order ID. A 204 only acknowledges the
// cancel request; callers must poll GetStatus for actual canceled status.
func (a *PaperOrderAdapter) Cancel(ctx context.Context, id string) (PaperOrderReceipt, error) {
	if !validPaperOrderID(id) {
		return PaperOrderReceipt{}, ErrPaperOrderConfig
	}
	// Confirm the ID identifies a supported options order, not an equity order.
	p, err := a.GetStatus(ctx, id)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	if !paperOpenStatus(p.Observation.Status) {
		return PaperOrderReceipt{}, ErrPaperOrderConfig
	}
	_, err = a.request(ctx, http.MethodDelete, "/v2/orders/"+id, nil, nil, http.StatusNoContent)
	if err != nil {
		return PaperOrderReceipt{}, err
	}
	p.CancelRequestAcknowledged = true
	return p, nil
}

func paperOpenStatus(s string) bool {
	switch s {
	case "new", "accepted", "pending_new", "partially_filled", "pending_cancel", "pending_replace", "accepted_for_bidding", "held", "stopped", "suspended", "calculated", "done_for_day":
		return true
	}
	return false
}

func validPaperOrderStatus(s string) bool {
	if paperOpenStatus(s) {
		return true
	}
	switch s {
	case "filled", "canceled", "expired", "rejected", "replaced":
		return true
	}
	return false
}

// Exact provider field spelling, duplicate rejection, and bounded raw body.
func orderObject(data []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return nil, ErrPaperOrderResponse
	}
	m := map[string]json.RawMessage{}
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok {
			return nil, ErrPaperOrderResponse
		}
		if _, ok := m[name]; ok {
			return nil, ErrPaperOrderResponse
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return nil, ErrPaperOrderResponse
		}
		m[name] = v
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') {
		return nil, ErrPaperOrderResponse
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, ErrPaperOrderResponse
	}
	return m, nil
}

func orderString(m map[string]json.RawMessage, name string) string {
	var s string
	if json.Unmarshal(m[name], &s) != nil {
		return ""
	}
	return s
}
func orderInteger(m map[string]json.RawMessage, name string) (int64, bool) {
	s := orderString(m, name)
	if len(s) > 8 || !paperOrderInteger.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}
func validLimitPrice(p money.Decimal) bool {
	if !p.Valid() || p.IsZero() || p.Abs().Cmp(money.Int(maxPaperOrderPrice)) > 0 {
		return false
	}
	cents, err := money.Parse(p.Fixed(2))
	return err == nil && cents == p
}
func orderPrice(m map[string]json.RawMessage, name string) (money.Decimal, bool) {
	s := string(m[name])
	if strings.HasPrefix(s, "\"") {
		s = orderString(m, name)
	}
	if len(s) > 24 || !paperMoney.MatchString(s) {
		return money.Decimal{}, false
	}
	v, err := money.Parse(s)
	return v, err == nil && v.Abs().Cmp(money.Int(maxPaperOrderPrice)) <= 0
}

func decodeOrderLeg(m map[string]json.RawMessage, ratio int64) PaperOrderLeg {
	return PaperOrderLeg{Symbol: orderString(m, "symbol"), Side: orderString(m, "side"), Ratio: ratio, PositionIntent: orderString(m, "position_intent")}
}

func decodePaperOrder(data []byte) (PaperOrderObservation, error) {
	invalid := func() (PaperOrderObservation, error) { return PaperOrderObservation{}, ErrPaperOrderResponse }
	m, err := orderObject(data)
	if err != nil {
		return invalid()
	}
	o := PaperOrderObservation{OrderID: orderString(m, "id"), ClientOrderID: orderString(m, "client_order_id"), Status: orderString(m, "status")}
	var ok bool
	if o.Quantity, ok = orderInteger(m, "qty"); !ok {
		return invalid()
	}
	if o.FilledQuantity, ok = orderInteger(m, "filled_qty"); !ok {
		return invalid()
	}
	if o.LimitPrice, ok = orderPrice(m, "limit_price"); !ok || orderString(m, "type") != "limit" || orderString(m, "time_in_force") != "day" {
		return invalid()
	}
	avg, exists := m["filled_avg_price"]
	if !exists {
		return invalid()
	}
	if string(avg) != "null" {
		p, ok := orderPrice(m, "filled_avg_price")
		if !ok {
			return invalid()
		}
		o.FilledAveragePrice = &p
	}
	class := orderString(m, "order_class")
	if class == "" && string(m["order_class"]) != `""` {
		return invalid()
	}
	switch class {
	case "simple", "":
		if orderString(m, "asset_class") != "us_option" {
			return invalid()
		}
		if raw, ok := m["legs"]; ok && string(raw) != "null" && string(raw) != "[]" {
			return invalid()
		}
		o.Legs = []PaperOrderLeg{decodeOrderLeg(m, 1)}
	case "mleg":
		if orderString(m, "side") != "" || orderString(m, "symbol") != "" {
			return invalid()
		}
		var legs []json.RawMessage
		if json.Unmarshal(m["legs"], &legs) != nil || len(legs) < 2 || len(legs) > 4 {
			return invalid()
		}
		for _, raw := range legs {
			l, err := orderObject(raw)
			if err != nil || orderString(l, "asset_class") != "us_option" {
				return invalid()
			}
			ratio, ok := orderInteger(l, "ratio_qty")
			if !ok {
				return invalid()
			}
			o.Legs = append(o.Legs, decodeOrderLeg(l, ratio))
		}
	default:
		return invalid()
	}
	if !validPaperObservation(o) {
		return invalid()
	}
	return o, nil
}

func validPaperObservation(o PaperOrderObservation) bool {
	if !validPaperOrderID(o.OrderID) || !validPaperOrderStatus(o.Status) || o.FilledQuantity < 0 || o.FilledQuantity > o.Quantity ||
		(o.Status == "filled" && o.FilledQuantity != o.Quantity) || (o.Status == "partially_filled" && (o.FilledQuantity == 0 || o.FilledQuantity >= o.Quantity)) ||
		(o.Status == "rejected" && o.FilledQuantity != 0) ||
		(o.FilledQuantity == 0) != (o.FilledAveragePrice == nil) {
		return false
	}
	if ValidatePaperOrderRequest(PaperOrderRequest{ClientOrderID: o.ClientOrderID, Quantity: o.Quantity, LimitPrice: o.LimitPrice, Legs: o.Legs}) != nil {
		return false
	}
	if o.FilledAveragePrice != nil {
		p := *o.FilledAveragePrice
		if !p.Valid() || p.Abs().Cmp(money.Int(maxPaperOrderPrice)) > 0 {
			return false
		}
		if len(o.Legs) > 1 && p.Cmp(o.LimitPrice) > 0 {
			return false
		}
		if len(o.Legs) == 1 && (p.Sign() <= 0 || (o.Legs[0].Side == "buy" && p.Cmp(o.LimitPrice) > 0) || (o.Legs[0].Side == "sell" && p.Cmp(o.LimitPrice) < 0)) {
			return false
		}
	}
	return true
}

// DecodePaperOrderRequest accepts exactly one small JSON order, with no unknown
// or duplicate fields. Canonical typed re-encoding prevents case aliases.
func DecodePaperOrderRequest(data []byte) (PaperOrderRequest, error) {
	var r PaperOrderRequest
	if len(data) > 8192 || !utf8.Valid(data) || !json.Valid(data) {
		return r, ErrPaperOrderConfig
	}
	m, err := orderObject(data)
	if err != nil || len(m) != 4 || len(m["client_order_id"]) == 0 || len(m["quantity"]) == 0 || len(m["limit_price"]) == 0 || len(m["legs"]) == 0 {
		return r, ErrPaperOrderConfig
	}
	var legs []json.RawMessage
	if json.Unmarshal(m["legs"], &legs) != nil || len(legs) < 1 || len(legs) > 4 {
		return r, ErrPaperOrderConfig
	}
	for _, raw := range legs {
		l, err := orderObject(raw)
		if err != nil || len(l) != 4 || len(l["symbol"]) == 0 || len(l["side"]) == 0 || len(l["ratio"]) == 0 || len(l["position_intent"]) == 0 {
			return r, ErrPaperOrderConfig
		}
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || ValidatePaperOrderRequest(r) != nil {
		return PaperOrderRequest{}, ErrPaperOrderConfig
	}
	return r, nil
}

// Compare order legs independent of provider list ordering.
func equalPaperOrderLegs(a, b []PaperOrderLeg) bool {
	if len(a) != len(b) {
		return false
	}
	for _, l := range a {
		found := false
		for _, other := range b {
			if l == other {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
