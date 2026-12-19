package broker

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"gelt/internal/brk150"
)

// BTCDaily is one complete native UTC window, never a resampled series.
// End is exclusive. AsOf is the validation time, not exchange finality.
type BTCDaily struct {
	MarketRead
	End    time.Time
	Closes []string
}

func (g CryptoShadowGuard) ReadBTCDaily(ctx context.Context, end time.Time, count int) (BTCDaily, error) {
	if g.Now == nil || g.Check == nil {
		return BTCDaily{}, ErrOptionsReadConfig
	}
	r := observationReader{client: g.wrap(newAlpacaReadOnlyHTTPClient()), now: g.Now}
	return r.btcDaily(ctx, end, count)
}

func (r observationReader) btcDaily(ctx context.Context, end time.Time, count int) (BTCDaily, error) {
	const day = 24 * time.Hour
	const symbol = "BTC/USD"
	started := r.now().UTC()
	if ctx == nil || r.key != "" || r.secret != "" || (count != 1 && count != brk150.Count) || end.IsZero() || !end.Equal(end.Truncate(day)) || end.After(started) {
		return BTCDaily{}, ErrOptionsReadConfig
	}
	next := end.Add(-time.Duration(count) * day)
	q := url.Values{"symbols": {symbol}, "timeframe": {"1Day"}, "sort": {"asc"}, "limit": {strconv.Itoa(count)}, "start": {next.UTC().Format(time.RFC3339)}, "end": {end.UTC().Add(-time.Nanosecond).Format(time.RFC3339Nano)}}
	out := BTCDaily{End: end}
	read, err := r.walkPages(ctx, started, cryptoBarsURL, q, false, func(obj map[string]any, _ int) (int, error) {
		bars, _ := obj["bars"].(map[string]any)
		rows, _ := bars[symbol].([]any)
		if len(rows) == 0 || len(rows)+len(out.Closes) > count {
			return 0, ErrOptionsReadResponse
		}
		for _, item := range rows {
			row, _ := item.(map[string]any)
			at, e := marketTimestamp(row["t"])
			raw, n, priceErr := optionalNumber(row, "c", true)
			if e != nil || !at.Equal(next) || priceErr != nil || n == nil || n.Sign() <= 0 || !matchesMarketIdentity(row, symbol, "us") || !marketEcho(row, "loc", "us") || !marketEcho(row, "timeframe", "1Day") {
				return 0, ErrOptionsReadResponse
			}
			out.Closes = append(out.Closes, raw)
			next = next.Add(day)
		}
		return len(rows), nil
	})
	if err != nil || !next.Equal(end) {
		return BTCDaily{}, ErrOptionsReadResponse
	}
	out.MarketRead = read
	return out, nil
}
