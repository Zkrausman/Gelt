package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gelt/internal/options"
)

const optionsPortfolioGuardOp = "options-portfolio-guard"

func optionsPortfolioGuard(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsPortfolioGuardOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "fixture", "close-dte", "out", "markdown"} {
		fs.Func(key, "", func(v string) error {
			if v == "" || values[key] != "" {
				return errOperator
			}
			if key != "op" && key != "close-dte" {
				suffix := ".json"
				if key == "markdown" {
					suffix = ".md"
				}
				if !forwardLedgerPath(v) || strings.Contains(v, "/.") || strings.Contains(strings.ToLower(v), "gelt-datalake") ||
					!strings.HasSuffix(v, suffix) || snapshotName.MatchString(filepath.Base(v)) {
					return errOperator
				}
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsPortfolioGuardOp ||
		values["fixture"] == "" || values["fixture"] == values["out"] {
		return errOperator
	}
	closeDTE := 2
	if v := values["close-dte"]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || strconv.Itoa(n) != v || n < 2 || n >= 45 {
			return errOperator
		}
		closeDTE = n
	}
	raw, err := gateRead(values["fixture"])
	if err != nil {
		return errSnapshot
	}
	report, err := options.ReplayPortfolioGuard(raw, closeDTE)
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	if path := values["out"]; path != "" && publishViability(path, data) != nil {
		return errSnapshot
	}
	if path := values["markdown"]; path != "" && publishViability(path, portfolioGuardMarkdown(report)) != nil {
		return errSnapshot
	}
	_, err = out.Write(data)
	return err
}

func portfolioGuardMarkdown(r options.PortfolioGuardReport) []byte {
	var b strings.Builder
	b.WriteString("# Synthetic options portfolio guard\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t · options_live_unlock_usd: %s · live_allocated: %s**\n\n",
		r.Status, r.Route, r.Tier3Locked, r.OptionsLiveUnlockUSD, r.LiveAllocated)
	fmt.Fprintf(&b, "Gross collateral cap is 15%% of settled capital. Initial cash $%s. Close by %d DTE. Indicative quotes only. No fill evidence.\n\n",
		r.InitialCash, r.CloseDTE)
	b.WriteString("| Session | Verdict | Open | Cap $ | Gross $ | Max loss $ | Free $ | Closed P&L $ |\n|---|---|---:|---:|---:|---:|---:|---:|\n")
	for _, s := range r.Snapshots {
		fmt.Fprintf(&b, "| %s | %s | %d | %s | %s | %s | %s | %s |\n",
			s.At.Format("2006-01-02"), s.Verdict, s.Open, s.Cap, s.Collateral, s.MaxLoss, s.Free, s.ClosedPnL)
	}
	return []byte(b.String())
}
