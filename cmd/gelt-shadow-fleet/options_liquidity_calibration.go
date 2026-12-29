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

const optionsLiquidityCalibrationOp = "options-liquidity-calibration"

func optionsLiquidityCalibration(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsLiquidityCalibrationOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "observed-at-file", "contract-terms-file", "roots", "spots", "cash", "fee", "close-dte", "out"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsLiquidityCalibrationOp {
		return errOperator
	}
	dir, clock, termsPath, path := values["dir"], values["observed-at-file"], values["contract-terms-file"], values["out"]
	if !calibrationPaths(dir, clock, termsPath, path) {
		return errOperator
	}
	req := optionsRequest{termsFile: termsPath}
	dte, de := strconv.Atoi(values["close-dte"])
	cash, ce := money.Parse(values["cash"])
	fee, fe := money.Parse(values["fee"])
	if de != nil || dte < 2 || dte >= 45 || strconv.Itoa(dte) != values["close-dte"] ||
		ce != nil || cash.Sign() <= 0 || !optionPrice.MatchString(values["cash"]) ||
		fe != nil || fee.Sign() < 0 || !optionPrice.MatchString(values["fee"]) ||
		!req.parsePortfolio(values["roots"], values["spots"]) {
		return errOperator
	}
	terms, err := req.contractTerms()
	if err != nil {
		return errSnapshot
	}
	records, err := readSortedOptionsSeries(dir, clock, 2)
	if err != nil {
		return errSnapshot
	}
	report, err := terms.ReplayLiquidityCalibration(records, req.spots, cash, fee, dte)
	if err != nil {
		return errSnapshot
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data := append(raw, '\n')
	if publishViability(path, data) != nil {
		return errSnapshot
	}
	if _, err := out.Write(data); err != nil {
		return err
	}
	if slices.ContainsFunc(report.Grid[:], func(c options.LiquidityCell) bool { return c.Unresolved != 0 }) {
		return errSnapshot
	}
	return nil
}

func calibrationPaths(dir, clock, terms, out string) bool {
	if out == terms || out == clock || clock == terms || !strings.HasSuffix(out, ".json") ||
		snapshotName.MatchString(filepath.Base(out)) {
		return false
	}
	paths := []string{dir, terms, out}
	if clock != "" {
		paths = append(paths, clock)
	}
	for i, path := range paths {
		if !forwardLedgerPath(path) || strings.Contains(strings.ToLower(path), "gelt-datalake") ||
			i > 0 && (path == dir || strings.HasPrefix(path, dir+"/")) {
			return false
		}
	}
	return true
}
