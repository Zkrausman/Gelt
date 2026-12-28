package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsViabilityOp = "evaluate-options-viability"

func evaluateOptionsViability(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsViabilityOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "observed-at-file", "contract-terms-file", "max-collateral-usd", "close-dte", "fee", "out"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsViabilityOp {
		return errOperator
	}
	dir, clocks, termsPath, path := values["dir"], values["observed-at-file"], values["contract-terms-file"], values["out"]
	for _, p := range []string{dir, clocks, termsPath, path} {
		name := filepath.Base(p)
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || p == "/" || name == "HEAD" ||
			strings.HasPrefix(name, ".") || strings.HasSuffix(strings.ToLower(name), ".env") ||
			strings.Contains(strings.ToUpper(p), "SEALED-HOLDOUT") || strings.Contains(p+"/", "/gelt-datalake/") {
			return errOperator
		}
	}
	if clocks == termsPath || path == clocks || path == termsPath || snapshotName.MatchString(filepath.Base(path)) {
		return errOperator
	}
	for _, file := range []string{clocks, termsPath, path} {
		if file == dir || strings.HasPrefix(file, dir+"/") {
			return errOperator
		}
	}
	dte, err := strconv.Atoi(values["close-dte"])
	if err != nil || strconv.Itoa(dte) != values["close-dte"] || dte < 5 || dte > 14 {
		return errOperator
	}
	fee, err := money.Parse(values["fee"])
	if err != nil || !optionPrice.MatchString(values["fee"]) || fee.Sign() <= 0 {
		return errOperator
	}
	cfg := options.ViabilityConfig{CloseDTE: dte, FeePerContractUSD: fee}
	if raw := values["max-collateral-usd"]; raw != "" {
		cfg.MaxCollateralUSD, err = money.Parse(raw)
		if err != nil || !optionPrice.MatchString(raw) || cfg.MaxCollateralUSD.IsZero() {
			return errOperator
		}
	}
	report, err := readViabilityCorpus(dir, clocks, termsPath, cfg)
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
	_, err = out.Write(data)
	return err
}

// Create a new receipt only. commitAudit pins the staged bytes and parent
// and atomically refuses any existing destination, even a racing writer.
func publishViability(path string, data []byte) error {
	parent := filepath.Dir(path)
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
	update := forwardUpdate{name: filepath.Base(path), data: data}
	defer func() {
		if update.tmp != "" {
			_ = root.Remove(update.tmp)
		}
	}()
	if update.stage(root) != nil {
		return errSnapshot
	}
	return commitAudit(root, parent, dir, &update, nil)
}
