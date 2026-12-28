package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
	if publishViability(path, data) != nil {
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
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/" && filepath.Base(path) != "HEAD" &&
		!strings.Contains(lower, "/.") && !strings.Contains(lower, ".env") && !strings.Contains(lower, "sealed-holdout") &&
		!strings.Contains(lower+"/", "/gelt-datalake/")
}
