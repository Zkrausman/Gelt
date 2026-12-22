//go:build linux

package shadowfleet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"gelt/pkg/rules"
)

// ManifestBook is an offline handle. The registry never replaces a published
// handle, so consumers can retain their own histories keyed by ID and digest.
type ManifestBook struct {
	id, digest, file string
	raw              []byte
	legacy           *book
	allocation       *rules.StateV51
	symbols          []string
	interval         time.Duration
	mu               sync.Mutex
	last             time.Time
}

func (b *ManifestBook) ID() string              { return b.id }
func (b *ManifestBook) Digest() string          { return b.digest }
func (b *ManifestBook) Manifest() []byte        { return bytes.Clone(b.raw) }
func (b *ManifestBook) Symbols() []string       { return slices.Clone(b.symbols) }
func (b *ManifestBook) Interval() time.Duration { return b.interval }

// SimulatedClose carries either the established v4/v5 journal event or
// v5.1 target weights. Targets confer no execution or enrollment authority.
type SimulatedClose struct {
	Event   json.RawMessage
	Targets []rules.AllocationV51
}

// Observe accepts one complete simulated frame at its UTC close, in Symbols
// order. Each handle owns its latches. No journal, account or network I/O.
func (b *ManifestBook) Observe(bars []Bar, at time.Time) (SimulatedClose, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	bad := errors.New("invalid simulated frame")
	if b.interval == 0 || len(bars) != len(b.symbols) || at.IsZero() || at.Location() != time.UTC || !b.last.IsZero() && !at.Equal(b.last.Add(b.interval)) {
		return SimulatedClose{}, bad
	}
	for i, bar := range bars {
		if bar.Symbol != b.symbols[i] || !bar.validFor(b.interval) || !bar.T.Add(b.interval).Equal(at) {
			return SimulatedClose{}, bad
		}
	}
	var result SimulatedClose
	if b.allocation != nil {
		frame := make([]rules.HourV5, len(bars))
		for i, bar := range bars {
			frame[i] = rules.HourV5{Symbol: bar.Symbol, TS: bar.T, Known: at, Open: number(bar.O), High: number(bar.H), Low: number(bar.L), Close: number(bar.C)}
		}
		rows, err := b.allocation.Observe(frame, at)
		if err != nil {
			return SimulatedClose{}, err
		}
		result.Targets = rows
	} else {
		if b.legacy.halted {
			return SimulatedClose{}, errors.New("simulated book halted")
		}
		if b.last.IsZero() {
			b.legacy.TradeFrom = bars[0].T
		}
		next, line, err := b.legacy.record(bars)
		if err != nil {
			// Signal latches may have advanced. Never retry an uncertain transition.
			b.legacy.halted = true
			return SimulatedClose{}, err
		}
		b.legacy.State = next
		result.Event = line
	}
	b.last = at
	return result, nil
}

func compileManifest(name string, raw []byte) (*ManifestBook, error) {
	// Parse the outer key set explicitly, retaining the original rule bytes.
	// encoding/json alone accepts case aliases and duplicate fields.
	var m manifest
	bad := errors.New("invalid manifest")
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return nil, bad
	}
	fields := map[string]any{"version": &m.Version, "strategy_id": &m.ID, "fee_bps": &m.Fee, "slippage_bps": &m.Slip, "starting_cash": &m.Cash, "rules": &m.Rules}
	for d.More() {
		k, e := d.Token()
		key, ok := k.(string)
		if e != nil || !ok || fields[key] == nil || d.Decode(fields[key]) != nil {
			return nil, bad
		}
		delete(fields, key)
	}
	cash := number(m.Cash)
	if _, e := d.Token(); e != nil || len(fields) != 0 || d.Decode(new(any)) != io.EOF || m.Version != 1 || !idPattern.MatchString(m.ID) ||
		cash == nil || cash.Sign() <= 0 || m.Fee == nil || *m.Fee < 0 || *m.Fee >= 10000 || m.Slip == nil || *m.Slip < 0 || *m.Slip >= 10000 || len(m.Rules) < 1 || len(m.Rules) > 2 {
		return nil, bad
	}
	h := &ManifestBook{id: m.ID, digest: fmt.Sprintf("%x", sha256.Sum256(raw)), file: name, raw: raw}
	for _, packet := range m.Rules {
		var header struct{ Schema string }
		if json.Unmarshal(packet, &header) != nil {
			return nil, bad
		}
		switch header.Schema {
		case "crypto-rules/v5.1":
			if len(m.Rules) != 1 {
				return nil, bad
			}
			r, err := rules.CompileV51(packet)
			if err != nil {
				return nil, err
			}
			h.allocation, h.interval, h.symbols = r.NewState(), r.Interval(), r.Symbols()
			return h, nil
		case "crypto-rules/v4", "crypto-rules/v5":
		default:
			return nil, bad
		}
	}
	legacy, err := parse(raw, "replay")
	if err != nil {
		return nil, err
	}
	h.legacy, h.interval = legacy, legacy.interval()
	for _, leg := range legacy.Legs {
		h.symbols = append(h.symbols, leg.Symbol)
	}
	return h, nil
}

