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
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
	risk "gelt/pkg/options"
)

const calibrationTrendOp = "options-calibration-trend"

type calibrationTrendReport struct {
	Schema               string              `json:"schema"`
	Tier3Locked          bool                `json:"tier3_locked"`
	Route                string              `json:"route"`
	OptionsLiveUnlockUSD string              `json:"options_live_unlock_usd"`
	Feed                 string              `json:"feed"`
	Disclaimer           string              `json:"disclaimer"`
	Qualification        string              `json:"qualification"`
	ContractTermsStatus  string              `json:"contract_terms_status"`
	CloseDTE             int                 `json:"close_dte"`
	Window               int                 `json:"rolling_sessions"`
	Sessions             []risk.TrendSession `json:"sessions"`
}

func optionsCalibrationTrend(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(calibrationTrendOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"snapshots-dir", "observed-at-file", "close-dte", "out", "md"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 {
		return errOperator
	}
	dir, clock, path, md := values["snapshots-dir"], values["observed-at-file"], values["out"], values["md"]
	if !forwardLedgerPath(dir) {
		return errOperator
	}
	for key, ext := range map[string]string{"observed-at-file": "", "out": ".json", "md": ".md"} {
		p := values[key]
		if p != "" && (!forwardLedgerPath(p) || p == dir || strings.HasPrefix(p, dir+"/") ||
			!strings.HasSuffix(p, ext) || key != "observed-at-file" && (p == clock || snapshotName.MatchString(filepath.Base(p)))) {
			return errOperator
		}
	}
	closeDTE := 2
	if value := values["close-dte"]; value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 2 || n >= 45 || strconv.Itoa(n) != value {
			return errOperator
		}
		closeDTE = n
	}
	records, err := readSortedOptionsSeries(dir, clock, 2)
	if err != nil {
		return errSnapshot
	}
	report, err := buildCalibrationTrend(records, closeDTE)
	if err != nil {
		return errSnapshot
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	raw = append(raw, '\n')
	if path != "" && publishViability(path, raw) != nil {
		return errSnapshot
	}
	if md != "" && publishViability(md, report.markdown()) != nil {
		return errSnapshot
	}
	_, err = out.Write(raw)
	return err
}

func buildCalibrationTrend(records []options.Snapshot, closeDTE int) (calibrationTrendReport, error) {
	var report calibrationTrendReport
	// Validate the full ordered series, including exit-only quotes, before
	// consuming the same authenticated bytes. Never reopen a capture.
	a, err := (options.ContractTerms{}).AuditCorpus(records, closeDTE)
	if err != nil || a.Aggregate.RejectedStale != 0 {
		return report, errSnapshot
	}
	captures := make([]risk.TrendCapture, len(records))
	for i, record := range records {
		captures[i], err = trendCapture(record)
		if err != nil {
			return report, err
		}
	}
	limits := options.DefaultSpreadLimits()
	sessions, err := risk.CalibrationTrend(captures, closeDTE, limits.Percent, limits.Width)
	if err != nil {
		return report, errSnapshot
	}
	return calibrationTrendReport{
		Schema: "gelt.options.calibration-trend.v1", Tier3Locked: a.Tier3Locked, Route: a.Route,
		OptionsLiveUnlockUSD: a.OptionsLiveUnlockUSD, Feed: a.Feed,
		Disclaimer:    a.Disclaimer + ". Shadow candidates only. No executable quotes or fills.",
		Qualification: a.Qualification, ContractTermsStatus: a.ContractTermsStatus,
		CloseDTE: closeDTE, Window: risk.TrendWindow, Sessions: sessions,
	}, nil
}

func trendCapture(record options.Snapshot) (risk.TrendCapture, error) {
	capture := risk.TrendCapture{At: record.At}
	var chain chainRecord
	if json.Unmarshal(record.Data, &chain) != nil {
		return capture, errSnapshot
	}
	day := record.At.Truncate(24 * time.Hour)
	var current options.Contract
	for _, q := range chain.Quotes {
		c, err := options.ParseOCC(q.Symbol)
		bid, be := money.Parse(q.Bid)
		ask, ae := money.Parse(q.Ask)
		if err != nil || be != nil || ae != nil {
			return capture, errSnapshot
		}
		if current.Root != c.Root || current.Expiry != c.Expiry || current.Right != c.Right {
			current = c
			capture.Chains = append(capture.Chains, risk.TrendChain{
				Root: c.Root, DTE: int(c.Expiry.Sub(day) / (24 * time.Hour)), Put: c.Right == "P",
			})
		}
		group := &capture.Chains[len(capture.Chains)-1]
		group.Quotes = append(group.Quotes, risk.CalibrationQuote{Strike: c.Strike, Bid: bid, Ask: ask})
	}
	return capture, nil
}

func (r calibrationTrendReport) markdown() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# Indicative options calibration\n\n%s\n\n%s · %s · %s · tier3_locked=%t · options_live_unlock_usd=%s · close_dte=%d · trailing %d sessions\n\n",
		r.Disclaimer, r.Route, r.Qualification, r.ContractTermsStatus, r.Tier3Locked, r.OptionsLiveUnlockUSD, r.CloseDTE, r.Window)
	b.WriteString("| UTC | Root | DTE | Period | Samples | Median bps | p90 bps | Zero bid rate | Wide rate | Min move USD/share | % of natural debit | Shadow viable |\n")
	b.WriteString("|---|---|---|---|---:|---:|---:|---:|---:|---:|---:|---|\n")
	value := func(d *money.Decimal) string {
		if d == nil {
			return "—"
		}
		return d.String()
	}
	for _, session := range r.Sessions {
		for _, row := range session.Rows {
			write := func(period string, s risk.TrendStats) {
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %t |\n",
					session.Date, row.Root, row.Bucket, period, s.Samples, value(s.Median), value(s.P90),
					value(s.ZeroBidRate), value(s.WideRate), value(s.MinimumMove), value(s.MovePctDebit), s.ShadowViable)
			}
			write("session", row.Session)
			write("since "+session.WindowStart, row.Rolling)
		}
	}
	return []byte(b.String())
}
