package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

const etfOrigin = "https://data.alpaca.markets/v2/stocks/bars"

type etfSnapshot struct {
	Source     string           `json:"source"`
	Feed       string           `json:"feed"`
	Adjustment string           `json:"adjustment"`
	Timeframe  string           `json:"timeframe"`
	Tape       etfshadow.Tape   `json:"tape"`
	Books      []etfshadow.Book `json:"books"`
}

func collectETF(ctx context.Context, path, envFile string, out io.Writer, transport http.RoundTripper, now time.Time) error {
	dates, err := etfshadow.Sessions(now)
	if err != nil {
		return errCollection
	}
	root, err := snapshotRoot(path)
	if err != nil {
		return errCollection
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return errCollection
	}
	defer func() { _ = dir.Close() }()
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errCollection
	}
	if _, err = snapshotInventory(root, dir, "", 0); err != nil {
		return errCollection
	}

	key, secret, err := snapshotKeys(envFile, os.Getenv)
	if err != nil || len(key) > 256 || len(secret) > 256 || !printableOptionValue.MatchString(key) || !printableOptionValue.MatchString(secret) {
		return errCollection
	}
	bars, err := fetchETF(ctx, transport, key, secret, dates)
	if err != nil {
		return errCollection
	}
	tape := etfshadow.Tape{Calendar: etfshadow.Calendar, AsOf: now.UTC(), Tier3Locked: true, Route: etfshadow.Route, Bars: bars}
	books, err := etfshadow.Simulate(tape, now)
	if err != nil {
		return errCollection
	}
	data, err := json.Marshal(etfSnapshot{etfOrigin, "iex", "all", "1Day", tape, books})
	if err != nil || len(data) > snapshotLimit {
		return errCollection
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	receipt, err := json.Marshal(struct {
		Digest   string `json:"sha256"`
		Sessions int    `json:"sessions"`
	}{digest, len(dates)})
	if err != nil {
		return errCollection
	}
	for _, value := range []string{key, secret} {
		if bytes.Contains(data, []byte(value)) || bytes.Contains(receipt, []byte(value)) {
			return errCollection
		}
	}
	current, err := snapshotRoot(path)
	if err != nil {
		return errCollection
	}
	defer func() { _ = current.Close() }()
	name := digest + ".json"
	exists, err := snapshotInventory(current, dir, name, len(data))
	if err != nil || ctx.Err() != nil {
		return errCollection
	}
	if !exists && publishSnapshot(ctx, current, dir, name, data) != nil {
		return errCollection
	}
	_, err = out.Write(append(receipt, '\n'))
	if err != nil {
		return errCollection
	}
	return nil
}

func fetchETF(ctx context.Context, transport http.RoundTripper, key, secret string, dates []time.Time) (map[string][]etfshadow.Bar, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if transport == nil {
		transport = &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	q := url.Values{"symbols": {strings.Join(etfshadow.Symbols(), ",")}, "feed": {"iex"}, "adjustment": {"all"}, "timeframe": {"1Day"}, "sort": {"asc"}, "limit": {"10000"},
		"start": {dates[0].Format(time.RFC3339)}, "end": {dates[len(dates)-1].Format(time.RFC3339)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, etfOrigin+"?"+q.Encode(), nil)
	if err != nil {
		return nil, errCollection
	}
	req.Header.Set("APCA-API-KEY-ID", key)
	req.Header.Set("APCA-API-SECRET-KEY", secret)
	raw, err := optionPage(client, req)
	if err != nil {
		return nil, errCollection
	}
	return decodeETF(raw, dates)
}

// The entire supported horizon fits below the single page limit. Reject
// truncation, duplicate keys (including nested fields), and numeric coercion.
func decodeETF(raw []byte, dates []time.Time) (map[string][]etfshadow.Bar, error) {
	page, err := decodeChainPage(raw)
	if err != nil || page["next_page_token"] != nil {
		return nil, errCollection
	}
	var body map[string]map[string][]map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil || len(body["bars"]) != len(etfshadow.Symbols()) {
		return nil, errCollection
	}
	bars := map[string][]etfshadow.Bar{}
	for _, s := range etfshadow.Symbols() {
		rows := body["bars"][s]
		if len(rows) != len(dates) {
			return nil, errCollection
		}
		for i, row := range rows {
			var stamp string
			if json.Unmarshal(row["t"], &stamp) != nil || stamp != dates[i].Format(time.RFC3339) {
				return nil, errCollection
			}
			o, c := string(row["o"]), string(row["c"])
			if !optionPrice.MatchString(o) || !optionPrice.MatchString(c) {
				return nil, errCollection
			}
			open, e1 := money.Parse(o)
			closePrice, e2 := money.Parse(c)
			if e1 != nil || e2 != nil || open.Sign() <= 0 || closePrice.Sign() <= 0 {
				return nil, errCollection
			}
			bars[s] = append(bars[s], etfshadow.Bar{At: dates[i], Open: open, Close: closePrice})
		}
	}
	return bars, nil
}
