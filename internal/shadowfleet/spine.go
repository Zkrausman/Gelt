package shadowfleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gelt/pkg/rules"
)

func (b *book) interval() time.Duration {
	if b.signals[0].v5 != nil {
		return time.Hour
	}
	return day
}

func candle(b Bar) rules.DayV4 {
	return rules.DayV4{Symbol: b.Symbol, Open: number(b.O), High: number(b.H), Low: number(b.L), Close: number(b.C)}
}

// closedFrame converts validated hourly or daily bars without rounding.
// The entire frame becomes observable at the same simulated UTC close.
func closedFrame(bars []Bar, at time.Time) []rules.HourV5 {
	frame := make([]rules.HourV5, len(bars))
	for i, bar := range bars {
		frame[i] = rules.HourV5{Symbol: bar.Symbol, TS: bar.T, Known: at,
			Open: number(bar.O), High: number(bar.H), Low: number(bar.L), Close: number(bar.C)}
	}
	return frame
}

// DecodeBars preserves the original Bar journal format. Optional timeframe
// labels must agree across the tape. Absence defers cadence to the rules.
func DecodeBars(raw []byte) ([]Bar, time.Duration, error) {
	bad := errors.New("invalid replay bar")
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, e := d.Token(); e != nil || t != json.Delim('[') {
		return nil, 0, bad
	}
	var bars []Bar
	var frame time.Duration
	for d.More() {
		if t, e := d.Token(); e != nil || t != json.Delim('{') {
			return nil, 0, bad
		}
		var b Bar
		var label string
		// The synthetic stress generator also supplies provenance and a
		// source timestamp. Never treat a stale quote as a fresh candle.
		var stale bool
		var observed time.Time
		var spread int64
		closed := true
		fields := map[string]any{"symbol": &b.Symbol, "t": &b.T, "o": &b.O, "h": &b.H, "l": &b.L, "c": &b.C, "v": &b.V, "timeframe": &label, "closed": &closed,
			"phase": new(string), "provenance": new(string), "scenario": new(string), "spread_bps": &spread,
			"observed_at": &observed, "stale": &stale}
		for d.More() {
			k, e := d.Token()
			name, ok := k.(string)
			key := strings.ToLower(name)
			var value json.RawMessage
			if e != nil || !ok || fields[key] == nil || d.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, fields[key]) != nil {
				return nil, 0, bad
			}
			delete(fields, key)
		}
		if _, e := d.Token(); e != nil || !closed || stale || spread < 0 || fields["observed_at"] == nil && !observed.Equal(b.T) || !b.validFor(time.Hour) {
			return nil, 0, bad
		}
		if fields["timeframe"] == nil {
			var interval time.Duration
			switch label {
			case "1d", "1Day":
				interval = day
			case "1h", "1Hour":
				interval = time.Hour
			default:
				return nil, 0, bad
			}
			if frame != 0 && frame != interval {
				return nil, 0, bad
			}
			frame = interval
		}
		bars = append(bars, b)
	}
	if _, e := d.Token(); e != nil || d.Decode(new(any)) != io.EOF || len(bars) == 0 {
		return nil, 0, bad
	}
	return bars, frame, nil
}

// Spine is an exclusively offline, single-pass fleet over validated frames.
type Spine struct {
	Manifests map[string][]byte
	books     []*book
	symbols   []string
}

func NewSpine(path string) (*Spine, error) {
	files, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	s := &Spine{Manifests: map[string][]byte{}}
	ids, symbols := map[string]bool{}, map[string]bool{}
	count := 0
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" || !f.Type().IsRegular() {
			continue
		}
		count++
		if count > 16 {
			return nil, errors.New("too many single-leg manifests")
		}
		info, err := f.Info()
		if err != nil || info.Size() > 1<<20 {
			return nil, errors.New("invalid or oversized manifest")
		}
		raw, err := dir.ReadFile(f.Name())
		if err != nil {
			return nil, err
		}
		b, err := parse(raw, "replay")
		if err != nil {
			slog.Error("manifest quarantined", "file", f.Name())
			continue
		}
		s.Manifests[b.Config] = raw
		if len(b.Legs) != 1 || ids[b.ID] || len(s.books) > 0 && b.interval() != s.Interval() {
			return nil, errors.New("need unique single-leg strategies with matching intervals")
		}
		ids[b.ID] = true
		symbols[b.Legs[0].Symbol] = true
		s.books = append(s.books, b)
	}
	if count == 0 {
		return nil, errors.New("expected 1-16 single-leg strategies")
	}
	if len(s.books) == 0 {
		// Keep the existing offline operator diagnostic for a fully quarantined directory.
		return nil, errors.New("tick 1: need 1 to 64 valid strategies")
	}
	if len(s.books) != count {
		if count == 2 {
			return nil, errors.New("expected two compiled strategies")
		}
		return nil, errors.New("expected 1-16 single-leg strategies")
	}
	for symbol := range symbols {
		s.symbols = append(s.symbols, symbol)
	}
	sort.Strings(s.symbols)
	sort.Slice(s.books, func(i, j int) bool { return s.books[i].ID < s.books[j].ID })
	return s, nil
}

func (s *Spine) Interval() time.Duration { return s.books[0].interval() }
func (s *Spine) Symbols() []string       { return append([]string(nil), s.symbols...) }

func (s *Spine) Validate(bars []Bar, declared time.Duration) error {
	n, interval := len(s.symbols), s.Interval()
	if len(bars) == 0 || len(bars)%n != 0 || len(bars)/n > 3650 || declared != 0 && declared != interval {
		return errors.New("feed gap, mixed interval or bar limit")
	}
	now := time.Now()
	for i, b := range bars {
		if b.Symbol != s.symbols[i%n] || !b.validFor(interval) || !b.T.Equal(bars[0].T.Add(time.Duration(i/n)*interval)) || b.T.Add(interval).After(now) {
			return errors.New("feed gap, duplicate or unclosed bar")
		}
	}
	return nil
}

// Walk builds each candidate from the preceding committed book. Only the
// current frame reaches the callback. Rejected frames never enter journals.
func (s *Spine) Walk(ctx context.Context, path, digest string, bars []Bar, accept func([]State, [][]byte) error) ([]State, error) {
	if err := s.Validate(bars, 0); err != nil {
		return nil, err
	}
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	lease, err := lock(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lease.Close() }()
	src, err := pinSource(dir, source{Mode: "replay", Start: bars[0].T, SHA256: digest}, s.books)
	if err != nil {
		return nil, err
	}
	for _, b := range s.books {
		if err = b.recover(dir); err != nil {
			return nil, err
		}
	}
	states := make([]State, len(s.books))
	lines := make([][]byte, len(s.books))
	n := len(s.symbols)
	for i := 0; i < len(bars); i += n {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		for j, b := range s.books {
			k := sort.SearchStrings(s.symbols, b.Legs[0].Symbol)
			states[j], lines[j], err = b.record(bars[i+k : i+k+1])
			if err != nil {
				return nil, fmt.Errorf("%s tick %d: %w", b.ID, i/n+1, err)
			}
		}
		if err = accept(states, lines); err != nil {
			return nil, fmt.Errorf("tick %d: %w", i/n+1, err)
		}
		for j, b := range s.books {
			if err = b.appendRecord(dir, states[j], lines[j]); err != nil {
				return nil, err
			}
		}
	}
	for _, b := range s.books {
		if err = atomic(dir, b.ID+".json", b.State); err != nil {
			return nil, err
		}
	}
	return states, export(dir, src, states, states[0].Last)
}
