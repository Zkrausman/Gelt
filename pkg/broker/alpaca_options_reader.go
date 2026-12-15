package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/pkg/config"
)

var (
	ErrOptionsReadConfig      = errors.New("invalid options reader input")
	ErrOptionsReadUnavailable = errors.New("options read unavailable")
	ErrOptionsReadResponse    = errors.New("invalid options read response")
	ErrOptionsReadPageLimit   = errors.New("options read page limit reached")
)

const (
	optionsDataOrigin        = "https://data.alpaca.markets"
	optionsDataPath          = "/v1beta1/options/snapshots"
	optionsPageSize          = 50
	optionsPageCap           = 3
	optionsChainPageSize     = 100
	optionsChainDefaultPages = 20
	optionsChainMaxPages     = 50
	optionsBodyLimit         = 2 * 1024 * 1024
	optionsFixtureBodyLimit  = 256 * 1024
)

// OptionsReader is a standalone human-facing information reader. Its named
// methods have fixed destinations; no trading, account or execution wiring.
type OptionsReader struct {
	paperOrigin string
	client      *http.Client
}

func NewOptionsReader(rawPaperOrigin string) (*OptionsReader, error) {
	origin, err := config.NormalizePaperAlpacaBaseURL(rawPaperOrigin)
	if err != nil {
		return nil, ErrOptionsReadConfig
	}
	return &OptionsReader{paperOrigin: origin, client: newAlpacaReadOnlyHTTPClient()}, nil
}

// OptionsReadReport contains bounded display text only, not a trading signal,
// execution credential, entitlement assertion or reusable page cursor.
type OptionsReadReport struct {
	Text             string
	Records          int
	Pages            int
	MissingSnapshots int
}

// OptionsChainFilters limits one read-only chain request. Empty fields leave
// that filter unset; MaxPages zero selects the bounded default.
type OptionsChainFilters struct {
	StrikeMin string
	StrikeMax string
	Type      string
	MaxPages  int
}

