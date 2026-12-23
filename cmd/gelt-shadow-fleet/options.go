package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

var errSnapshot = errors.New("options snapshot refused or unavailable")
var snapshotName = regexp.MustCompile(`^[0-9a-f]{64}\.json$`)

const snapshotLimit = 8 << 20

func snapshotRoot(path string) (*os.Root, error) {
	root, err := tapeRoot(path + "/snapshot.json")
	if err != nil {
		return nil, errSnapshot
	}
	// A bare repository has no .git marker.
	for p := path; p != "/"; p = filepath.Dir(p) {
		if _, err := os.Lstat(filepath.Join(p, "HEAD")); !errors.Is(err, os.ErrNotExist) {
			_ = root.Close()
			return nil, errSnapshot
		}
	}
	return root, nil
}

func readPrivate(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil || info.Mode() != 0600 || info.Size() <= 0 || info.Size() > limit || info.Sys().(*syscall.Stat_t).Nlink != 1 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil, errSnapshot
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errSnapshot
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errSnapshot
	}
	return data, nil
}

func snapshotKeys(path string, getenv func(string) string) (string, string, error) {
	const id, authName = "APCA_API_KEY_ID", "APCA_API_SECRET_KEY"
	if path == "" {
		return getenv(id), getenv(authName), nil
	}
	if filepath.Clean(path) != path {
		return "", "", errSnapshot
	}
	root, err := snapshotRoot(filepath.Dir(path))
	if err != nil {
		return "", "", errSnapshot
	}
	defer func() { _ = root.Close() }()
	data, err := readPrivate(root, filepath.Base(path), 16384)
	if err != nil {
		return "", "", errSnapshot
	}
	values := map[string]string{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || (k != id && k != authName) || values[k] != "" || v == "" {
			return "", "", errSnapshot
		}
		values[k] = v
	}
	return values[id], values[authName], nil
}

// Verify the entire bounded inventory before fetching and before committing.
func snapshotInventory(root *os.Root, dir *os.File, name string, size int) (bool, error) {
	info, err := root.Stat(".")
	if err != nil || info.Mode() != os.ModeDir|0700 {
		return false, errSnapshot
	}
	locked, err := dir.Stat()
	if err != nil || !os.SameFile(info, locked) {
		return false, errSnapshot
	}
	scan, err := root.Open(".")
	if err != nil {
		return false, errSnapshot
	}
	defer func() { _ = scan.Close() }()
	entries, err := scan.ReadDir(257)
	if err != nil && err != io.EOF || len(entries) > 256 {
		return false, errSnapshot
	}
	exists := false
	total := 0
	for _, entry := range entries {
		n := entry.Name()
		if !snapshotName.MatchString(n) {
			return false, errSnapshot
		}
		raw, err := readPrivate(root, n, snapshotLimit)
		total += len(raw)
		if err != nil || total > 128<<20 || !json.Valid(raw) || fmt.Sprintf("%x.json", sha256.Sum256(raw)) != n {
			return false, errSnapshot
		}
		exists = exists || n == name
	}
	if !exists && (len(entries) == 256 || total+size > 128<<20) {
		return false, errSnapshot
	}
	return exists, nil
}

func collectOptions(ctx context.Context, path, envFile string, w io.Writer, transport http.RoundTripper, day time.Time) error {
	root, err := snapshotRoot(path)
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = dir.Close() }()
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errSnapshot
	}
	if _, err = snapshotInventory(root, dir, "", 0); err != nil {
		return errSnapshot
	}
	key, secret, err := snapshotKeys(envFile, os.Getenv)
	if err != nil {
		return errSnapshot
	}
	record, err := recordOptionChains(ctx, key, secret, day, transport)
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(record)
	if err != nil || len(data) > snapshotLimit {
		return errSnapshot
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	receipt, _ := json.Marshal(struct {
		Digest string `json:"sha256"`
		Count  int    `json:"quotes"`
	}{digest, len(record.Quotes)})
	for _, value := range []string{key, secret} {
		if bytes.Contains(data, []byte(value)) || bytes.Contains(receipt, []byte(value)) {
			return errSnapshot
		}
	}
	current, err := snapshotRoot(path)
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = current.Close() }()
	name := digest + ".json"
	exists, err := snapshotInventory(current, dir, name, len(data))
	if err != nil || ctx.Err() != nil {
		return errSnapshot
	}
	if !exists && publishSnapshot(ctx, current, dir, name, data) != nil {
		return errSnapshot
	}
	if _, err = w.Write(append(receipt, '\n')); err != nil {
		return errSnapshot
	}
	return nil
}

