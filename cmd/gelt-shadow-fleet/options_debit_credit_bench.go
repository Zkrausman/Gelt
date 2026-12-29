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

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsDebitCreditBenchOp = "options-debit-credit-bench"

func optionsDebitCreditBench(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsDebitCreditBenchOp, flag.ContinueOnError)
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
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsDebitCreditBenchOp ||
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
	report, err := options.ReplayDebitCreditBench(raw, closeDTE)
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
	if path := values["markdown"]; path != "" && publishViability(path, debitCreditMarkdown(report)) != nil {
		return errSnapshot
	}
	_, err = out.Write(data)
	return err
}

func debitCreditMarkdown(r options.DebitCreditReport) []byte {
	var b strings.Builder
	b.WriteString("# Synthetic debit and credit verticals\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t · options_live_unlock_usd: %s · live_allocated: %s**\n\n",
		r.Status, r.Route, r.Tier3Locked, r.OptionsLiveUnlockUSD, r.LiveAllocated)
	fmt.Fprintf(&b, "14–45 DTE, close by %d DTE, $%s per leg. Net includes open marks. Availability measures indicative quotes before funding. No fill evidence. A dash means no denominator.\n\n", r.CloseDTE, r.Fee)
	b.WriteString("| Root | Side | Net $ | Drag $ | Fees $ | Peak collateral $ | Net / peak | Available | On time | Max DD % | Open |\n|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	ratio := func(v *money.Decimal) string {
		if v == nil {
			return "—"
		}
		return v.String()
	}
	for _, row := range append(slices.Clone(r.Roots), r.Aggregate) {
		write := func(side string, m options.VerticalMetrics) {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %d |\n", row.Root, side, m.Net, m.Drag,
				m.Fees, m.Peak, ratio(m.Efficiency), ratio(m.Availability), ratio(m.Compliance), m.MaxDD.Fixed(6), m.Open)
		}
		write("Debit", row.Debit)
		write("Credit", row.Credit)
	}
	return []byte(b.String())
}
