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
	forwardName    = "etf.forward.json"
	forwardSchema  = "gelt.etf.forward.v1"
	forwardLimit   = 512 << 10
	lowVolName     = "etf.lowvol.forward.json"
	lowVolSchema   = "gelt.etf.lowvol.forward.v1"
	lowVolStrategy = "macro6_lowvol_60"
	lowVolStatus   = "NOT_QUALIFIED"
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

type lowVolForward struct {
	etfForward
	Strategy string `json:"strategy"`
	Status   string `json:"status"`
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
	data, _, err := forwardRecords(raw, now, false)
	return data, err
}

func forwardRecords(raw []byte, now time.Time, lowVol bool) ([]byte, []byte, error) {
	tape, err := forwardTape(raw)
	if err != nil {
		return nil, nil, errCollection
	}
	books, err := etfshadow.Simulate(tape, now)
	if err != nil || len(books) != 6 {
		return nil, nil, errCollection
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	primary, err := encodeForward(tape, digest, books, false)
	if err != nil || !lowVol {
		return primary, nil, err
	}
	companion, err := etfshadow.SimulateLowVol(tape, now)
	if err != nil || len(companion) != 6 {
		return nil, nil, errCollection
	}
	extra, err := encodeForward(tape, digest, companion, true)
	return primary, extra, err
}

func encodeForward(tape etfshadow.Tape, digest string, books []etfshadow.Book, lowVol bool) ([]byte, error) {
	ledger := etfForward{
		Schema: forwardSchema, TapeSHA: digest,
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
	var record any = ledger
	if lowVol {
		ledger.Schema = lowVolSchema
		record = lowVolForward{ledger, lowVolStrategy, lowVolStatus}
	}
	data, err := json.Marshal(record)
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

func simulateETF(ctx context.Context, path, out string, w io.Writer, now time.Time, lowVol bool) error {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") ||
		!filepath.IsAbs(out) || filepath.Clean(out) != out {
		return errCollection
	}
	if filepath.Base(out) == forwardName {
		out = filepath.Dir(out)
	}
	if path == filepath.Join(out, forwardName) || lowVol && path == filepath.Join(out, lowVolName) {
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
	data, extra, err := forwardRecords(raw, now, lowVol)
	if err != nil {
		return errCollection
	}
	if err := writeForward(ctx, out, data, extra); err != nil {
		return errCollection
	}
	if lowVol {
		_, err = fmt.Fprintf(w, "{\"sha256\":\"%x\",\"lowvol_sha256\":\"%x\"}\n", sha256.Sum256(data), sha256.Sum256(extra))
		return err
	}
	_, err = fmt.Fprintf(w, "{\"sha256\":\"%x\"}\n", sha256.Sum256(data))
	return err
}

func readForward(root *os.Root, name string) ([]byte, error) {
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	data, err := readPrivate(root, name, forwardLimit)
	if err != nil {
		return nil, errCollection
	}
	var old lowVolForward
	var record any = &old.etfForward
	if name == lowVolName {
		record = &old
	}
	if json.Unmarshal(data, record) != nil || !old.Tier3Locked || old.Route != etfshadow.Route || len(old.Books) != 6 {
		return nil, errCollection
	}
	if name == lowVolName {
		if old.Schema != lowVolSchema || old.Strategy != lowVolStrategy || old.Status != lowVolStatus {
			return nil, errCollection
		}
	} else if old.Schema != forwardSchema {
		return nil, errCollection
	}
	canonical, err := json.Marshal(record)
	if err != nil || !bytes.Equal(canonical, data) {
		return nil, errCollection
	}
	return data, nil
}

type forwardUpdate struct {
	name, tmp   string
	data, prior []byte
}

func (u *forwardUpdate) stage(root *os.Root) error {
	tmp := ".etf-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return errCollection
	}
	u.tmp = tmp
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(u.data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errCollection
	}
	return nil
}

// Serialize both publications under the existing directory lock. Stage
// and recheck every destination before the first rename. Each rename is
// atomic. Readers comparing files must match tape_sha256 across a crash.
func writeForward(ctx context.Context, path string, data, extra []byte) error {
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
	updates := []forwardUpdate{{name: forwardName, data: data}}
	if extra != nil {
		updates = append(updates, forwardUpdate{name: lowVolName, data: extra})
	}
	defer func() {
		for _, u := range updates {
			if u.tmp != "" {
				_ = root.Remove(u.tmp)
			}
		}
	}()
	for i := range updates {
		u := &updates[i]
		u.prior, err = readForward(root, u.name)
		if err != nil || ctx.Err() != nil {
			return errCollection
		}
		if !bytes.Equal(u.prior, u.data) && u.stage(root) != nil {
			return errCollection
		}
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
	for _, u := range updates {
		check, err := readForward(current, u.name)
		if err != nil || !bytes.Equal(u.prior, check) {
			return errCollection
		}
		if u.tmp != "" {
			staged, err := readPrivate(current, u.tmp, forwardLimit)
			if err != nil || !bytes.Equal(u.data, staged) {
				return errCollection
			}
		}
	}
	if ctx.Err() != nil {
		return errCollection
	}
	// Publish the primary last. Do not interrupt the pair on cancellation.
	changed := false
	for i := len(updates) - 1; i >= 0; i-- {
		u := &updates[i]
		if u.tmp == "" {
			continue
		}
		if commitForward(dir, u.tmp, u.name, u.prior == nil) != nil {
			return errCollection
		}
		u.tmp = ""
		changed = true
	}
	if !changed {
		return nil
	}
	return dir.Sync()
}

// A link followed by unlink can leave two names after a crash. Publish
// with one rename so even an interrupted first write remains single-link.
func commitForward(dir *os.File, tmp, name string, first bool) error {
	flags := uint(0)
	if first {
		flags = unix.RENAME_NOREPLACE
	}
	fd := int(dir.Fd())
	return unix.Renameat2(fd, tmp, fd, name, flags)
}