func publishSnapshot(ctx context.Context, root *os.Root, dir *os.File, name string, data []byte) error {
	tmp := ".snapshot-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errSnapshot
	}
	defer func() {
		if tmp != "" {
			_ = root.Remove(tmp)
		}
	}()
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil || ctx.Err() != nil {
		return errSnapshot
	}
	// Link publishes a complete inode without replacing an existing destination.
	if root.Link(tmp, name) != nil || root.Remove(tmp) != nil {
		return errSnapshot
	}
	tmp = ""
	return dir.Sync()
}

const optionOrigin = "https://data.alpaca.markets/v1beta1/options/snapshots/"

var (
	occSymbol            = regexp.MustCompile(`^(SPY|QQQ|IBIT)([0-9]{6})[CP]([0-9]{8})$`)
	optionPrice          = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,16})?$`)
	printableOptionValue = regexp.MustCompile(`^[!-~]+$`)
)

type chainRecord struct {
	Date   string       `json:"utc_date"`
	Feed   string       `json:"feed"`
	Quotes []chainQuote `json:"quotes"`
}

type chainQuote struct {
	Symbol    string `json:"symbol"`
	Bid       string `json:"bid"`
	Ask       string `json:"ask"`
	Timestamp string `json:"timestamp"`
}

func recordOptionChains(ctx context.Context, key, secret string, day time.Time, transport http.RoundTripper) (chainRecord, error) {
	if len(key) > 256 || len(secret) > 256 || !printableOptionValue.MatchString(key) || !printableOptionValue.MatchString(secret) {
		return chainRecord{}, errSnapshot
	}
	if transport == nil {
		transport = &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	day = day.UTC()
	record := chainRecord{Date: day.Format(time.DateOnly), Feed: "indicative"}
	for _, root := range []string{"SPY", "QQQ", "IBIT"} {
		quotes, err := readChain(ctx, client, key, secret, root, day)
		if err != nil || len(quotes) == 0 {
			return chainRecord{}, errSnapshot
		}
		record.Quotes = append(record.Quotes, quotes...)
	}
	slices.SortFunc(record.Quotes, func(a, b chainQuote) int { return strings.Compare(a.Symbol, b.Symbol) })
	return record, nil
}

func readChain(ctx context.Context, client *http.Client, key, secret, root string, day time.Time) ([]chainQuote, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	first, last := day.AddDate(0, 0, 14).Format(time.DateOnly), day.AddDate(0, 0, 45).Format(time.DateOnly)
	query := url.Values{"root_symbol": {root}, "expiration_date_gte": {first}, "expiration_date_lte": {last}, "feed": {"indicative"}, "limit": {"100"}}
	cursors, symbols := map[string]bool{}, map[string]bool{}
	var quotes []chainQuote
	for range 50 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, optionOrigin+root+"?"+query.Encode(), nil)
		if err != nil {
			return nil, errSnapshot
		}
		req.Header.Set("APCA-API-KEY-ID", key)
		req.Header.Set("APCA-API-SECRET-KEY", secret)
		req.Header.Set("Accept", "application/json")
		raw, err := optionPage(client, req)
		if err != nil {
			return nil, errSnapshot
		}
		page, err := decodeChainPage(raw)
		rows, ok := page["snapshots"].(map[string]any)
		token, present := page["next_page_token"]
		if err != nil || !ok || len(rows) > 100 || !present {
			return nil, errSnapshot
		}
		for symbol, value := range rows {
			m := occSymbol.FindStringSubmatch(symbol)
			row, ok := value.(map[string]any)
			if !ok || m == nil || m[1] != root || m[3] == "00000000" || symbols[symbol] {
				return nil, errSnapshot
			}
			symbols[symbol] = true
			expiry, err := time.Parse("20060102", "20"+m[2])
			if err != nil {
				return nil, errSnapshot
			}
			if date := expiry.Format(time.DateOnly); date < first || date > last || row["latestQuote"] == nil {
				continue
			}
			quote, err := projectQuote(symbol, row["latestQuote"])
			if err != nil {
				return nil, errSnapshot
			}
			quotes = append(quotes, quote)
		}
		if token == nil {
			return quotes, nil
		}
		next, ok := token.(string)
		if !ok || len(rows) == 0 || len(next) > 512 || !printableOptionValue.MatchString(next) || cursors[next] || strings.Contains(next, key) || strings.Contains(next, secret) {
			return nil, errSnapshot
		}
		cursors[next] = true
		query.Set("page_token", next)
	}
	return nil, errSnapshot
}

func projectQuote(symbol string, raw any) (chainQuote, error) {
	q, _ := raw.(map[string]any)
	bid, _ := q["bp"].(json.Number)
	ask, _ := q["ap"].(json.Number)
	stamp, _ := q["t"].(string)
	ts, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || len(stamp) > 40 || !optionPrice.MatchString(bid.String()) || !optionPrice.MatchString(ask.String()) {
		return chainQuote{}, errSnapshot
	}
	b, _ := new(big.Rat).SetString(bid.String())
	a, _ := new(big.Rat).SetString(ask.String())
	if b.Cmp(a) > 0 {
		return chainQuote{}, errSnapshot
	}
	return chainQuote{symbol, bid.String(), ask.String(), ts.UTC().Format(time.RFC3339Nano)}, nil
}

// Reject duplicate names (including escaped aliases), trailing documents
// and deep nesting before trusting an expiry, price or pagination cursor.
func decodeChainPage(raw []byte) (map[string]any, error) {
	if !utf8.Valid(raw) {
		return nil, errSnapshot
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var read func(int) (any, error)
	read = func(depth int) (any, error) {
		if depth > 24 {
			return nil, errSnapshot
		}
		tok, err := dec.Token()
		if err != nil {
			return nil, errSnapshot
		}
		switch tok {
		case json.Delim('{'):
			obj := map[string]any{}
			for dec.More() {
				k, err := dec.Token()
				name, ok := k.(string)
				if _, exists := obj[name]; err != nil || !ok || exists {
					return nil, errSnapshot
				}
				v, err := read(depth + 1)
				if err != nil {
					return nil, err
				}
				obj[name] = v
			}
			_, err = dec.Token()
			return obj, err
		case json.Delim('['):
			// Arrays never carry fields in the quote projection.
			for dec.More() {
				if _, err := read(depth + 1); err != nil {
					return nil, err
				}
			}
			_, err = dec.Token()
			return json.Delim('['), err
		default:
			return tok, nil
		}
	}
	value, err := read(0)
	obj, ok := value.(map[string]any)
	if _, end := dec.Token(); err != nil || !ok || end != io.EOF {
		return nil, errSnapshot
	}
	return obj, nil
}

func optionPage(client *http.Client, req *http.Request) ([]byte, error) {
	ctx := req.Context()
	for attempt := 0; attempt < 3; attempt++ {
		data, after, err := optionAttempt(client, req.Clone(ctx))
		if err == nil {
			return data, nil
		}
		if attempt == 2 || after < 0 || ctx.Err() != nil {
			break
		}
		var jitter [1]byte
		_, _ = rand.Read(jitter[:])
		delay := max(after, (100*time.Millisecond<<attempt)+time.Duration(jitter[0])*time.Millisecond/5)
		if end, ok := ctx.Deadline(); ok && time.Until(end) <= delay {
			break
		}
		select {
		case <-ctx.Done():
			return nil, errSnapshot
		case <-time.After(delay):
		}
	}
	return nil, errSnapshot
}

// A negative delay is terminal. Never include request or response contents
// in errors, including transport failures and provider diagnostics.
func optionAttempt(client *http.Client, req *http.Request) ([]byte, time.Duration, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, optionTimeout(err), errSnapshot
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 429 || resp.StatusCode == 408 || resp.StatusCode >= 500 && resp.StatusCode < 600 {
		value := strings.TrimSpace(resp.Header.Get("Retry-After"))
		if at, err := http.ParseTime(value); err == nil {
			return nil, max(0, time.Until(at)), errSnapshot
		}
		if value != "" && strings.Trim(value, "0123456789") == "" {
			seconds, err := strconv.ParseUint(value, 10, 32)
			if err != nil || seconds >= 60 {
				return nil, -1, errSnapshot
			}
			return nil, time.Duration(seconds) * time.Second, errSnapshot
		}
		return nil, 0, errSnapshot
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || err != nil || media != "application/json" || len(resp.Header.Values("Content-Type")) != 1 || resp.Header.Get("Content-Encoding") != "" {
		return nil, -1, errSnapshot
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, optionTimeout(err), errSnapshot
	}
	if len(data) > limit {
		return nil, -1, errSnapshot
	}
	return data, 0, nil
}

func optionTimeout(err error) time.Duration {
	var failure net.Error
	if errors.As(err, &failure) && failure.Timeout() {
		return 0
	}
	return -1
}
