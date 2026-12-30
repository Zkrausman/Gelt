package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"syscall"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
	risk "gelt/pkg/options"
)

const rollViabilityOp = "options-roll-viability"

type rollViabilityReport struct {
	Schema               string            `json:"schema"`
	Synthetic            bool              `json:"synthetic"`
	Tier3Locked          bool              `json:"tier3_locked"`
	Route                string            `json:"route"`
	OptionsLiveUnlockUSD string            `json:"options_live_unlock_usd"`
	Qualification        string            `json:"qualification"`
	Disclaimer           string            `json:"disclaimer"`
	Sessions             int               `json:"sessions"`
	Limits               risk.RollLimits   `json:"limits"`
	Roots                []risk.RollResult `json:"roots"`
	Viable               bool              `json:"viable"`
}

func optionsRollViability(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(rollViabilityOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var dir, format string
	fs.Func("snapshots-dir", "", func(v string) error {
		if dir != "" || !forwardLedgerPath(v) {
			return errOperator
		}
		dir = v
		return nil
	})
	fs.Func("format", "", func(v string) error {
		if format != "" || v != "json" && v != "md" {
			return errOperator
		}
		format = v
		return nil
	})
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || dir == "" {
		return errOperator
	}
	report, err := readRollViability(dir)
	if err != nil {
		return errSnapshot
	}
	if format == "md" {
		_, err = io.WriteString(out, report.markdown())
		return err
	}
	return json.NewEncoder(out).Encode(report)
}

// A directory has no inherent chronology. Require an explicit ordered list
// of collector digests and reject unknown, duplicate or missing fields.
func rollManifest(raw []byte) (risk.RollLimits, []string, error) {
	var cfg risk.RollLimits
	var names []string
	obj, err := decodeChainPage(raw)
	if err != nil || len(obj) != 7 || obj["synthetic"] != true || obj["snapshots"] != json.Delim('[') {
		return cfg, nil, errSnapshot
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields["close_dte"], &cfg.CloseDTE) != nil ||
		json.Unmarshal(fields["snapshots"], &names) != nil || len(names) < 2 || len(names) > 256 {
		return cfg, nil, errSnapshot
	}
	for key, dst := range map[string]*money.Decimal{
		"fee_per_leg_contract": &cfg.Fee, "max_move_usd_per_share": &cfg.MaxMove,
		"max_zero_bid_ratio": &cfg.MaxZero, "max_wide_spread_ratio": &cfg.MaxWide,
	} {
		v, ok := obj[key].(string)
		if !ok || !optionPrice.MatchString(v) {
			return cfg, nil, errSnapshot
		}
		*dst, err = money.Parse(v)
		if err != nil {
			return cfg, nil, errSnapshot
		}
	}
	limits := options.DefaultSpreadLimits()
	cfg.Width, cfg.Percent = limits.Width, limits.Percent
	return cfg, names, nil
}

func readRollViability(path string) (rollViabilityReport, error) {
	var report rollViabilityReport
	root, err := etfPrivateRoot(path)
	if err != nil {
		return report, errSnapshot
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return report, errSnapshot
	}
	defer func() { _ = dir.Close() }()
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
		return report, errSnapshot
	}
	raw, err := readPrivate(root, "roll.json", 32<<10)
	if err != nil {
		return report, errSnapshot
	}
	cfg, names, err := rollManifest(raw)
	if err != nil {
		return report, errSnapshot
	}
	files, err := dir.Readdirnames(258)
	if err != nil || len(files) != len(names)+1 {
		return report, errSnapshot
	}
	records := make([]options.Snapshot, len(names))
	remaining := int64(128 << 20)
	for i, name := range names {
		if !snapshotName.MatchString(name) {
			return report, errSnapshot
		}
		data, err := readPrivate(root, name, min(snapshotLimit, remaining))
		if err != nil {
			return report, errSnapshot
		}
		remaining -= int64(len(data))
		var h struct {
			Date string `json:"utc_date"`
		}
		if json.Unmarshal(data, &h) != nil {
			return report, errSnapshot
		}
		at, err := time.Parse(time.DateOnly, h.Date)
		if err != nil {
			return report, errSnapshot
		}
		records[i] = options.Snapshot{Name: name, At: at, Data: data}
	}
	// Authenticate the entire inventory, including rows outside the chosen
	// pairs, before projecting the same bytes into Layer 1.
	a, err := (options.ContractTerms{}).AuditCorpus(records, cfg.CloseDTE)
	if err != nil || a.Aggregate.RejectedStale != 0 || !options.ConsecutiveSnapshotSessions(records) {
		return report, errSnapshot
	}
	days := make([]risk.TrendCapture, len(records))
	for i, record := range records {
		days[i], err = trendCapture(record)
		if err != nil {
			return report, errSnapshot
		}
	}
	results, err := risk.RollViability(days, cfg)
	if err != nil {
		return report, errSnapshot
	}
	report = rollViabilityReport{Schema: "gelt.options.roll-viability.v1", Synthetic: true,
		Tier3Locked: a.Tier3Locked, Route: a.Route, OptionsLiveUnlockUSD: a.OptionsLiveUnlockUSD, Qualification: a.Qualification,
		Disclaimer: "Synthetic indicative quotes only. Standard terms assumed. No fills or qualification.",
		Sessions:   len(days), Limits: cfg, Roots: results, Viable: true}
	for _, r := range results {
		report.Viable = report.Viable && r.Viable
	}
	return report, nil
}

func (r rollViabilityReport) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Synthetic vertical roll viability\n\n%s\n\n%s · %s · tier3_locked=%t · options_live_unlock_usd=%s · viable=%t\n\n",
		r.Disclaimer, r.Route, r.Qualification, r.Tier3Locked, r.OptionsLiveUnlockUSD, r.Viable)
	fmt.Fprintf(&b, "%d sessions · close_dte=%d · max move $%s/share · max zero bid %s · max wide %s\n\n",
		r.Sessions, r.Limits.CloseDTE, r.Limits.MaxMove, r.Limits.MaxZero, r.Limits.MaxWide)
	for _, row := range r.Roots {
		fmt.Fprintf(&b, "## %s\n\nZero bid %s · wide %s · viable=%t %s\n\n", row.Root, row.ZeroRatio, row.WideRatio, row.Viable, row.Refusal)
		b.WriteString("| Entry | Expiry | Right | Long | Short | Debit | Spread | Exit | DTE | Credit | Slippage | Roll debit |\n|---|---|---|---:|---:|---:|---:|---|---:|---:|---:|---:|\n")
		for _, x := range row.Cycles {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %s | %d | %s | %s | %s |\n",
				x.Entry, x.Expiry, x.Right, x.Long, x.Short, x.Debit, x.Spread, x.Exit, x.DTE, x.Credit, x.Slippage, x.RollDebit)
		}
		b.WriteString("\n| Stress | Fees USD | Required move USD/share | Viable |\n|---|---:|---:|---|\n")
		for _, s := range row.Stress {
			fmt.Fprintf(&b, "| %dx | %s | %s | %t |\n", s.Multiplier, s.Fees, s.Move, s.Viable)
		}
		b.WriteString("\n")
	}
	return b.String()
}
