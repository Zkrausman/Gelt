package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsReplayOp = "replay-options-snapshots"

// Route even mixed invocations to the read-only parser before any other
// operator can consume the replay request as a flag value.
func optionsReplayRequested(args []string) bool {
	for i, arg := range args {
		name, value, inline := strings.Cut(arg, "=")
		if name != "-op" && name != "--op" {
			continue
		}
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		if value == optionsReplayOp {
			return true
		}
	}
	return false
}

func replayOptionsSnapshots(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsReplayOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "root", "spot", "cash", "fee", "close-dte", "observed-at-file"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsReplayOp || values["dir"] == "" {
		return errOperator
	}
	root := values["root"]
	if root != "SPY" && root != "QQQ" && root != "IBIT" {
		return errOperator
	}
	spot, se := money.Parse(values["spot"])
	cash, ce := money.Parse(values["cash"])
	fee, fe := money.Parse(values["fee"])
	closeDTE, err := strconv.Atoi(values["close-dte"])
	if se != nil || ce != nil || fe != nil || err != nil || spot.Sign() <= 0 || cash.Sign() <= 0 || fee.Sign() < 0 || closeDTE < 2 || closeDTE >= 45 {
		return errOperator
	}
	records, err := loadOptionsSnapshots(values["dir"], values["observed-at-file"])
	if err != nil {
		return err
	}
	replay, err := options.ReplaySnapshots(records, root, spot, cash, fee, closeDTE)
	if err != nil {
		return errSnapshot
	}
	return json.NewEncoder(out).Encode(struct {
		Feed string `json:"feed"`
		options.SnapshotReplay
	}{"indicative", replay})
}

// The sidecar is owner-supplied capture evidence. Never substitute a quote
// timestamp, scheduled time, file metadata or the current clock.
func readObservationTimes(path string) (map[string]time.Time, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errSnapshot
	}
	root, err := snapshotRoot(filepath.Dir(path))
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), 16<<10)
	if err != nil {
		return nil, errSnapshot
	}
	times := make(map[string]time.Time)
	for line := range strings.Lines(string(raw)) {
		name, stamp, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		if !ok || !snapshotName.MatchString(name) {
			return nil, errSnapshot
		}
		if _, exists := times[name]; exists {
			return nil, errSnapshot
		}
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != stamp {
			return nil, errSnapshot
		}
		times[name] = at.UTC()
	}
	return times, nil
}

func loadOptionsSnapshots(path, observedFile string) ([]options.Snapshot, error) {
	root, err := snapshotRoot(path)
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(257)
	if err != nil || len(names) < 2 || len(names) > 256 {
		return nil, errSnapshot
	}
	var observed map[string]time.Time
	if observedFile != "" {
		observed, err = readObservationTimes(observedFile)
		if err != nil || len(observed) != len(names) {
			return nil, errSnapshot
		}
	}
	records := make([]options.Snapshot, len(names))
	remaining := int64(128 << 20)
	for i, name := range names {
		if !snapshotName.MatchString(name) {
			return nil, errSnapshot
		}
		raw, err := readPrivate(root, name, min(snapshotLimit, remaining))
		if err != nil {
			return nil, errSnapshot
		}
		remaining -= int64(len(raw))
		var header struct {
			Date string `json:"utc_date"`
		}
		if json.Unmarshal(raw, &header) != nil {
			return nil, errSnapshot
		}
		// Without a sidecar retain the original midnight-only clock.
		at, err := time.Parse(time.DateOnly, header.Date)
		if err != nil {
			return nil, errSnapshot
		}
		if observed != nil {
			instant, ok := observed[name]
			if !ok || !instant.Truncate(24*time.Hour).Equal(at) {
				return nil, errSnapshot
			}
			at = instant
		}
		records[i] = options.Snapshot{Name: name, Data: raw, At: at}
	}
	// A directory is an unordered set. Neither enumeration order nor the
	// content digest supplies a sequence. Only utc_date defines chronology.
	slices.SortFunc(records, func(a, b options.Snapshot) int { return a.At.Compare(b.At) })
	if !consecutiveSnapshots(records) {
		return nil, errSnapshot
	}
	return records, nil
}

// Use the full pinned NYSE-2025-2027 calendar, including early closes.
// This is a calendar lookup, not an as-of price or observation clock.
func consecutiveSnapshots(records []options.Snapshot) bool {
	sessions, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil || len(records) < 2 {
		return false
	}
	var previous time.Time
	next := 0
	for i, record := range records {
		day := record.At.UTC().Truncate(24 * time.Hour)
		if i == 0 {
			// Calendar entries are New York midnights represented in UTC.
			for next < len(sessions) && sessions[next].Truncate(24*time.Hour).Before(day) {
				next++
			}
		} else if !day.After(previous) || day.After(previous.AddDate(0, 0, 4)) {
			return false
		}
		if next == len(sessions) || !sessions[next].Truncate(24*time.Hour).Equal(day) {
			return false
		}
		next++
		previous = day
	}
	return true
}
