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
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"

	"golang.org/x/sys/unix"
)

const (
	forwardName   = "etf.forward.json"
	forwardSchema = "gelt.etf.forward.v1"
	forwardLimit  = 512 << 10
)

type etfForward struct {
	Schema      string       `json:"schema"`
	TapeSHA     string       `json:"tape_sha256"`
	Calendar    string       `json:"calendar"`
	AsOf        time.Time    `json:"as_of"`
	Tier3Locked bool         `json:"tier3_locked"`
	Route       string       `json:"route"`
	Books       []etfSummary `json:"books"`
}

type etfSummary struct {
	Sleeve    money.Decimal       `json:"sleeve"`
	BPS       int64               `json:"bps"`
	Held      string              `json:"held"`
	Target    string              `json:"target"`
	Latest    *etfshadow.Decision `json:"latest_decision"`
	Equity    money.Decimal       `json:"equity"`
	SPYEquity money.Decimal       `json:"spy_equity"`
}

// Accept a standalone Tape or the collector envelope. Validate exact field
// names before decoding structs (encoding/json also matches case aliases).
func forwardTape(raw []byte) (etfshadow.Tape, error) {
	var tape etfshadow.Tape
	fields, err := decodeChainPage(raw)
	if err != nil {
		return tape, errCollection
	}
	if _, wrapped := fields["tape"]; wrapped {
		if len(fields) != 6 || fields["source"] != etfOrigin || fields["feed"] != "iex" ||
			fields["adjustment"] != "all" || fields["timeframe"] != "1Day" || fields["books"] != json.Delim('[') {
			return tape, errCollection
		}
		var snapshot struct {
			Tape json.RawMessage `json:"tape"`
		}
		if json.Unmarshal(raw, &snapshot) != nil {
			return tape, errCollection
		}
		raw = snapshot.Tape
		fields, _ = fields["tape"].(map[string]any)
	}
	if len(fields) != 5 || fields["calendar"] != etfshadow.Calendar || fields["tier3_locked"] != true ||
		fields["route"] != etfshadow.Route || fields["as_of"] == nil || fields["bars"] == nil {
		return tape, errCollection
	}
	var wire struct {
		AsOf time.Time                               `json:"as_of"`
		Bars map[string][]map[string]json.RawMessage `json:"bars"`
	}
	if json.Unmarshal(raw, &wire) != nil || len(wire.Bars) != len(etfshadow.Symbols()) {
		return tape, errCollection
	}
	for _, symbol := range etfshadow.Symbols() {
		rows := wire.Bars[symbol]
		if len(rows) < 120 || len(rows) > 3*366 {
			return tape, errCollection
		}
		for _, row := range rows {
			if len(row) != 3 || row["t"] == nil || !optionPrice.Match(row["o"]) || !optionPrice.Match(row["c"]) {
				return tape, errCollection
			}
		}
	}
	if json.Unmarshal(raw, &tape) != nil {
		return etfshadow.Tape{}, errCollection
	}
	return tape, nil
}

func forwardData(raw []byte, now time.Time) ([]byte, error) {
	tape, err := forwardTape(raw)
	if err != nil {
		return nil, errCollection
	}
	books, err := etfshadow.Simulate(tape, now)
	if err != nil || len(books) != 6 {
		return nil, errCollection
	}
	ledger := etfForward{
		Schema: forwardSchema, TapeSHA: fmt.Sprintf("%x", sha256.Sum256(raw)),
		Calendar: tape.Calendar, AsOf: tape.AsOf.UTC(),
		Tier3Locked: tape.Tier3Locked, Route: tape.Route,
	}
	for _, b := range books {
		s := etfSummary{Sleeve: b.Sleeve, BPS: b.BPS, Equity: b.Equity, SPYEquity: b.SPYEquity}
		if n := len(b.Decisions); n != 0 {
			s.Latest = &b.Decisions[n-1]
			s.Held, s.Target = s.Latest.Held, s.Latest.Target
		}
		ledger.Books = append(ledger.Books, s)
	}
	data, err := json.Marshal(ledger)
	if err != nil || len(data) > forwardLimit {
		return nil, errCollection
	}
	return data, nil
}

func etfPrivateRoot(dir string) (*os.Root, error) {
	root, err := snapshotRoot(dir)
	if err != nil {
		return nil, errCollection
	}
	info, err := root.Stat(".")
	if err != nil || info.Mode() != os.ModeDir|0700 {
		_ = root.Close()
		return nil, errCollection
	}
	return root, nil
}

func simulateETF(ctx context.Context, path, out string, w io.Writer, now time.Time) error {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") ||
		!filepath.IsAbs(out) || filepath.Clean(out) != out {
		return errCollection
	}
	if filepath.Base(out) == forwardName {
		out = filepath.Dir(out)
	}
	if path == filepath.Join(out, forwardName) {
		return errCollection
	}
	input, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return errCollection
	}
	defer func() { _ = input.Close() }()
	raw, err := readPrivate(input, name, snapshotLimit)
	if err != nil || snapshotName.MatchString(name) && name != fmt.Sprintf("%x.json", sha256.Sum256(raw)) {
		return errCollection
	}
	data, err := forwardData(raw, now)
	if err != nil {
		return errCollection
	}
	if err := writeForward(ctx, out, data); err != nil {
		return errCollection
	}
	_, err = fmt.Fprintf(w, "{\"sha256\":\"%x\"}\n", sha256.Sum256(data))
	return err
}

func readForward(root *os.Root) ([]byte, error) {
	if _, err := root.Lstat(forwardName); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	data, err := readPrivate(root, forwardName, forwardLimit)
	var old etfForward
	if err != nil || json.Unmarshal(data, &old) != nil || old.Schema != forwardSchema ||
		!old.Tier3Locked || old.Route != etfshadow.Route || len(old.Books) != 6 {
		return nil, errCollection
	}
	canonical, err := json.Marshal(old)
	if err != nil || !bytes.Equal(canonical, data) {
		return nil, errCollection
	}
	return data, nil
}

func writeForward(ctx context.Context, path string, data []byte) error {
	root, err := etfPrivateRoot(path)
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
	locked, err := dir.Stat()
	if err != nil {
		return errCollection
	}
	prior, err := readForward(root)
	if err != nil || ctx.Err() != nil {
		return errCollection
	}
	if bytes.Equal(prior, data) {
		return nil
	}
	tmp := ".etf-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errCollection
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
		return errCollection
	}
	current, err := etfPrivateRoot(path)
	if err != nil {
		return errCollection
	}
	defer func() { _ = current.Close() }()
	info, err := current.Stat(".")
	if err != nil || !os.SameFile(locked, info) {
		return errCollection
	}
	check, err := readForward(current)
	if err != nil || !bytes.Equal(prior, check) || ctx.Err() != nil {
		return errCollection
	}
	if commitForward(dir, tmp, prior == nil) != nil {
		return errCollection
	}
	tmp = ""
	return dir.Sync()
}

// A link followed by unlink can leave two names after a crash. Publish
// with one rename so even an interrupted first write remains single-link.
func commitForward(dir *os.File, tmp string, first bool) error {
	flags := uint(0)
	if first {
		flags = unix.RENAME_NOREPLACE
	}
	fd := int(dir.Fd())
	return unix.Renameat2(fd, tmp, fd, forwardName, flags)
}