var (
	optionsRoot   = regexp.MustCompile(`^[A-Z]{1,6}$`)
	optionsSymbol = regexp.MustCompile(`^([A-Z]{1,6})([0-9]{6})([CP])([0-9]{8})$`)
	optionsDate   = regexp.MustCompile(`^20[0-9]{2}-[0-9]{2}-[0-9]{2}$`)
	optionsNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
	optionsStrike = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

type optionIdentity struct{ root, date, right string }

func parseOptionIdentity(symbol string) (optionIdentity, bool) {
	m := optionsSymbol.FindStringSubmatch(symbol)
	if m == nil || m[4] == "00000000" {
		return optionIdentity{}, false
	}
	date, err := time.Parse("20060102", "20"+m[2])
	if err != nil {
		return optionIdentity{}, false
	}
	right := "call"
	if m[3] == "P" {
		right = "put"
	}
	return optionIdentity{m[1], date.Format("2006-01-02"), right}, true
}

func validOptionsDate(value string) bool {
	if !optionsDate.MatchString(value) {
		return false
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

func validOptionsFeed(feed string) bool { return feed == "indicative" || feed == "opra" }

func (r *OptionsReader) validate(ctx context.Context, key, secret string) error {
	if r == nil || r.client == nil || ctx == nil || !validPaperHeader(key) || !validPaperHeader(secret) {
		return ErrOptionsReadConfig
	}
	origin, err := config.NormalizePaperAlpacaBaseURL(r.paperOrigin)
	if err != nil || origin != r.paperOrigin {
		return ErrOptionsReadConfig
	}
	if ctx.Err() != nil {
		return ErrOptionsReadUnavailable
	}
	return nil
}

// ReadContracts lists metadata for one exact underlying, root and expiry.
func (r *OptionsReader) ReadContracts(ctx context.Context, key, secret, underlying, expiry string) (OptionsReadReport, error) {
	if err := r.validate(ctx, key, secret); err != nil {
		return OptionsReadReport{}, err
	}
	if !optionsRoot.MatchString(underlying) || !validOptionsDate(expiry) {
		return OptionsReadReport{}, ErrOptionsReadConfig
	}
	query := url.Values{"underlying_symbols": {underlying}, "root_symbol": {underlying}, "expiration_date": {expiry}, "status": {"active"}}
	return r.readPages(ctx, key, secret, r.paperOrigin+"/v2/options/contracts", query, "Paper contract metadata — requested underlying="+underlying+" expiry="+expiry, "", optionsPageSize, optionsPageCap, func(obj map[string]any) ([]optionDisplayRow, error) {
		list, ok := obj["option_contracts"].([]any)
		if !ok || len(list) > optionsPageSize {
			return nil, ErrOptionsReadResponse
		}
		rows := make([]optionDisplayRow, 0, len(list))
		for _, raw := range list {
			m, ok := raw.(map[string]any)
			if !ok {
				return nil, ErrOptionsReadResponse
			}
			row, err := contractDisplayRow(m, underlying, expiry)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
		return rows, nil
	}, nil)
}

// ValidateOptionsChainSelection checks the explicit bounded selection without I/O.
func ValidateOptionsChainSelection(underlying, expiry, feed string) error {
	if !optionsRoot.MatchString(underlying) || !validOptionsDate(expiry) || !validOptionsFeed(feed) {
		return ErrOptionsReadConfig
	}
	return nil
}

// ReadChain displays observations for one exact underlying/root and expiry.
// Feed must be declared; there is no default or entitlement fallback.
func (r *OptionsReader) ReadChain(ctx context.Context, key, secret, underlying, expiry, feed string) (OptionsReadReport, error) {
	return r.ReadChainFiltered(ctx, key, secret, underlying, expiry, feed, OptionsChainFilters{})
}

// ValidateOptionsChainFilters checks exact decimal strike bounds, option type,
// and the page-count ceiling without performing I/O.
func ValidateOptionsChainFilters(filters OptionsChainFilters) error {
	if filters.MaxPages < 0 || filters.MaxPages > optionsChainMaxPages ||
		(filters.Type != "" && filters.Type != "call" && filters.Type != "put") {
		return ErrOptionsReadConfig
	}
	var min, max *big.Rat
	var ok bool
	if filters.StrikeMin != "" {
		min, ok = validOptionsStrikeFilter(filters.StrikeMin)
		if !ok {
			return ErrOptionsReadConfig
		}
	}
	if filters.StrikeMax != "" {
		max, ok = validOptionsStrikeFilter(filters.StrikeMax)
		if !ok {
			return ErrOptionsReadConfig
		}
	}
	if min != nil && max != nil && min.Cmp(max) > 0 {
		return ErrOptionsReadConfig
	}
	return nil
}

// ReadChainFiltered validates provider results against the requested filters as
// well as sending them upstream, so an inconsistent response cannot render a
// misleading partial view.
func (r *OptionsReader) ReadChainFiltered(ctx context.Context, key, secret, underlying, expiry, feed string, filters OptionsChainFilters) (OptionsReadReport, error) {
	if err := r.validate(ctx, key, secret); err != nil {
		return OptionsReadReport{}, err
	}
	if err := ValidateOptionsChainSelection(underlying, expiry, feed); err != nil {
		return OptionsReadReport{}, err
	}
	if err := ValidateOptionsChainFilters(filters); err != nil {
		return OptionsReadReport{}, err
	}
	if filters.MaxPages == 0 {
		filters.MaxPages = optionsChainDefaultPages
	}
	query := url.Values{"root_symbol": {underlying}, "expiration_date": {expiry}, "feed": {feed}}
	if filters.StrikeMin != "" {
		query.Set("strike_price_gte", filters.StrikeMin)
	}
	if filters.StrikeMax != "" {
		query.Set("strike_price_lte", filters.StrikeMax)
	}
	if filters.Type != "" {
		query.Set("type", filters.Type)
	}
	min, _ := validOptionsStrikeFilter(filters.StrikeMin)
	max, _ := validOptionsStrikeFilter(filters.StrikeMax)
	heading := "Market-data option chain — requested underlying=" + underlying + " expiry=" + expiry
	if filters.StrikeMin != "" {
		heading += " strike-min>=" + filters.StrikeMin
	}
	if filters.StrikeMax != "" {
		heading += " strike-max<=" + filters.StrikeMax
	}
	if filters.Type != "" {
		heading += " type=" + filters.Type
	}
	return r.readPages(ctx, key, secret, optionsDataOrigin+optionsDataPath+"/"+underlying, query, heading, feed, optionsChainPageSize, filters.MaxPages, func(obj map[string]any) ([]optionDisplayRow, error) {
		return snapshotDisplayRows(obj, func(symbol string) bool {
			id, ok := parseOptionIdentity(symbol)
			if !ok || id.root != underlying || id.date != expiry || (filters.Type != "" && id.right != filters.Type) {
				return false
			}
			strikeDigits, err := strconv.ParseInt(symbol[len(symbol)-8:], 10, 64)
			if err != nil {
				return false
			}
			strike := new(big.Rat).SetFrac(big.NewInt(strikeDigits), big.NewInt(1000))
			return (min == nil || strike.Cmp(min) >= 0) && (max == nil || strike.Cmp(max) <= 0)
		}, optionsChainPageSize)
	}, nil)
}

// ReadSnapshots displays the explicitly named contract symbols only. Missing
// requested symbols are reported as unavailable, never fabricated as zeroes.
func (r *OptionsReader) ReadSnapshots(ctx context.Context, key, secret string, symbols []string, feed string) (OptionsReadReport, error) {
	if err := r.validate(ctx, key, secret); err != nil {
		return OptionsReadReport{}, err
	}
	selected, err := selectedOptionsSymbols(symbols, feed)
	if err != nil {
		return OptionsReadReport{}, err
	}
	query := url.Values{"symbols": {strings.Join(symbols, ",")}, "feed": {feed}}
	return r.readPages(ctx, key, secret, optionsDataOrigin+optionsDataPath, query, "Market-data option snapshots", feed, optionsPageSize, optionsPageCap, func(obj map[string]any) ([]optionDisplayRow, error) {
		return snapshotDisplayRows(obj, func(symbol string) bool { return selected[symbol] }, optionsPageSize)
	}, selected)
}

func validOptionsStrikeFilter(raw string) (*big.Rat, bool) {
	if len(raw) == 0 || len(raw) > 32 || !optionsStrike.MatchString(raw) {
		return nil, false
	}
	n, ok := new(big.Rat).SetString(raw)
	return n, ok && n.Sign() >= 0
}

func selectedOptionsSymbols(symbols []string, feed string) (map[string]bool, error) {
	if len(symbols) == 0 || len(symbols) > 16 || !validOptionsFeed(feed) {
		return nil, ErrOptionsReadConfig
	}
	selected := make(map[string]bool, len(symbols))
	for _, symbol := range symbols {
		if _, ok := parseOptionIdentity(symbol); !ok || selected[symbol] {
			return nil, ErrOptionsReadConfig
		}
		selected[symbol] = true
	}
	return selected, nil
}

type optionDisplayRow struct {
	symbol, text string
	quote        *SuppliedOptionQuote
}

func (r *OptionsReader) readPages(ctx context.Context, key, secret, endpoint string, query url.Values, heading, feed string, pageSize, pageCap int, decode func(map[string]any) ([]optionDisplayRow, error), selected map[string]bool) (OptionsReadReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	query.Set("limit", strconv.Itoa(pageSize))
	seenTokens := map[string]bool{}
	rows := map[string]string{}
	for page := 1; page <= pageCap; page++ {
		obj, err := r.optionsPage(ctx, key, secret, endpoint, query)
		if err != nil {
			return OptionsReadReport{}, err
		}
		pageRows, err := decode(obj)
		if err != nil {
			return OptionsReadReport{}, err
		}
		for _, row := range pageRows {
			if _, exists := rows[row.symbol]; exists {
				return OptionsReadReport{}, ErrOptionsReadResponse
			}
			rows[row.symbol] = row.text
		}
		token, present := obj["next_page_token"]
		if !present {
			return OptionsReadReport{}, ErrOptionsReadResponse
		}
		if token == nil {
			return renderOptionsReport(heading, feed, rows, selected, page), nil
		}
		next, ok := token.(string)
		if !ok || !validOptionsCursor(next, key, secret) || seenTokens[next] || len(pageRows) == 0 {
			return OptionsReadReport{}, ErrOptionsReadResponse
		}
		if page == pageCap {
			return OptionsReadReport{}, ErrOptionsReadPageLimit
		}
		seenTokens[next] = true
		query.Set("page_token", next)
	}
	return OptionsReadReport{}, ErrOptionsReadPageLimit
}

func validOptionsCursor(token, key, secret string) bool {
	return validOptionsCursorShape(token) && !strings.Contains(token, key) && !strings.Contains(token, secret)
}

func validOptionsCursorShape(token string) bool {
	if len(token) == 0 || len(token) > 512 {
		return false
	}
	for i := 0; i < len(token); i++ {
		if token[i] < 0x21 || token[i] > 0x7e {
			return false
		}
	}
	return true
}

func (r *OptionsReader) optionsPage(ctx context.Context, key, secret, endpoint string, query url.Values) (map[string]any, error) {
	if ctx.Err() != nil {
		return nil, ErrOptionsReadUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, ErrOptionsReadConfig
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("APCA-API-KEY-ID", key)
	req.Header.Set("APCA-API-SECRET-KEY", secret)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, ErrOptionsReadUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrOptionsReadUnavailable
	}
	body, err := readMarketBody(resp)
	if err != nil {
		return nil, err
	}
	return decodeOptionsObject(body)
}

// readMarketBody bounds the wire representation before any decoding. The
// shadow reader records each page's receipt at body completion.
func readMarketBody(resp *http.Response) ([]byte, error) {
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	encoding := resp.Header.Values("Content-Encoding")
	if err != nil || media != "application/json" || len(resp.Header.Values("Content-Type")) != 1 ||
		(len(encoding) != 0 && (len(encoding) != 1 || encoding[0] != "identity")) || resp.ContentLength > optionsBodyLimit {
		return nil, ErrOptionsReadResponse
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, optionsBodyLimit+1))
	if err != nil {
		return nil, ErrOptionsReadUnavailable
	}
	if len(body) > optionsBodyLimit {
		return nil, ErrOptionsReadResponse
	}
	return body, nil
}

// Decode one bounded, UTF-8 JSON object with duplicate-name and nesting checks;
// retain original numeric lexemes. Unknown fields never enter display output.
func decodeOptionsObject(body []byte) (map[string]any, error) {
	if !utf8.Valid(body) || !json.Valid(body) {
		return nil, ErrOptionsReadResponse
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	value, err := readOptionsJSON(d, 0)
	obj, ok := value.(map[string]any)
	if err != nil || !ok {
		return nil, ErrOptionsReadResponse
	}
	return obj, nil
}

func readOptionsJSON(d *json.Decoder, depth int) (any, error) {
	if depth > 16 {
		return nil, ErrOptionsReadResponse
	}
	token, err := d.Token()
	if err != nil {
		return nil, ErrOptionsReadResponse
	}
	switch token {
	case json.Delim('{'):
		obj := map[string]any{}
		for d.More() {
			nameToken, err := d.Token()
			name, ok := nameToken.(string)
			if err != nil || !ok {
				return nil, ErrOptionsReadResponse
			}
			if _, exists := obj[name]; exists {
				return nil, ErrOptionsReadResponse
			}
			value, err := readOptionsJSON(d, depth+1)
			if err != nil {
				return nil, err
			}
			obj[name] = value
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return nil, ErrOptionsReadResponse
		}
		return obj, nil
	case json.Delim('['):
		var list []any
		list = make([]any, 0)
		for d.More() {
			value, err := readOptionsJSON(d, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return nil, ErrOptionsReadResponse
		}
		return list, nil
	default:
		return token, nil
	}
}

// Numbers are bounded before exact rational comparison; retain the original
// decimal/exponent spelling for the human report rather than round to float.
func validOptionsNumber(raw string, allowExponent bool) (*big.Rat, bool) {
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

func contractDisplayRow(m map[string]any, underlying, expiry string) (optionDisplayRow, error) {
	symbol, ok := m["symbol"].(string)
	id, valid := parseOptionIdentity(symbol)
	if !ok || !valid || id.root != underlying || id.date != expiry || m["root_symbol"] != underlying ||
		m["underlying_symbol"] != underlying || m["expiration_date"] != expiry || m["type"] != id.right || m["status"] != "active" {
		return optionDisplayRow{}, ErrOptionsReadResponse
	}
	style, ok := m["style"].(string)
	if !ok || (style != "american" && style != "european") {
		return optionDisplayRow{}, ErrOptionsReadResponse
	}
	tradable, ok := m["tradable"].(bool)
	if !ok {
		return optionDisplayRow{}, ErrOptionsReadResponse
	}
	values := []string{}
	for _, name := range []string{"strike_price", "multiplier", "size"} {
		raw, ok := m[name].(string)
		n, valid := validOptionsNumber(raw, false)
		if !ok || !valid || n.Sign() <= 0 {
			return optionDisplayRow{}, ErrOptionsReadResponse
		}
		values = append(values, raw)
	}
	// The symbol's eight strike digits represent the narrow local subset
	// (thousandths); reject a mismatch rather than infer adjusted contracts.
	strikeDigits := symbol[len(symbol)-8:]
	digits, err := strconv.ParseInt(strikeDigits, 10, 64)
	if err != nil {
		return optionDisplayRow{}, ErrOptionsReadResponse
	}
	encoded := big.NewRat(digits, 1000)
	strike, _ := validOptionsNumber(values[0], false)
	if encoded.Cmp(strike) != 0 {
		return optionDisplayRow{}, ErrOptionsReadResponse
	}
	interest, err := optionalContractDatum(m, "open_interest", "open_interest_date", true)
	if err != nil {
		return optionDisplayRow{}, err
	}
	closePrice, err := optionalContractDatum(m, "close_price", "close_price_date", false)
	if err != nil {
		return optionDisplayRow{}, err
	}
	return optionDisplayRow{symbol: symbol, text: fmt.Sprintf("%s expiry=%s type=%s style=%s strike=%s multiplier=%s size=%s status=active reported-tradable=%t open-interest=%s close-price=%s", symbol, expiry, id.right, style, values[0], values[1], values[2], tradable, interest, closePrice)}, nil
}

func optionalContractDatum(m map[string]any, valueName, dateName string, integer bool) (string, error) {
	if m[valueName] == nil && m[dateName] == nil {
		return "N/A", nil
	}
	raw, ok := m[valueName].(string)
	n, valid := validOptionsNumber(raw, false)
	date, dateOK := m[dateName].(string)
	if !ok || !valid || n.Sign() < 0 || (integer && !n.IsInt()) || !dateOK || !validOptionsDate(date) {
		return "", ErrOptionsReadResponse
	}
	return raw + "@" + date, nil
}

func snapshotDisplayRows(obj map[string]any, allowed func(string) bool, maxRows int) ([]optionDisplayRow, error) {
	snapshots, ok := obj["snapshots"].(map[string]any)
	if !ok || len(snapshots) > maxRows {
		return nil, ErrOptionsReadResponse
	}
	rows := make([]optionDisplayRow, 0, len(snapshots))
	for symbol, raw := range snapshots {
		if !allowed(symbol) {
			return nil, ErrOptionsReadResponse
		}
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, ErrOptionsReadResponse
		}
		row, err := snapshotDisplayRow(symbol, m)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func optionalNumber(m map[string]any, name string, nonnegative bool) (string, *big.Rat, error) {
	value := m[name]
	if value == nil {
		return "N/A", nil, nil
	}
	num, ok := value.(json.Number)
	n, valid := validOptionsNumber(string(num), true)
	if !ok || !valid || (nonnegative && n.Sign() < 0) {
		return "", nil, ErrOptionsReadResponse
	}
	return string(num), n, nil
}

func optionalSize(m map[string]any, name string) (string, error) {
	raw, n, err := optionalNumber(m, name, true)
	if err != nil || (n != nil && !n.IsInt()) {
		return "", ErrOptionsReadResponse
	}
	return raw, nil
}

func snapshotTimestamp(m map[string]any) (string, error) {
	raw, ok := m["t"].(string)
	if !ok || len(raw) > 40 {
		return "", ErrOptionsReadResponse
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return "", ErrOptionsReadResponse
	}
	return t.UTC().Format(time.RFC3339Nano), nil
}

func snapshotDisplayRow(symbol string, m map[string]any) (optionDisplayRow, error) {
	quoteText, tradeText := "quote=N/A", "trade=N/A"
	var observation *SuppliedOptionQuote
	if value := m["latestQuote"]; value != nil {
		q, ok := value.(map[string]any)
		if !ok {
			return optionDisplayRow{}, ErrOptionsReadResponse
		}
		bid, b, err := optionalNumber(q, "bp", true)
		if err != nil {
			return optionDisplayRow{}, err
		}
		ask, a, err := optionalNumber(q, "ap", true)
		if err != nil || a == nil || b == nil || a.Cmp(b) < 0 {
			return optionDisplayRow{}, ErrOptionsReadResponse
		}
		ts, err := snapshotTimestamp(q)
		if err != nil {
			return optionDisplayRow{}, err
		}
		bidSize, err := optionalSize(q, "bs")
		if err != nil {
			return optionDisplayRow{}, err
		}
		askSize, err := optionalSize(q, "as")
		if err != nil {
			return optionDisplayRow{}, err
		}
		quoteText = fmt.Sprintf("quote bid=%s ask=%s bid-size=%s ask-size=%s at=%s", bid, ask, bidSize, askSize, ts)
		observation = &SuppliedOptionQuote{Bid: bid, Ask: ask, Timestamp: ts}
	}
	if value := m["latestTrade"]; value != nil {
		tr, ok := value.(map[string]any)
		if !ok {
			return optionDisplayRow{}, ErrOptionsReadResponse
		}
		price, p, err := optionalNumber(tr, "p", true)
		if err != nil || p == nil {
			return optionDisplayRow{}, ErrOptionsReadResponse
		}
		ts, err := snapshotTimestamp(tr)
		if err != nil {
			return optionDisplayRow{}, err
		}
		size, err := optionalSize(tr, "s")
		if err != nil {
			return optionDisplayRow{}, err
		}
		tradeText = fmt.Sprintf("trade price=%s size=%s at=%s", price, size, ts)
	}
	greeks := map[string]any{}
	if value := m["greeks"]; value != nil {
		var ok bool
		greeks, ok = value.(map[string]any)
		if !ok {
			return optionDisplayRow{}, ErrOptionsReadResponse
		}
	}
	values := []string{}
	for _, name := range []string{"delta", "gamma", "theta", "vega", "rho"} {
		raw, _, err := optionalNumber(greeks, name, false)
		if err != nil {
			return optionDisplayRow{}, err
		}
		values = append(values, name+"="+raw)
	}
	iv, _, err := optionalNumber(m, "impliedVolatility", true)
	if err != nil {
		return optionDisplayRow{}, err
	}
	return optionDisplayRow{symbol: symbol, text: fmt.Sprintf("%s | %s | %s | IV=%s | %s", symbol, quoteText, tradeText, iv, strings.Join(values, " ")), quote: observation}, nil
}

func renderOptionsReport(heading, feed string, rows map[string]string, selected map[string]bool, pages int) OptionsReadReport {
	var b strings.Builder
	fmt.Fprintln(&b, "READ-ONLY OPTIONS INFORMATION — not execution authority or advice")
	fmt.Fprintln(&b, heading)
	if feed != "" {
		fmt.Fprintf(&b, "Requested feed: %s (entitlement and freshness unverified)\n", feed)
		if feed == "indicative" {
			fmt.Fprintln(&b, "Indicative feed may contain delayed trades and modified quotes.")
		}
	}
	fmt.Fprintf(&b, "Returned records: %d | completed pages: %d\n", len(rows), pages)
	symbols := make([]string, 0, len(rows)+len(selected))
	for symbol := range rows {
		symbols = append(symbols, symbol)
	}
	missing := 0
	for symbol := range selected {
		if _, ok := rows[symbol]; !ok {
			symbols = append(symbols, symbol)
			missing++
		}
	}
	sort.Strings(symbols)
	for _, symbol := range symbols {
		if row, ok := rows[symbol]; ok {
			fmt.Fprintln(&b, row)
		} else {
			fmt.Fprintf(&b, "%s snapshot=N/A (not returned)\n", symbol)
		}
	}
	if len(rows) == 0 {
		fmt.Fprintln(&b, "No records returned; coverage and eligibility are unverified.")
	}
	fmt.Fprintln(&b, "N/A means not supplied, not zero. No account or order permission verified.")
	return OptionsReadReport{Text: b.String(), Records: len(rows), Pages: pages, MissingSnapshots: missing}
}
