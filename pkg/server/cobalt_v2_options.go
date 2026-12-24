package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

// Only the collector's UTC date is evidence for this clock. There is no
// capture instant in its wire format and no implication of replayability.
type optionsView struct {
	Status      string   `json:"status"`
	Date        string   `json:"utc_date,omitempty"`
	Roots       []string `json:"roots,omitempty"`
	Quotes      int      `json:"quote_count,omitempty"`
	Captures    int      `json:"snapshot_count,omitempty"`
	Feed        string   `json:"feed"`
	Disclaimer  string   `json:"disclaimer"`
	Tier3Locked bool     `json:"tier3_locked"`
	Route       string   `json:"route"`
	Unlock      string   `json:"options_live_unlock_usd"`
}

const (
	optionsFileLimit  = 8 << 20
	optionsTotalLimit = 128 << 20
	optionsFileCount  = 256
	optionsQuoteLimit = 3*50*100 + 64
)

var (
	clockName  = regexp.MustCompile(`^[a-f0-9]{64}\.json$`)
	clockPrice = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,16})?$`)
)

// Keep only verified, bounded projections. Recheck the directory, inventory,
// owner, permissions and file identities on every refresh, including SSE.
type optionsClock struct {
	path  string
	mu    sync.RWMutex
	cache map[string]clockCapture
}

type clockCapture struct {
	info  os.FileInfo
	date  string
	roots map[string]bool
	count int
}

func clockPrivate(info os.FileInfo, mode os.FileMode) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode() == mode && int(st.Uid) == os.Geteuid() && (info.IsDir() || st.Nlink == 1)
}

// Linux ctime is used only to invalidate a verified cache entry, never to
// rank snapshots or determine whether a capture is current.
func clockUnchanged(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() &&
		a.Sys().(*syscall.Stat_t).Ctim == b.Sys().(*syscall.Stat_t).Ctim
}

func (c *optionsClock) summary(now time.Time) optionsView {
	missing := optionsView{
		Status: "unavailable", Feed: "indicative", Disclaimer: "Indicative ≠ OPRA",
		Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Unlock: "$2,500.00",
	}
	if c.path == "" || filepath.Clean(c.path) != c.path {
		return missing
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	root := exportJournal(c.path).open()
	if root == nil {
		return missing
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return missing
	}
	defer func() { _ = dir.Close() }()
	parent, err := dir.Stat()
	if err != nil || !clockPrivate(parent, os.ModeDir|0700) {
		return missing
	}
	names, err := dir.Readdirnames(optionsFileCount + 1)
	if err != nil || len(names) == 0 || len(names) > optionsFileCount {
		return missing
	}
	// Preflight the entire inventory before opening any file.
	files := make(map[string]os.FileInfo, len(names))
	var total int64
	for _, name := range names {
		if !clockName.MatchString(name) {
			return missing
		}
		info, err := root.Lstat(name)
		if err != nil || !clockPrivate(info, 0600) || info.Size() <= 0 || info.Size() > optionsFileLimit {
			return missing
		}
		total += info.Size()
		if total > optionsTotalLimit {
			return missing
		}
		files[name] = info
	}
	today := now.UTC().Format(time.DateOnly)
	verified := make(map[string]clockCapture, len(files))
	view := missing
	for name, info := range files {
		record, ok := c.cache[name]
		if !ok || !clockUnchanged(record.info, info) {
			record, ok = readClockCapture(root, name, info)
		}
		if !ok || record.date > today {
			return missing
		}
		verified[name] = record
		if record.date > view.Date {
			view.Date = record.date
		}
	}
	after, err := dir.Stat()
	if err != nil || !clockPrivate(after, os.ModeDir|0700) || !clockUnchanged(parent, after) {
		return missing
	}
	c.cache = verified
	// A date can have several captures. Report the total rows for the
	// latest date and the union of their roots without choosing an instant.
	roots := map[string]bool{}
	for _, record := range verified {
		if record.date == view.Date {
			view.Captures++
			view.Quotes += record.count
			for root := range record.roots {
				roots[root] = true
			}
		}
	}
	for _, symbol := range []string{"SPY", "QQQ", "IBIT"} {
		if roots[symbol] {
			view.Roots = append(view.Roots, symbol)
		}
	}
	view.Status = "stale"
	if view.Date == today {
		view.Status = "current"
	}
	return view
}

func readClockCapture(root *os.Root, name string, expected os.FileInfo) (clockCapture, bool) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return clockCapture{}, false
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !clockPrivate(opened, 0600) || !clockUnchanged(expected, opened) {
		return clockCapture{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(f, expected.Size()+1))
	if err != nil || int64(len(raw)) != expected.Size() {
		return clockCapture{}, false
	}
	after, err := f.Stat()
	if err != nil || !clockPrivate(after, 0600) || !clockUnchanged(expected, after) ||
		fmt.Sprintf("%x.json", sha256.Sum256(raw)) != name {
		return clockCapture{}, false
	}
	record, ok := decodeClockCapture(raw)
	record.info = expected
	return record, ok
}

type clockQuote struct {
	Symbol    string `json:"symbol"`
	Bid       string `json:"bid"`
	Ask       string `json:"ask"`
	Timestamp string `json:"timestamp"`
}

type clockQuotes []clockQuote

// Limit the decoded slice even when the input contains tiny empty objects.
func (rows *clockQuotes) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
		return errors.New("invalid quote array")
	}
	for d.More() {
		var q clockQuote
		if len(*rows) >= optionsQuoteLimit || d.Decode(&q) != nil {
			return errors.New("invalid quote row")
		}
		*rows = append(*rows, q)
	}
	_, err := d.Token()
	return err
}

func decodeClockCapture(raw []byte) (clockCapture, bool) {
	var doc struct {
		Date   string      `json:"utc_date"`
		Feed   string      `json:"feed"`
		Quotes clockQuotes `json:"quotes"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Feed != "indicative" || len(doc.Quotes) == 0 {
		return clockCapture{}, false
	}
	// collect-options writes json.Marshal bytes. Reject extra fields, case
	// aliases, duplicate keys and trailing data even with a matching name.
	canonical, err := json.Marshal(doc)
	if err != nil || !bytes.Equal(raw, canonical) {
		return clockCapture{}, false
	}
	day, err := time.Parse(time.DateOnly, doc.Date)
	if err != nil {
		return clockCapture{}, false
	}
	result := clockCapture{date: doc.Date, count: len(doc.Quotes), roots: map[string]bool{}}
	for i, q := range doc.Quotes {
		contract, err := options.ParseOCC(q.Symbol)
		if err != nil || strings.Contains(q.Symbol, " ") || i > 0 && q.Symbol <= doc.Quotes[i-1].Symbol ||
			(contract.Root != "SPY" && contract.Root != "QQQ" && contract.Root != "IBIT") ||
			!contract.Expiry.After(day) || contract.Expiry.After(day.AddDate(0, 0, 45)) {
			return clockCapture{}, false
		}
		at, err := time.Parse(time.RFC3339Nano, q.Timestamp)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != q.Timestamp || !at.Before(day.AddDate(0, 0, 1)) ||
			!clockPrice.MatchString(q.Bid) || !clockPrice.MatchString(q.Ask) {
			return clockCapture{}, false
		}
		bid, be := money.Parse(q.Bid)
		ask, ae := money.Parse(q.Ask)
		if be != nil || ae != nil || bid.Cmp(ask) > 0 {
			return clockCapture{}, false
		}
		result.roots[contract.Root] = true
	}
	return result, true
}
