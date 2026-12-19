package broker

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

const (
	cryptoBarsURL     = optionsDataOrigin + "/v1beta3/crypto/us/bars"
	chainLimit        = 1000
	spotInterval      = 5 * time.Minute
	marketReadTimeout = 20 * time.Second
)

var (
	ErrMarketAuthentication = errors.New("market data authentication failed")
	ErrMarketForbidden      = errors.New("market data access denied")
	ErrMarketThrottled      = errors.New("market data rate limited")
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
	if r.Started.IsZero() || r.AsOf.Sub(r.Started) > marketReadTimeout ||
		len(r.Receipts) < 1 || len(r.Receipts) > optionsPageCap {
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

// ReadIndicativeChain reads one expiry on the Basic feed only. All pages
// must terminate cleanly, even when the selected rows arrived on page one.
func (r *OptionsReader) ReadIndicativeChain(ctx context.Context, key, secret, root, expiry string, symbols []string) (IndicativeChain, error) {
	return r.readIndicativeChain(ctx, key, secret, root, expiry, symbols, time.Now)
}

func (r *OptionsReader) readIndicativeChain(ctx context.Context, key, secret, root, expiry string, symbols []string, now func() time.Time) (IndicativeChain, error) {
	if err := r.validate(ctx, key, secret); err != nil {
		return IndicativeChain{}, err
	}
	if ValidateOptionsChainSelection(root, expiry, "indicative") != nil || len(symbols) == 0 || len(symbols) > 5 {
		return IndicativeChain{}, ErrOptionsReadConfig
	}
	selected := make(map[string]bool)
	identity := func(symbol string) (optionIdentity, bool) {
		id, ok := parseOptionIdentity(symbol)
		return id, ok && id.root == root && id.date == expiry
	}
	for _, symbol := range symbols {
		if _, ok := identity(symbol); !ok {
			return IndicativeChain{}, ErrOptionsReadConfig
		}
		selected[symbol] = true
	}
	chain := IndicativeChain{Underlying: root, Expiry: expiry, Feed: "indicative", Rows: make(map[string]ChainQuote)}
	seen := make(map[string]bool)
	query := url.Values{"root_symbol": {root}, "expiration_date": {expiry}, "feed": {"indicative"}, "limit": {strconv.Itoa(chainLimit)}}
	reader := observationReader{client: r.client, now: now, key: key, secret: secret}
	read, err := reader.pages(ctx, now().UTC(), optionsDataOrigin+optionsDataPath+"/"+root, query, func(obj map[string]any, page int) (int, error) {
		rows, ok := obj["snapshots"].(map[string]any)
		if !ok || len(rows) > chainLimit {
			return 0, ErrOptionsReadResponse
		}
		for symbol, raw := range rows {
			row, ok := raw.(map[string]any)
			id, matches := identity(symbol)
			if !ok || !matches || seen[symbol] || !matchesOptionEcho(row, symbol, id) {
				return 0, ErrOptionsReadResponse
			}
			seen[symbol] = true
			if selected[symbol] {
				quote, err := selectedQuote(symbol, id, row, page)
				if err != nil {
					return 0, err
				}
				chain.Rows[symbol] = quote
			}
		}
		return len(rows), nil
	})
	if err != nil {
		return IndicativeChain{}, err
	}
	chain.MarketRead = read
	return chain, nil
}

// The map key identifies the instrument. Some responses also echo identity
// inside the record. An echo can contradict the request, never prove rights.
func matchesMarketIdentity(row map[string]any, symbol, feed string) bool {
	return marketEcho(row, "symbol", symbol) && marketEcho(row, "S", symbol) && marketEcho(row, "feed", feed)
}

func marketEcho(row map[string]any, key, expected string) bool {
	value, present := row[key]
	return !present || value == expected
}

// id and the eight strike digits come from the already validated map key.
// A rounded float comparison could accept a different protective strike.
func matchesOptionEcho(row map[string]any, symbol string, id optionIdentity) bool {
	if !matchesMarketIdentity(row, symbol, "indicative") ||
		!marketEcho(row, "root_symbol", id.root) || !marketEcho(row, "underlying_symbol", id.root) ||
		!marketEcho(row, "expiration_date", id.date) || !marketEcho(row, "type", id.right) {
		return false
	}
	strike, present := row["strike_price"]
	if !present {
		return true
	}
	var raw string
	switch value := strike.(type) {
	case string:
		raw = value
	case json.Number:
		raw = value.String()
	default:
		return false
	}
	amount, ok := validOptionsNumber(raw, true)
	digits, err := strconv.ParseInt(symbol[len(symbol)-8:], 10, 64)
	return ok && err == nil && amount.Cmp(big.NewRat(digits, 1000)) == 0
}

func selectedQuote(symbol string, id optionIdentity, row map[string]any, page int) (ChainQuote, error) {
	out := ChainQuote{Symbol: symbol, Page: page}
	for _, name := range []string{"latestQuote", "latestTrade"} {
		if row[name] == nil {
			continue
		}
		event, ok := row[name].(map[string]any)
		if !ok || !matchesOptionEcho(event, symbol, id) {
			return ChainQuote{}, ErrOptionsReadResponse
		}
		at, err := marketTimestamp(event["t"])
		if err != nil {
			return ChainQuote{}, err
		}
		if name == "latestTrade" {
			out.TradeAt = at
			continue
		}
		out.QuotePresent, out.QuoteAt = true, at
		for field, dest := range map[string]*string{"bp": &out.Bid, "ap": &out.Ask} {
			if event[field] == nil {
				continue
			}
			price, _, err := optionalNumber(event, field, true)
			if err != nil {
				return ChainQuote{}, err
			}
			*dest = price
		}
	}
	return out, nil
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
	o, okO := validOptionsNumber(bar.Open.String(), true)
	h, okH := validOptionsNumber(bar.High.String(), true)
	l, okL := validOptionsNumber(bar.Low.String(), true)
	c, okC := validOptionsNumber(bar.Close.String(), true)
	v, okV := validOptionsNumber(bar.Volume.String(), true)
	return okO && okH && okL && okC && okV && l.Sign() > 0 && v.Sign() >= 0 &&
		l.Cmp(o) <= 0 && o.Cmp(h) <= 0 && l.Cmp(c) <= 0 && c.Cmp(h) <= 0
}

type CryptoWindow struct {
	MarketRead
	Pair string
	Bars []CryptoBar
}

// ReadCryptoBars uses Alpaca's public historical crypto endpoint. There
// is no credential parameter, alternate location, latest-bar or auth retry.
func ReadCryptoBars(ctx context.Context, pair string, count int) (CryptoWindow, error) {
	reader := observationReader{client: newAlpacaReadOnlyHTTPClient(), now: time.Now}
	return reader.cryptoBars(ctx, pair, count)
}

func (r observationReader) cryptoBars(ctx context.Context, pair string, count int) (CryptoWindow, error) {
	return r.fiveMinuteBars(ctx, pair, count, true)
}

// ReadHeadlessBars accepts extra envelope metadata for one public slot.
// Legacy callers keep their exact envelope contract.
func (g CryptoShadowGuard) ReadHeadlessBars(ctx context.Context, pair string) (CryptoWindow, error) {
	if g.Now == nil || g.Check == nil {
		return CryptoWindow{}, ErrOptionsReadConfig
	}
	r := observationReader{client: g.wrap(newAlpacaReadOnlyHTTPClient()), now: g.Now}
	return r.headlessBars(ctx, pair)
}

func (r observationReader) headlessBars(ctx context.Context, pair string) (CryptoWindow, error) {
	return r.fiveMinuteBars(ctx, pair, 1, false)
}

func (r observationReader) fiveMinuteBars(ctx context.Context, pair string, count int, exactEnvelope bool) (CryptoWindow, error) {
	if ctx == nil || (pair != "BTC/USD" && pair != "ETH/USD") || count < 1 || count > 100 || r.key != "" || r.secret != "" {
		return CryptoWindow{}, ErrOptionsReadConfig
	}
	window := CryptoWindow{Pair: pair}
	started := r.now().UTC()
	end := started.Truncate(spotInterval)
	start := end.Add(-time.Duration(count) * spotInterval)
	// Both provider bounds are inclusive. Exclude the bar starting at end.
	query := url.Values{"symbols": {pair}, "timeframe": {"5Min"}, "sort": {"asc"}, "limit": {strconv.Itoa(count)},
		"start": {start.Format(time.RFC3339)}, "end": {end.Add(-time.Nanosecond).Format(time.RFC3339Nano)}}
	read, err := r.walkPages(ctx, started, cryptoBarsURL, query, exactEnvelope, func(obj map[string]any, page int) (int, error) {
		byPair, ok := obj["bars"].(map[string]any)
		if !ok || len(byPair) != 1 {
			return 0, ErrOptionsReadResponse
		}
		rows, ok := byPair[pair].([]any)
		if !ok || len(window.Bars)+len(rows) > count {
			return 0, ErrOptionsReadResponse
		}
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok || !matchesMarketIdentity(row, pair, "us") ||
				!marketEcho(row, "loc", "us") || !marketEcho(row, "timeframe", "5Min") {
				return 0, ErrOptionsReadResponse
			}
			at, err := marketTimestamp(row["t"])
			if err != nil {
				return 0, err
			}
			bar := CryptoBar{Start: at, Page: page}
			for name, dest := range map[string]*json.Number{"o": &bar.Open, "h": &bar.High, "l": &bar.Low, "c": &bar.Close, "v": &bar.Volume} {
				value, number, err := optionalNumber(row, name, true)
				if err != nil || number == nil {
					return 0, ErrOptionsReadResponse
				}
				*dest = json.Number(value)
			}
			window.Bars = append(window.Bars, bar)
		}
		return len(rows), nil
	})
	if err != nil {
		return CryptoWindow{}, err
	}
	window.MarketRead = read
	return window, nil
}

// time.Parse alone silently truncates sub-nanosecond fractions. Never
// truncate a future event onto an inclusive receipt or freshness boundary.
var marketTimePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func marketTimestamp(value any) (time.Time, error) {
	s, ok := value.(string)
	if !ok || len(s) > 35 || !marketTimePattern.MatchString(s) {
		return time.Time{}, ErrOptionsReadResponse
	}
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || at.IsZero() || at.UTC().Year() < 2000 || at.UTC().Year() > 2099 {
		return time.Time{}, ErrOptionsReadResponse
	}
	return at.UTC(), nil
}

type observationReader struct {
	client      *http.Client
	now         func() time.Time
	key, secret string
}

func (r observationReader) pages(ctx context.Context, started time.Time, endpoint string, query url.Values, collect func(map[string]any, int) (int, error)) (MarketRead, error) {
	return r.walkPages(ctx, started, endpoint, query, true, collect)
}

func (r observationReader) walkPages(ctx context.Context, started time.Time, endpoint string, query url.Values, exactEnvelope bool, collect func(map[string]any, int) (int, error)) (MarketRead, error) {
	ctx, cancel := context.WithTimeout(ctx, marketReadTimeout)
	defer cancel()
	read := MarketRead{Started: started}
	previous := read.Started
	cursors := make(map[string]bool)
	for page := 1; page <= optionsPageCap; page++ {
		body, received, err := r.page(ctx, endpoint, query)
		if err != nil {
			return MarketRead{}, err
		}
		if received.Before(previous) || received.IsZero() {
			return MarketRead{}, ErrOptionsReadResponse
		}
		read.Receipts = append(read.Receipts, received)
		previous = received
		obj, err := decodeOptionsObject(body)
		token, present := obj["next_page_token"]
		if err != nil || !present || (exactEnvelope && len(obj) != 2) {
			return MarketRead{}, ErrOptionsReadResponse
		}
		n, err := collect(obj, page)
		if err != nil {
			return MarketRead{}, err
		}
		if ctx.Err() != nil {
			return MarketRead{}, ErrOptionsReadUnavailable
		}
		if token == nil {
			read.AsOf = r.now().UTC()
			if !read.ValidTiming() {
				return MarketRead{}, ErrOptionsReadResponse
			}
			return read, nil
		}
		next, ok := token.(string)
		if !ok || !validOptionsCursorShape(next) || cursors[next] || n == 0 ||
			(r.key != "" && !validOptionsCursor(next, r.key, r.secret)) {
			return MarketRead{}, ErrOptionsReadResponse
		}
		cursors[next] = true
		query.Set("page_token", next)
	}
	return MarketRead{}, ErrOptionsReadPageLimit
}

func (r observationReader) page(ctx context.Context, endpoint string, query url.Values) ([]byte, time.Time, error) {
	if ctx.Err() != nil {
		return nil, time.Time{}, ErrOptionsReadUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, time.Time{}, ErrOptionsReadConfig
	}
	req.Header.Set("Accept", "application/json")
	if r.key != "" {
		req.Header.Set("APCA-API-KEY-ID", r.key)
		req.Header.Set("APCA-API-SECRET-KEY", r.secret)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, time.Time{}, ErrOptionsReadUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return nil, time.Time{}, ErrMarketAuthentication
		case http.StatusForbidden:
			return nil, time.Time{}, ErrMarketForbidden
		case http.StatusTooManyRequests:
			return nil, time.Time{}, ErrMarketThrottled
		default:
			return nil, time.Time{}, ErrOptionsReadUnavailable
		}
	}
	body, err := readMarketBody(resp)
	received := r.now().UTC()
	closeErr := resp.Body.Close()
	if err != nil {
		return nil, time.Time{}, err
	}
	if closeErr != nil || ctx.Err() != nil {
		return nil, time.Time{}, ErrOptionsReadUnavailable
	}
	return body, received, nil
}
