package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsRollBenchOp = "options-roll-bench"

func optionsRollBench(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsRollBenchOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "fixture", "out", "markdown"} {
		fs.Func(key, "", func(v string) error {
			if v == "" || values[key] != "" {
				return errOperator
			}
			if key != "op" {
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
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsRollBenchOp ||
		values["fixture"] == "" || values["fixture"] == values["out"] {
		return errOperator
	}
	raw, err := gateRead(values["fixture"])
	if err != nil {
		return errSnapshot
	}
	report, err := options.ReplayRollBench(raw)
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
	if path := values["markdown"]; path != "" && publishViability(path, rollBenchMarkdown(report)) != nil {
		return errSnapshot
	}
	_, err = out.Write(data)
	return err
}

func rollBenchMarkdown(r options.RollBenchReport) []byte {
	var b strings.Builder
	b.WriteString("# Synthetic debit vertical roll bench\n\n")
	fmt.Fprintf(&b, "**%s · %s · tier3_locked: %t · options_live_unlock_usd: %s · live_allocated: %s**\n\n",
		r.Status, r.Route, r.Tier3Locked, r.OptionsLiveUnlockUSD, r.LiveAllocated)
	fmt.Fprintf(&b, "Natural ask/bid crossings at $%s per leg. Availability measures indicative entry quotes before funding. No fill evidence. Net includes open marks. A dash means no denominator.\n\n", r.Fee)
	b.WriteString("| Entry DTE | Close DTE | Net $ | Drag $ | Fees $ | Max DD % | Available | On time | Open |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	ratio := func(d *money.Decimal) string {
		if d == nil {
			return "—"
		}
		return d.String()
	}
	for _, c := range r.Grid {
		fmt.Fprintf(&b, "| %d–%d | %d | %s | %s | %s | %s | %s | %s | %d |\n", c.MinDTE, c.MaxDTE, c.CloseDTE,
			c.Net, c.Drag, c.Fees, c.MaxDD.Fixed(6), ratio(c.Availability), ratio(c.Compliance), c.Open)
	}
	return []byte(b.String())
}
