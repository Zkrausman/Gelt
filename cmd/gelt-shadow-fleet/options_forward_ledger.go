package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsForwardLedgerOp = "options-forward-ledger"

func optionsForwardLedger(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsForwardLedgerOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "roots", "spots", "cash", "fee", "close-dte", "out"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	var dirs, clocks []string
	for key, paths := range map[string]*[]string{"dir": &dirs, "observed-at-file": &clocks} {
		fs.Func(key, "", func(path string) error {
			if !forwardLedgerPath(path) || len(*paths) == 256 || slices.Contains(*paths, path) {
				return errOperator
			}
			*paths = append(*paths, path)
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsForwardLedgerOp ||
		len(dirs) == 0 || len(clocks) != 0 && len(clocks) != len(dirs) {
		return errOperator
	}
	path := values["out"]
	if !forwardLedgerPath(path) || !strings.HasSuffix(path, ".json") ||
		snapshotName.MatchString(filepath.Base(path)) || slices.Contains(clocks, path) {
		return errOperator
	}
	for _, dir := range dirs {
		if path == dir || strings.HasPrefix(path, dir+"/") {
			return errOperator
		}
	}
	var req optionsRequest
	dte, de := strconv.Atoi(values["close-dte"])
	cash, ce := money.Parse(values["cash"])
	fee, fe := money.Parse(values["fee"])
	if de != nil || dte < 2 || dte >= 45 || strconv.Itoa(dte) != values["close-dte"] ||
		ce != nil || cash.Sign() <= 0 || !optionPrice.MatchString(values["cash"]) ||
		fe != nil || fee.Sign() < 0 || !optionPrice.MatchString(values["fee"]) ||
		!req.parsePortfolio(values["roots"], values["spots"]) {
		return errOperator
	}
	// A directory is an unordered set. Never reorder the supplied directories
	// or allow an overlapping session across two consecutive sets.
	var records []options.Snapshot
	remaining := 128 << 20
	for i, dir := range dirs {
		var clock string
		if len(clocks) != 0 {
			clock = clocks[i]
		}
		group, err := readSortedOptionsSeries(dir, clock, 1)
		if err != nil || len(records)+len(group) > 256 {
			return errSnapshot
		}
		for _, s := range group {
			remaining -= len(s.Data)
			if remaining < 0 {
				return errSnapshot
			}
		}
		records = append(records, group...)
	}
	report, err := options.ReplayForwardLedger(records, req.spots, cash, fee, dte)
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	parent := filepath.Dir(path)
	if strings.HasSuffix(path, "/.local/state/gelt-shadow/options-audit/options.ledger.json") &&
		slices.Equal(dirs, []string{filepath.Join(filepath.Dir(parent), "options-snapshots")}) &&
		slices.Equal(clocks, []string{filepath.Join(parent, "observed-at.txt")}) {
		err = publishDailyLedger(path, data, func(end time.Time) ([]byte, error) {
			i := slices.IndexFunc(records, func(s options.Snapshot) bool { return s.At.Equal(end) })
			if i < 1 {
				return nil, errSnapshot
			}
			prior, err := options.ReplayForwardLedger(records[:i+1], req.spots, cash, fee, dte)
			// A later intraday capture cannot release an existing hold.
			if err != nil || prior.Unresolved != 0 && !report.Sessions[len(prior.Sessions)-1].At.Equal(end) {
				return nil, errSnapshot
			}
			return json.Marshal(prior)
		})
	} else {
		err = publishViability(path, data)
	}
	if err != nil {
		return errSnapshot
	}
	if _, err = out.Write(data); err != nil {
		return err
	}
	if report.Unresolved != 0 {
		return errSnapshot
	}
	return nil
}

func forwardLedgerPath(path string) bool {
	lower := strings.ToLower(path)
	// env -i supplies no HOME. Admit just the canonical state subtree,
	// with the same component-by-component no-link walk as all other paths.
	visible := strings.Replace(path, "/.local/state/gelt-shadow/", "/gelt-shadow/", 1)
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/" && filepath.Base(path) != "HEAD" &&
		!strings.Contains(visible, "/.") && !strings.Contains(lower, ".env") && !strings.Contains(lower, "sealed-holdout") &&
		!strings.Contains(lower+"/", "/gelt-datalake/")
}

// Only the scheduled destination can advance. The previous file must
// reproduce byte-for-byte from a prefix of today's observations.
func publishDailyLedger(path string, data []byte, prefix func(time.Time) ([]byte, error)) error {
	parent, name := filepath.Dir(path), filepath.Base(path)
	root, err := etfPrivateRoot(parent)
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
	prior, err := root.Lstat(name)
	if err == nil {
		old, err := readPrivate(root, name, forwardLimit)
		var receipt struct {
			Sessions []struct{ At time.Time }
		}
		if err != nil || json.Unmarshal(old, &receipt) != nil || len(receipt.Sessions) < 2 {
			return errSnapshot
		}
		expected, err := prefix(receipt.Sessions[len(receipt.Sessions)-1].At)
		if err != nil || !bytes.Equal(old, append(expected, '\n')) {
			return errSnapshot
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errSnapshot
	}
	update := forwardUpdate{name: name, data: data}
	defer func() {
		if update.tmp != "" {
			_ = root.Remove(update.tmp)
		}
	}()
	if update.stage(root) != nil {
		return errSnapshot
	}
	return commitAudit(root, parent, dir, &update, prior)
}
