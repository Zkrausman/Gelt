//go:build gelt_btc_paper

// Command gelt-btc-paper is a one-intent paper validation tool. No daemon,
// configuration discovery, market data, model, or live order path.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const origin = "https://paper-api.alpaca.markets"

var (
	errHold = errors.New("paper validation unresolved")
	uuid    = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	decimal = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,15})(\.[0-9]{1,18})?$`)
)

func validID(s string) bool {
	return uuid.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}

func num(s string) *big.Rat {
	if !decimal.MatchString(s) {
		return nil
	}
	n, _ := new(big.Rat).SetString(s)
	return n
}

func same(s string, n *big.Rat) bool { x := num(s); return x != nil && n != nil && n.Cmp(x) == 0 }

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type fields map[string]json.RawMessage

func selectFields(raw []byte, names ...string) fields {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return nil
	}
	f := fields{}
	for d.More() {
		k, e := d.Token()
		key, ok := k.(string)
		var v json.RawMessage
		if e != nil || !ok || f[key] != nil || d.Decode(&v) != nil {
			return nil
		}
		if slices.Contains(names, key) {
			f[key] = v
		}
	}
	if t, e := d.Token(); e != nil || t != json.Delim('}') {
		return nil
	}
	if _, e := d.Token(); e != io.EOF {
		return nil
	}
	return f
}

func (f fields) str(k string) string {
	var s string
	if json.Unmarshal(f[k], &s) != nil {
		return ""
	}
	return s
}

type paperAPI struct {
	key, secret string
	rt          http.RoundTripper
}

func fixedTransport() *http.Transport {
	p := new(http.Protocols)
	p.SetHTTP1(true)
	return &http.Transport{Protocols: p, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
}

// Paths and methods are private constants except for a validated UUID.
// Direct RoundTrip has no client redirects, cookies or retry wrapper.
func (a paperAPI) request(ctx context.Context, method, path string, q url.Values, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	target := origin + "/v2/" + path
	if len(q) != 0 {
		target += "?" + q.Encode()
	}
	// #nosec G704 -- fixed HTTPS paper origin; only constant paths and validated UUIDs.
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil || ctx.Err() != nil || req.URL.Scheme != "https" || req.URL.Host != "paper-api.alpaca.markets" || req.URL.User != nil {
		return nil, errHold
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("APCA-API-KEY-ID", a.key)
	req.Header.Set("APCA-API-SECRET-KEY", a.secret)
	if body != nil {
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.rt.RoundTrip(req)
	if err != nil || res == nil || res.Body == nil {
		if method == http.MethodPost && err != errBeforePost {
			return nil, errNoResponse
		}
		return nil, errHold
	}
	defer func() { _ = res.Body.Close() }()
	if res.Request != req || req.URL.String() != target || ctx.Err() != nil {
		return nil, errInvalidResponse
	}
	if method == http.MethodDelete && res.StatusCode == 204 {
		return nil, nil
	}
	const maxBody = 1 << 20
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if method == http.MethodPost && res.StatusCode != http.StatusOK {
		if err != nil {
			media = ""
		}
		return nil, postFailure(res, media)
	}
	if err != nil || media != "application/json" || res.StatusCode != 200 || method == http.MethodDelete {
		return nil, errInvalidResponse
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || res.Header.Get("Content-Range") != "" || (res.ContentLength >= 0 && res.ContentLength != int64(len(raw))) || len(raw) > maxBody || !utf8.Valid(raw) || ctx.Err() != nil {
		return nil, errInvalidResponse
	}
	return raw, nil
}

func (a paperAPI) list(ctx context.Context, path string, q url.Values) ([]json.RawMessage, error) {
	raw, err := a.request(ctx, http.MethodGet, path, q, nil)
	var rows []json.RawMessage
	if err != nil || json.Unmarshal(raw, &rows) != nil || rows == nil {
		return nil, errHold
	}
	return rows, nil
}

func (a paperAPI) account(ctx context.Context, m plan, admit bool) (string, error) {
	cash, err := a.checkedAccount(ctx, m.Account, admit)
	if err != nil || num(cash) == nil || admit && !same(cash, num(m.Cash)) {
		return "", errHold
	}
	return cash, nil
}

func (a paperAPI) checkedAccount(ctx context.Context, account string, admit bool) (string, error) {
	raw, err := a.request(ctx, http.MethodGet, "account", nil, nil)
	if err != nil {
		return "", errHold
	}
	f := selectFields(raw, "id", "currency", "cash", "status", "trading_blocked", "account_blocked", "trade_suspended_by_user")
	cash := f.str("cash")
	if f.str("id") != account || f.str("currency") != "USD" {
		return "", errHold
	}
	if admit && (f.str("status") != "ACTIVE" || string(f["trading_blocked"]) != "false" || string(f["account_blocked"]) != "false" ||
		(f["trade_suspended_by_user"] != nil && string(f["trade_suspended_by_user"]) != "false")) {
		return "", errHold
	}
	return cash, nil
}

func (a paperAPI) noOpen(ctx context.Context, terminalClient, terminalID string, s store) bool {
	// An unfiltered account-wide query only needs one row to veto release.
	rows, e := a.list(ctx, "orders", url.Values{"status": {"open"}, "limit": {"1"}})
	// A terminal lookup cannot be reconciled with the same intent
	// still listed open. Preserve that fact even if the next list is empty.
	for _, raw := range rows {
		ids := selectFields(raw, "id", "client_order_id")
		if terminalClient != "" && (!validID(ids.str("id")) || strings.TrimSpace(ids.str("client_order_id")) == "" || ids.str("client_order_id") == terminalClient || ids.str("id") == terminalID) {
			s.conflict(terminalClient)
		}
	}
	return e == nil && len(rows) == 0
}

func (a paperAPI) preflight(ctx context.Context, m plan) error {
	if _, err := a.account(ctx, m, true); err != nil {
		return errHold
	}
	if !a.noOpen(ctx, "", "", store{}) {
		return errHold
	}
	rows, e := a.list(ctx, "positions", nil)
	if e != nil || len(rows) != 0 {
		return errHold
	}
	_, e = a.account(ctx, m, true)
	return e
}

type wire struct {
	Symbol string `json:"symbol"`
	Qty    string `json:"qty"`
	Side   string `json:"side"`
	Type   string `json:"type"`
	TIF    string `json:"time_in_force"`
	Price  string `json:"limit_price"`
	Client string `json:"client_order_id"`
}

func (m plan) payload() []byte {
	raw, _ := json.Marshal(wire{"BTC/USD", m.Qty, "buy", "limit", "gtc", m.Price, m.client()})
	return raw
}

type order struct{ ID, Status, Filled string }

func btc(s string) bool { return s == "BTC/USD" || s == "BTCUSD" }

func (m plan) decode(s store, raw []byte) (order, error) {
	// A second UUID for this exact intent remains a contradiction even
	// if the response also contains invalid economics.
	id := selectFields(raw, "id").str("id")
	client := selectFields(raw, "client_order_id").str("client_order_id")
	if !validID(id) || client != m.client() {
		// Both the sole POST and exact-client lookup address this intent.
		// An ambiguous successful identity cannot support later release.
		s.conflict(m.client())
		return order{}, errHold
	}
	if !s.remember("broker", id) {
		return order{}, errHold
	}
	f := selectFields(raw, "symbol", "asset_class", "side", "type", "time_in_force", "limit_price", "qty", "filled_qty", "status")
	o := order{id, f.str("status"), f.str("filled_qty")}
	fill := num(o.Filled)
	if !btc(f.str("symbol")) || f.str("asset_class") != "crypto" || f.str("side") != "buy" ||
		f.str("type") != "limit" || f.str("time_in_force") != "gtc" || !same(f.str("limit_price"), num(m.Price)) || !same(f.str("qty"), num(m.Qty)) ||
		fill == nil || fill.Sign() < 0 || fill.Cmp(num(m.Qty)) > 0 || o.Status == "" ||
		o.Status == "partially_filled" && (fill.Sign() == 0 || fill.Cmp(num(m.Qty)) == 0) {
		// An invalid required order field cannot erase evidence about
		// this intent. Unused response metadata is never selected.
		s.conflict(id)
		return order{}, errHold
	}
	return o, nil
}

func (a paperAPI) lookup(ctx context.Context, s store, m plan) (order, error) {
	raw, err := a.request(ctx, http.MethodGet, "orders:by_client_order_id", url.Values{"client_order_id": {m.client()}}, nil)
	if err != nil {
		return order{}, errHold
	}
	return m.decode(s, raw)
}

func validAuth(s string) bool {
	return len(s) > 0 && len(s) <= 256 && strings.IndexFunc(s, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

func (o order) terminal() bool {
	switch o.Status {
	case "filled", "canceled", "expired", "rejected":
		return true
	}
	return false
}
