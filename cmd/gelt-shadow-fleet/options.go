package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gelt/internal/options"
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
	return observedInventory(root, dir, name, size, nil)
}

func observedInventory(root *os.Root, dir *os.File, name string, size int, times map[string]time.Time) (bool, error) {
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
	if err != nil && err != io.EOF || len(entries) > 256 || times != nil && len(entries) != len(times) {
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
		if times != nil {
			// Validate the exact audit schema before acquisition. The second
			// pass rehashes the same set, so it needn't recompute pair stats.
			at, found := times[n]
			if !found || name == "" && !auditableSnapshot(n, raw, at) {
				return false, errSnapshot
			}
		}
		exists = exists || n == name
	}
	// At capacity, a clocked retry can still match an existing digest.
	if !exists && (name != "" || times == nil) && (len(entries) == 256 || total+size > 128<<20) {
		return false, errSnapshot
	}
	return exists, nil
}

// The options dispatcher runs before both legacy collector parsers.
// Reserve only the explicit collection + observation flag combination.
func observedCollectionRequested(args []string) bool {
	if !requestedOptionsOp(args, "collect-options") {
		return false
	}
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-observed-at-file" || name == "--observed-at-file" {
			return true
		}
	}
	return false
}

func observedCollection(args []string, out io.Writer, tr http.RoundTripper, now func() time.Time) error {
	fs := flag.NewFlagSet("collect-options", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "out", "env-file", "watch-file", "observed-at-file"} {
		fs.Func(key, "", func(v string) error {
			if _, seen := values[key]; seen || strings.HasPrefix(v, "-") || v == "" && key != "watch-file" {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	fs.Bool("json", false, "compact JSON")
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 ||
		values["op"] != "collect-options" || values["out"] == "" || values["observed-at-file"] == "" {
		return errOperator
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return collectObservedOptions(ctx, values["out"], values["env-file"], values["watch-file"],
		values["observed-at-file"], out, tr, now().UTC(), now)
}

func collectOptions(ctx context.Context, path, envFile string, w io.Writer, transport http.RoundTripper, day time.Time) error {
	return collectWatchedOptions(ctx, path, envFile, "", w, transport, day)
}

func optionWatch(path string, day time.Time) (map[string]bool, error) {
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errSnapshot
	}
	root, err := snapshotRoot(filepath.Dir(path))
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), 16<<10)
	if err != nil || !utf8.Valid(raw) {
		return nil, errSnapshot
	}
	seen := map[string]bool{}
	watch := map[string]bool{}
	day = day.UTC().Truncate(24 * time.Hour)
	for line := range strings.Lines(string(raw)) {
		symbol := strings.TrimSpace(line)
		if symbol == "" || strings.HasPrefix(symbol, "#") || seen[symbol] {
			continue
		}
		m := occSymbol.FindStringSubmatch(symbol)
		if len(seen) >= 64 || m == nil || m[3] == "00000000" {
			return nil, errSnapshot
		}
		seen[symbol] = true
		expiry, err := time.Parse("20060102", "20"+m[2])
		if err != nil {
			return nil, errSnapshot
		}
		if expiry.After(day) && !expiry.After(day.AddDate(0, 0, 45)) {
			watch[symbol] = true
		}
	}
	return watch, nil
}

func collectWatchedOptions(ctx context.Context, path, envFile, watchFile string, w io.Writer, transport http.RoundTripper, day time.Time) error {
	return collectObservedOptions(ctx, path, envFile, watchFile, "", w, transport, day, time.Now)
}

func collectObservedOptions(ctx context.Context, path, envFile, watchFile, observed string, w io.Writer, transport http.RoundTripper, day time.Time, now func() time.Time) error {
	watch, err := optionWatch(watchFile, day)
	if err != nil {
		return errSnapshot
	}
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
	var clocks *captureClocks
	var times map[string]time.Time
	if observed != "" {
		if observed == envFile || observed == watchFile {
			return errSnapshot
		}
		clocks, err = openCaptureClocks(path, observed)
		if err != nil {
			return errSnapshot
		}
		defer clocks.close()
		times = clocks.times
	}
	if _, err = observedInventory(root, dir, "", 0, times); err != nil {
		return errSnapshot
	}
	key, secret, err := snapshotKeys(envFile, os.Getenv)
	if err != nil {
		return errSnapshot
	}
	record, err := recordOptionChains(ctx, key, secret, day, transport, watch)
	if err != nil {
		return errSnapshot
	}
	// Read the acquisition clock only after all three chains, their final
	// pages and any supplementary watch batch have arrived.
	var completed time.Time
	if clocks != nil {
		completed = now().UTC()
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
	if clocks != nil && (completed.Before(day) || !auditableSnapshot(name, data, completed)) {
		return errSnapshot
	}
	exists, err := observedInventory(current, dir, name, len(data), times)
	if err != nil || ctx.Err() != nil {
		return errSnapshot
	}
	if clocks != nil && !clocks.unchanged() {
		return errSnapshot
	}
	if clocks != nil && !exists {
		for _, at := range times {
			if !completed.After(at) {
				return errSnapshot
			}
		}
	}
	if !exists && publishSnapshot(ctx, current, dir, name, data) != nil {
		return errSnapshot
	}
	// A crash between publications leaves an unmatched digest. Neither
	// audit nor the next collection may invent a replacement instant.
	if clocks != nil && !exists && clocks.publish(ctx, name, completed) != nil {
		return errSnapshot
	}
	if _, err = w.Write(append(receipt, '\n')); err != nil {
		return errSnapshot
	}
	return nil
}

// The audit accepts stale quotes as evidence, but rejects malformed
// records, date mismatches and quotes after the acquisition clock.
func auditableSnapshot(name string, data []byte, at time.Time) bool {
	record := options.Snapshot{Name: name, Data: data, At: at}
	_, err := (options.ContractTerms{}).AuditCorpus([]options.Snapshot{record}, 2)
	return err == nil
}

type captureClocks struct {
	parent, name string
	root         *os.Root
	dir          *os.File
	prior        os.FileInfo
	times        map[string]time.Time
}

func openCaptureClocks(snapshots, path string) (*captureClocks, error) {
	parent, name := filepath.Dir(path), filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == snapshots ||
		strings.HasPrefix(path, snapshots+"/") || strings.HasPrefix(name, ".") ||
		name == "HEAD" || snapshotName.MatchString(name) ||
		strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT-") || strings.Contains(path, "/gelt-datalake/") {
		return nil, errSnapshot
	}
	root, err := etfPrivateRoot(parent)
	if err != nil {
		return nil, errSnapshot
	}
	dir, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, errSnapshot
	}
	c := &captureClocks{parent: parent, name: name, root: root, dir: dir}
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		c.close()
		return nil, errSnapshot
	}
	c.prior, err = root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		c.times = make(map[string]time.Time)
		return c, nil
	}
	if err == nil {
		c.times, err = observationTimes(root, name)
	}
	if err != nil || !auditUnchanged(root, name, c.prior) {
		c.close()
		return nil, errSnapshot
	}
	return c, nil
}

