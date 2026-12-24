package main

import (
	"encoding/json"
	"flag"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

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
	for _, key := range []string{"op", "dir", "root", "spot", "cash", "fee", "close-dte"} {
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
	records, err := loadOptionsSnapshots(values["dir"])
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

func loadOptionsSnapshots(path string) ([]options.Snapshot, error) {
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
		// The date supplies midnight UTC only. ReplaySnapshots checks the
		// digest, canonical bytes and original quote times against that clock.
		at, err := time.Parse(time.DateOnly, header.Date)
		if err != nil {
			return nil, errSnapshot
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

func consecutiveSnapshots(records []options.Snapshot) bool {
	for i := 1; i < len(records); i++ {
		if !records[i].At.Equal(records[i-1].At.AddDate(0, 0, 1)) {
			return false
		}
	}
	return true
}
