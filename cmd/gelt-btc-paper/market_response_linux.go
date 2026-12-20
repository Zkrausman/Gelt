//go:build gelt_btc_paper

package main

import (
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Only categorical text leaves the private journal. Never copy a raw
// provider message, which can contain request data or credentials.
type marketOutcome struct {
	Phase        string `json:"phase"`
	HTTPStatus   int    `json:"http_status,omitempty"`
	ProviderCode string `json:"provider_code,omitempty"`
	Message      string `json:"provider_message,omitempty"`
	RequestID    string `json:"request_id,omitempty"`
}

type marketTransport struct {
	api   paperAPI
	out   *marketOutcome
	grant func() error
}

var (
	requestToken   = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,96}$`)
	providerNumber = regexp.MustCompile(`^[0-9]{3,10}$`)
)

func (m marketTransport) safe(s string) bool {
	return !strings.Contains(s, m.api.secret) && !strings.Contains(s, m.api.key)
}

func (m marketTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.String() != marketRoute || req.Host != req.URL.Host || req.Context().Err() != nil || m.grant() != nil {
		return nil, errBeforePost
	}
	return m.record(req)
}

func (m marketTransport) record(req *http.Request) (*http.Response, error) {
	o := m.out
	o.Phase = "no_response"
	res, err := m.api.rt.RoundTrip(req)
	if res == nil {
		return nil, err
	}
	o.Phase = "invalid_response"
	if res.StatusCode >= 100 && res.StatusCode <= 599 {
		o.HTTPStatus = res.StatusCode
	}
	if id := res.Header.Get("X-Request-ID"); requestToken.MatchString(id) && m.safe(id) {
		o.RequestID = id
	}
	if err != nil || res.Body == nil || res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNoContent {
		return res, err
	}
	o.Phase = "http_error"
	// This is the sole consumer of a non-200 POST body. Leave an empty
	// body for the legacy request helper, which cannot grant settlement.
	raw, e := io.ReadAll(io.LimitReader(res.Body, 8193))
	_ = res.Body.Close()
	res.Body = http.NoBody
	if e != nil || len(raw) > 8192 || res.Header.Get("Content-Range") != "" || res.ContentLength >= 0 && res.ContentLength != int64(len(raw)) {
		return res, err
	}
	f := selectFields(raw, "code", "message")
	code := string(f["code"])
	if !providerNumber.MatchString(code) {
		code = f.str("code")
	}
	if providerNumber.MatchString(code) && m.safe(code) {
		o.ProviderCode = code
	}
	msg := strings.ToLower(f.str("message"))
	if msg != "" {
		o.Message = "redacted"
		for _, reason := range []string{"insufficient buying power", "insufficient balance", "client_order_id must be unique", "notional must be", "qty must be", "forbidden", "unauthorized", "invalid order", "too many requests"} {
			if strings.Contains(msg, reason) {
				o.Message = reason
				break
			}
		}
	}
	return res, err
}

func bindMarket(s store, payload, raw []byte) error {
	i := selectFields(payload, "client_order_id", "side", "qty", "notional")
	f := selectFields(raw, "id", "client_order_id", "symbol", "side", "type", "time_in_force", "qty", "notional", "status", "filled_qty")
	o := order{f.str("id"), f.str("status"), f.str("filled_qty")}
	fill := num(o.Filled)
	valid := validID(o.ID) && f.str("client_order_id") == i.str("client_order_id") && btc(f.str("symbol")) &&
		f.str("type") == "market" && f.str("time_in_force") == "ioc" && f.str("side") == i.str("side") && fill != nil && fill.Sign() >= 0
	switch i.str("side") {
	case "buy":
		valid = valid && i.str("notional") == "10.00" && same(f.str("notional"), num("10"))
	case "sell":
		qty := num(i.str("qty"))
		valid = valid && qty != nil && qty.Sign() > 0 && same(f.str("qty"), qty) && fill.Cmp(qty) <= 0 &&
			(o.Status != "filled" || fill.Cmp(qty) == 0) && (o.Status != "partially_filled" || fill.Cmp(qty) < 0)
	default:
		valid = false
	}
	switch o.Status {
	case "accepted", "new", "pending_new", "rejected":
		valid = valid && fill.Sign() == 0
	case "filled", "partially_filled":
		valid = valid && fill.Sign() > 0
	case "expired", "canceled":
	default:
		valid = false
	}
	if !valid {
		s.conflict(digest(raw))
		return errInvalidBinding
	}
	if !s.remember("broker", o.ID) || s.bind(o) != nil || !s.absent("conflict") {
		return errHold
	}
	return nil
}
