package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
	risk "gelt/pkg/options"
)

type calibrationExport struct {
	Schema               string                             `json:"schema"`
	Tier3Locked          bool                               `json:"tier3_locked"`
	Route                string                             `json:"route"`
	OptionsLiveUnlockUSD string                             `json:"options_live_unlock_usd"`
	Feed                 string                             `json:"feed"`
	Disclaimer           string                             `json:"disclaimer"`
	Qualification        string                             `json:"qualification"`
	ContractTermsStatus  string                             `json:"contract_terms_status"`
	CloseDTE             int                                `json:"close_dte"`
	AuditSHA256          string                             `json:"audit_sha256"`
	InputSHA256          string                             `json:"input_sha256"`
	Roots                map[string]*risk.SpreadCalibration `json:"roots"`
}

func validCalibrationOutput(values map[string]string) bool {
	path, dir := values["calibration-out"], values["dir"]
	if values["out"] != "" || !forwardLedgerPath(dir) || !forwardLedgerPath(path) ||
		!strings.HasSuffix(path, ".json") || snapshotName.MatchString(filepath.Base(path)) ||
		filepath.Base(path) == "options.audit.json" || filepath.Base(path) == "options.ledger.json" ||
		path == dir || strings.HasPrefix(path, dir+"/") {
		return false
	}
	for _, file := range []string{values["observed-at-file"], values["contract-terms-file"]} {
		if file != "" && (!forwardLedgerPath(file) || file == path || strings.HasPrefix(file, dir+"/")) {
			return false
		}
	}
	return true
}

// AuditCorpus has already authenticated every byte, symbol, price and
// clock. Work from the same immutable slices, never reopen the directory.
func calibrationBytes(records []options.Snapshot, a options.CorpusAudit, audit []byte) ([]byte, error) {
	c := calibrationExport{
		Schema: "gelt.options.calibration.v1", Tier3Locked: a.Tier3Locked, Route: a.Route,
		OptionsLiveUnlockUSD: a.OptionsLiveUnlockUSD, Feed: a.Feed, Disclaimer: a.Disclaimer,
		Qualification: a.Qualification, ContractTermsStatus: a.ContractTermsStatus, CloseDTE: a.CloseDTE,
		AuditSHA256: fmt.Sprintf("%x", sha256.Sum256(audit)),
		Roots:       map[string]*risk.SpreadCalibration{"SPY": {}, "QQQ": {}, "IBIT": {}},
	}
	hash := sha256.New()
	for _, record := range records {
		if _, err := fmt.Fprintf(hash, "%s=%s\n", record.Name, record.At.Format(time.RFC3339Nano)); err != nil {
			return nil, err
		}
		if err := c.observe(record); err != nil {
			return nil, err
		}
	}
	c.InputSHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	for _, root := range c.Roots {
		root.Summarize()
	}
	raw, err := json.Marshal(c)
	return append(raw, '\n'), err
}

func (c *calibrationExport) observe(record options.Snapshot) error {
	var chain chainRecord
	if json.Unmarshal(record.Data, &chain) != nil {
		return errSnapshot
	}
	limits := options.DefaultSpreadLimits()
	day := record.At.Truncate(24 * time.Hour)
	var current options.Contract
	var rows []risk.CalibrationQuote
	flush := func() {
		if len(rows) != 0 {
			dte := int(current.Expiry.Sub(day) / (24 * time.Hour))
			c.Roots[current.Root].ObserveChain(rows, current.Right == "P", dte, c.CloseDTE, limits.Percent, limits.Width)
			rows = rows[:0]
		}
	}
	for _, q := range chain.Quotes {
		quoted, err := time.Parse(time.RFC3339Nano, q.Timestamp)
		if err != nil || quoted.After(record.At) {
			return errSnapshot
		}
		if quoted.Before(day) || record.At.Sub(quoted) > 15*time.Minute {
			continue
		}
		contract, err := options.ParseOCC(q.Symbol)
		bid, be := money.Parse(q.Bid)
		ask, ae := money.Parse(q.Ask)
		if err != nil || be != nil || ae != nil || c.Roots[contract.Root] == nil {
			return errSnapshot
		}
		if current.Root != contract.Root || current.Expiry != contract.Expiry || current.Right != contract.Right {
			flush()
			current = contract
		}
		rows = append(rows, risk.CalibrationQuote{Strike: contract.Strike, Bid: bid, Ask: ask})
	}
	flush()
	return nil
}