const maxManifestBooks = 64

// ManifestRegistry is add-only. Restore a simulated tick loop with the same
// handles from Snapshot. Scanning a directory is never a request to reset,
// retire or revise a strategy.
type ManifestRegistry struct {
	scanning sync.Mutex
	mu       sync.RWMutex
	active   map[string]*ManifestBook
}

func NewManifestRegistry(existing ...*ManifestBook) (*ManifestRegistry, error) {
	r := &ManifestRegistry{active: map[string]*ManifestBook{}}
	files := map[string]bool{}
	for _, b := range existing {
		if b == nil || b.id == "" || r.active[b.id] != nil || files[b.file] || len(r.active) >= maxManifestBooks {
			return nil, errors.New("invalid shadow enrollment")
		}
		r.active[b.id] = b
		files[b.file] = true
	}
	return r, nil
}

// Snapshot returns stable handles in ID order without waiting for disk I/O.
func (r *ManifestRegistry) Snapshot() []*ManifestBook {
	r.mu.RLock()
	defer r.mu.RUnlock()
	books := make([]*ManifestBook, 0, len(r.active))
	for _, id := range slices.Sorted(maps.Keys(r.active)) {
		books = append(books, r.active[id])
	}
	return books
}

type ReloadResult struct {
	Added       []string
	Quarantined map[string]string
	Err         error
}

var ErrScanBusy = errors.New("manifest scan already running")

// SyncManifestDir is a one-shot background scan. Poll the buffered result
// channel on a later simulated tick. No polling loop or filesystem watcher
// is installed. A failed batch changes no active book.
func (r *ManifestRegistry) SyncManifestDir(ctx context.Context, path string) <-chan ReloadResult {
	done := make(chan ReloadResult, 1)
	if !r.scanning.TryLock() {
		done <- ReloadResult{Err: ErrScanBusy}
		close(done)
		return done
	}
	go func() {
		result := r.scan(ctx, path)
		r.scanning.Unlock()
		done <- result
		close(done)
	}()
	return done
}

// Quarantine is logical: caller-owned source files are never moved or edited.
func readManifests(ctx context.Context, root *os.Root, quarantine map[string]string) (map[string][]byte, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(1025)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > 1024 {
		return nil, errors.New("manifest directory too large")
	}
	files := map[string][]byte{}
	for _, entry := range entries {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		if len(files) >= maxManifestBooks {
			return nil, errors.New("too many manifests")
		}
		if !entry.Type().IsRegular() {
			quarantine[name] = "not a regular file"
			continue
		}
		f, e := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			return nil, e
		}
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
			_ = f.Close()
			quarantine[name] = "invalid file or size"
			continue
		}
		raw, e := io.ReadAll(io.LimitReader(f, 65537))
		if err = errors.Join(e, f.Close()); err != nil {
			return nil, err
		}
		if int64(len(raw)) != info.Size() {
			return nil, errors.New("manifest changed during read")
		}
		files[name] = raw
	}
	return files, nil
}

func (r *ManifestRegistry) scan(ctx context.Context, path string) ReloadResult {
	quarantine := map[string]string{}
	fail := func(err error) ReloadResult { return ReloadResult{Quarantined: quarantine, Err: err} }
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	directory, err := os.Lstat(path)
	if err != nil || !directory.IsDir() {
		return fail(errors.New("invalid manifest directory"))
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = root.Close() }()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(directory, opened) {
		return fail(errors.New("manifest directory changed"))
	}
	files, err := readManifests(ctx, root, quarantine)
	if err != nil {
		return fail(err)
	}
	staged := map[string]*ManifestBook{}
	byFile := map[string]*ManifestBook{}
	for _, b := range r.Snapshot() {
		staged[b.id] = b
		byFile[b.file] = b
	}
	var added []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		raw := files[name]
		if old := byFile[name]; old != nil {
			if !bytes.Equal(old.raw, raw) {
				quarantine[name] = "active manifest changed"
			}
			continue
		}
		b, e := compileManifest(name, raw)
		if e != nil {
			quarantine[name] = "invalid strategy manifest"
			continue
		}
		if old := staged[b.id]; old != nil {
			quarantine[name] = "duplicate strategy ID"
			if byFile[old.file] == nil {
				quarantine[old.file] = "duplicate strategy ID"
			}
			continue
		}
		staged[b.id] = b
		added = append(added, b.id)
	}
	if len(quarantine) != 0 {
		return fail(errors.New("manifest batch quarantined"))
	}
	if len(staged) > maxManifestBooks {
		return fail(errors.New("shadow book limit"))
	}
	check, err := readManifests(ctx, root, quarantine)
	if err != nil {
		return fail(err)
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, current) || len(quarantine) != 0 || !maps.EqualFunc(files, check, bytes.Equal) {
		return fail(errors.New("unstable manifest snapshot"))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	if len(added) > 0 {
		r.active = staged
	}
	slices.Sort(added)
	return ReloadResult{Added: added}
}