func (c *captureClocks) close() {
	_ = c.dir.Close()
	_ = c.root.Close()
}

func (c *captureClocks) unchanged() bool {
	root, err := etfPrivateRoot(c.parent)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	locked, err := c.dir.Stat()
	return err == nil && auditUnchanged(root, ".", locked) && auditUnchanged(root, c.name, c.prior)
}

func (c *captureClocks) publish(ctx context.Context, name string, at time.Time) error {
	c.times[name] = at
	var buf bytes.Buffer
	for _, file := range slices.Sorted(maps.Keys(c.times)) {
		fmt.Fprintf(&buf, "%s=%s\n", file, c.times[file].Format(time.RFC3339Nano))
	}
	update := forwardUpdate{name: c.name, data: buf.Bytes()}
	defer func() {
		if update.tmp != "" {
			_ = c.root.Remove(update.tmp)
		}
	}()
	if buf.Len() > observationLimit || ctx.Err() != nil || !c.unchanged() || update.stage(c.root) != nil || ctx.Err() != nil {
		return errSnapshot
	}
	return commitAudit(c.root, c.parent, c.dir, &update, c.prior)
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

func recordOptionChains(ctx context.Context, key, secret string, day time.Time, transport http.RoundTripper, watch map[string]bool) (chainRecord, error) {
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
	if len(watch) > 0 {
		for _, q := range record.Quotes {
			delete(watch, q.Symbol)
		}
		if len(watch) > 0 {
			extra, err := readWatchQuotes(ctx, client, key, secret, watch)
			if err != nil {
				return chainRecord{}, errSnapshot
			}
			record.Quotes = append(record.Quotes, extra...)
		}
	}
	slices.SortFunc(record.Quotes, func(a, b chainQuote) int { return strings.Compare(a.Symbol, b.Symbol) })
	return record, nil
}

// The validated watchlist fits in one page. Never follow a cursor or
// accept unsolicited symbols from the multi-contract endpoint.
func readWatchQuotes(ctx context.Context, client *http.Client, key, secret string, watch map[string]bool) ([]chainQuote, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	query := url.Values{"symbols": {strings.Join(slices.Sorted(maps.Keys(watch)), ",")}, "feed": {"indicative"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(optionOrigin, "/")+"?"+query.Encode(), nil)
	if err != nil {
		return nil, errSnapshot
	}
	req.Header.Set("APCA-API-KEY-ID", key)
	req.Header.Set("APCA-API-SECRET-KEY", secret)
	req.Header.Set("Accept", "application/json")
	data, err := optionPage(client, req)
	if err != nil {
		return nil, errSnapshot
	}
	page, err := decodeChainPage(data)
	rows, ok := page["snapshots"].(map[string]any)
	if err != nil || !ok || len(rows) > len(watch) || page["next_page_token"] != nil {
		return nil, errSnapshot
	}
	var quotes []chainQuote
	for symbol, value := range rows {
		row, ok := value.(map[string]any)
		if !watch[symbol] || !ok {
			return nil, errSnapshot
		}
		if row["latestQuote"] == nil {
			continue
		}
		quote, err := projectQuote(symbol, row["latestQuote"])
		if err != nil {
			return nil, errSnapshot
		}
		quotes = append(quotes, quote)
	}
	return quotes, nil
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

type optionFailure struct {
	class   string
	status  int
	excerpt string
	retry   bool
	after   time.Duration
}

func optionPage(client *http.Client, req *http.Request) ([]byte, error) {
	ctx := req.Context()
	for attempt := 1; attempt <= 3; attempt++ {
		data, f := optionAttempt(client, req.Clone(ctx))
		if f == nil {
			return data, nil
		}
		var jitter [1]byte
		_, _ = rand.Read(jitter[:])
		delay := max(f.after, (100*time.Millisecond<<(attempt-1))+time.Duration(jitter[0])*time.Millisecond/5)
		end, bounded := ctx.Deadline()
		exhausted := f.retry && (attempt == 3 || f.after >= time.Minute || ctx.Err() != nil || bounded && time.Until(end) <= delay)
		slog.Warn("market data request failed", "class", f.class, "status", f.status, "excerpt", f.excerpt, "attempt", attempt, "retry_exhausted", exhausted)
		if !f.retry || exhausted {
			break
		}
		select {
		case <-ctx.Done():
			slog.Warn("market data retry stopped", "class", "canceled", "status", f.status, "attempt", attempt, "retry_exhausted", true)
			return nil, errSnapshot
		case <-time.After(delay):
		}
	}
	return nil, errSnapshot
}

// Only fixed phrases may leave this boundary. Never truncate arbitrary
// provider text into logs: even its first bytes may contain a credential.
func optionExcerpt(body io.Reader) string {
	const limit = 1024
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || len(raw) > limit {
		return "[redacted]"
	}
	var obj struct{ Message string }
	if json.Unmarshal(raw, &obj) == nil {
		raw = []byte(obj.Message)
	}
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "unauthorized":
		return "unauthorized"
	case "forbidden":
		return "forbidden"
	case "invalid request":
		return "invalid request"
	case "too many requests":
		return "too many requests"
	case "rate limit exceeded":
		return "rate limit exceeded"
	case "internal server error":
		return "internal server error"
	case "bad gateway":
		return "bad gateway"
	case "service unavailable":
		return "service unavailable"
	case "gateway timeout":
		return "gateway timeout"
	default:
		return "[redacted]"
	}
}

func optionAttempt(client *http.Client, req *http.Request) ([]byte, *optionFailure) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, optionNetworkFailure(err, 0)
	}
	defer func() { _ = resp.Body.Close() }()
	code := resp.StatusCode
	if code != http.StatusOK {
		f := &optionFailure{class: "http", status: code, excerpt: optionExcerpt(resp.Body)}
		switch {
		case code == 401:
			f.class = "authentication"
		case code == 403:
			f.class = "forbidden"
		case code == 429:
			f.class = "rate_limit"
		case code == 408:
			f.class = "timeout"
		case code >= 500 && code < 600:
			f.class = "server"
		}
		f.retry = code == 429 || code == 408 || code >= 500 && code < 600
		if f.retry {
			value := strings.TrimSpace(resp.Header.Get("Retry-After"))
			if at, err := http.ParseTime(value); err == nil {
				f.after = max(0, time.Until(at))
			} else if value != "" && strings.Trim(value, "0123456789") == "" {
				seconds, err := strconv.ParseUint(value, 10, 32)
				if err != nil || seconds >= 60 {
					f.after = time.Minute
				} else {
					f.after = time.Duration(seconds) * time.Second
				}
			}
		}
		return nil, f
	}
	invalid := &optionFailure{class: "invalid_response", status: code, excerpt: "[redacted]"}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(resp.Header.Values("Content-Type")) != 1 || resp.Header.Get("Content-Encoding") != "" {
		return nil, invalid
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, optionNetworkFailure(err, code)
	}
	if len(data) > limit {
		return nil, invalid
	}
	return data, nil
}

func optionNetworkFailure(err error, status int) *optionFailure {
	f := &optionFailure{class: "transport", status: status, excerpt: "[unavailable]"}
	var failure net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &failure) && failure.Timeout() {
		f.class = "timeout"
		f.retry = true
	}
	return f
}

// Viability requires both sidecars. Never enter the replay reader's
// legacy midnight fallback or infer coverage from OCC syntax.
func readViabilityCorpus(dir, clocks, termsPath string, cfg options.ViabilityConfig) (options.ViabilityReport, error) {
	if clocks == "" || termsPath == "" {
		return options.ViabilityReport{}, errSnapshot
	}
	terms, err := (optionsRequest{termsFile: termsPath}).contractTerms()
	if err != nil {
		return options.ViabilityReport{}, errSnapshot
	}
	records, err := readSortedOptionsSeries(dir, clocks, 1)
	if err != nil {
		return options.ViabilityReport{}, errSnapshot
	}
	return options.EvaluateSmallAccountViability(terms, records, cfg)
}
