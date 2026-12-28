package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gelt/internal/options"
)

const optionsReadinessOp = "options-readiness-audit"

func readinessPaths(dir, clocks, terms, out string) bool {
	if clocks == terms || out != "" && (out == clocks || out == terms || !strings.HasSuffix(out, ".json") || snapshotName.MatchString(filepath.Base(out))) {
		return false
	}
	for i, p := range []string{dir, clocks, terms, out} {
		if i == 3 && p == "" {
			continue
		}
		name := filepath.Base(p)
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || p == "/" || name == "HEAD" || strings.HasPrefix(name, ".") ||
			strings.HasSuffix(strings.ToLower(name), ".env") || strings.Contains(strings.ToUpper(p), "HOLDOUT") ||
			strings.Contains(p+"/", "/gelt-datalake/") || i > 0 && (p == dir || strings.HasPrefix(p, dir+"/")) {
			return false
		}
	}
	return true
}

func auditOptionsReadiness(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsReadinessOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "observed-at-file", "contract-terms-file", "close-dte", "max-collateral-usd", "equity", "fee", "out"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsReadinessOp {
		return errOperator
	}
	dir, clocks, termsPath, path := values["dir"], values["observed-at-file"], values["contract-terms-file"], values["out"]
	if !readinessPaths(dir, clocks, termsPath, path) {
		return errOperator
	}
	dte, err := strconv.Atoi(values["close-dte"])
	if err != nil || strconv.Itoa(dte) != values["close-dte"] || dte < 5 || dte > 14 {
		return errOperator
	}
	f, err := frontierConfig(values)
	if err != nil || f.FeePerContractUSD.Sign() <= 0 || f.EquityUSD.Sign() <= 0 {
		return errOperator
	}
	cfg := options.ViabilityConfig{CloseDTE: dte, FeePerContractUSD: f.FeePerContractUSD}
	if raw := values["max-collateral-usd"]; raw != "" {
		cfg.MaxCollateralUSD, err = frontierNumber(raw)
		if err != nil || cfg.MaxCollateralUSD.IsZero() {
			return errOperator
		}
	}
	terms, err := (optionsRequest{termsFile: termsPath}).contractTerms()
	if err != nil {
		return errSnapshot
	}
	// Both sidecars are mandatory. Never infer observation times from
	// midnight dates, directory order, file metadata or quote timestamps.
	records, err := readSortedOptionsSeries(dir, clocks, 1)
	if err != nil {
		return errSnapshot
	}
	report, err := options.EvaluateReadiness(terms, records, cfg, f.EquityUSD)
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	if path != "" && publishViability(path, data) != nil {
		return errSnapshot
	}
	n, err := out.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
