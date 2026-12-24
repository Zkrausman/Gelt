package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsWatchOp = "sync-options-watch"

type watchReceipt struct {
	Status     string                    `json:"status"`
	Feed       string                    `json:"feed"`
	Count      int                       `json:"active_watch_count"`
	Rejections []options.SpreadRejection `json:"rejections,omitempty"`
	options.SnapshotReplay
}

// All watch flags take a value. Extract only at a flag boundary, leaving
// the strict shared parser responsible for every other flag and value.
func parseWatchRequest(args []string) (optionsRequest, options.SpreadLimits, error) {
	limits := options.DefaultSpreadLimits()
	base := make([]string, 0, len(args))
	seen := false
	for len(args) > 0 {
		key, value, inline := strings.Cut(args[0], "=")
		n := 1
		if !inline {
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				return optionsRequest{}, limits, errOperator
			}
			n, value = 2, args[1]
		}
		if key == "-max-spread-pct" || key == "--max-spread-pct" {
			if seen || !optionPrice.MatchString(value) {
				return optionsRequest{}, limits, errOperator
			}
			seen = true
			var err error
			limits.Percent, err = money.Parse(value)
			if err != nil || !limits.Valid() {
				return optionsRequest{}, limits, errOperator
			}
		} else {
			base = append(base, args[:n]...)
		}
		args = args[n:]
	}
	req, err := parseOptionsRequest(base, optionsWatchOp)
	return req, limits, err
}

// The sole write is a replaceable projection of authenticated snapshots.
// Serialize the whole read/derive/publish cycle for a given output root.
func syncOptionsWatch(args []string, out io.Writer) error {
	req, limits, err := parseWatchRequest(args)
	if err != nil {
		return err
	}
	parent, name := filepath.Dir(req.watchOut), filepath.Base(req.watchOut)
	if !filepath.IsAbs(req.watchOut) || filepath.Clean(req.watchOut) != req.watchOut ||
		req.watchOut == req.observed || parent == req.dir || name == "HEAD" ||
		strings.HasPrefix(name, ".") || snapshotName.MatchString(name) {
		return errOperator
	}
	root, err := snapshotRoot(parent)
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
	records, err := loadOptionsSeries(req.dir, req.observed, 1)
	if err != nil {
		return errSnapshot
	}
	result, refusals, err := options.FilteredForwardSnapshots(records, req.root, req.spot, req.cash, req.fee, req.closeDTE, limits)
	if err != nil {
		return errSnapshot
	}
	var symbols []string
	var identity string
	if len(result.Marks) > 0 {
		symbols, err = options.WatchSymbols(result)
		if err != nil || len(symbols) > options.MaxWatchSymbols {
			return errSnapshot
		}
		// Only that same authenticated position may replace or retire a
		// nonempty watch. Changing the threshold must not drop held legs.
		entry := result
		entry.Marks = entry.Marks[:1]
		pair, err := options.WatchSymbols(entry)
		if err != nil || len(pair) != 2 {
			return errSnapshot
		}
		identity = strings.Join(pair, "\n") + "\n"
	}
	raw, err := json.Marshal(watchReceipt{Status: "NOT_QUALIFIED", Feed: "indicative",
		Count: len(symbols), Rejections: refusals, SnapshotReplay: result})
	if err != nil {
		return errSnapshot
	}
	// Empty means zero OCC lines. A single LF survives readPrivate's
	// nonempty-file guard and optionWatch ignores the blank line.
	data := []byte(strings.Join(symbols, "\n") + "\n")
	if err := publishWatch(root, dir, parent, name, identity, data); err != nil {
		return errSnapshot
	}
	_, err = out.Write(append(raw, '\n'))
	return err
}

const watchLimit = 16 << 10

// Never replace a symlink, hard link, input record or unrelated private file.
func watchDestination(root *os.Root, name, identity string) bool {
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return true
	}
	// Only replace a prior watch representation. In particular a zero-byte
	// private file is not the one-LF encoding of an empty list.
	raw, err := readPrivate(root, name, watchLimit)
	if err != nil {
		return false
	}
	if string(raw) == "\n" {
		return true
	}
	previous := ""
	count := 0
	for line := range strings.Lines(string(raw)) {
		symbol, terminated := strings.CutSuffix(line, "\n")
		if !terminated || symbol <= previous || count >= options.MaxWatchSymbols || !occSymbol.MatchString(symbol) {
			return false
		}
		if _, err := options.ParseOCC(symbol); err != nil {
			return false
		}
		count++
		previous = symbol
	}
	return count > 0 && string(raw) == identity
}

func publishWatch(root *os.Root, dir *os.File, parent, name, identity string, data []byte) error {
	if len(data) > watchLimit || !watchDestination(root, name, identity) {
		return errSnapshot
	}
	tmp := ".options-watch-" + rand.Text()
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
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errSnapshot
	}
	current, err := snapshotRoot(parent)
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = current.Close() }()
	locked, err := dir.Stat()
	if err != nil || locked.Mode() != os.ModeDir|0700 {
		return errSnapshot
	}
	now, err := current.Stat(".")
	if err != nil || !os.SameFile(locked, now) || !watchDestination(root, name, identity) || root.Rename(tmp, name) != nil {
		return errSnapshot
	}
	tmp = ""
	return dir.Sync()
}
