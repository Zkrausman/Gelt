package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsCompareOp = "compare-options-strategies"

func (req *optionsRequest) parseComparison(values map[string]string) bool {
	req.termsFile, req.compareOut = values["contract-terms-file"], values["out"]
	for _, path := range []string{req.termsFile, req.compareOut} {
		if path != "" && (!filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == req.dir) {
			return false
		}
	}
	if req.compareOut != "" && (req.compareOut == req.observed || req.compareOut == req.termsFile) {
		return false
	}
	return optionPrice.MatchString(values["cash"]) && optionPrice.MatchString(values["fee"]) &&
		(values["spot"] == "" || optionPrice.MatchString(values["spot"])) &&
		strconv.Itoa(req.closeDTE) == values["close-dte"] && req.parseRolling(values) &&
		(values["cooldown-sessions"] == "" || strconv.Itoa(req.cooldownSessions) == values["cooldown-sessions"])
}

func compareOptionsStrategies(args []string, out io.Writer) error {
	// This switch belongs only to compare. Keep the shared replay flag
	// grammar and the default JSON encoding intact.
	var filtered []string
	selectVertical := false
	for _, arg := range args {
		if arg == "-select-vertical" || arg == "--select-vertical" {
			if selectVertical {
				return errOperator
			}
			selectVertical = true
			continue
		}
		filtered = append(filtered, arg)
	}
	req, err := parseOptionsRequest(filtered, optionsCompareOp)
	if err != nil {
		return err
	}
	if selectVertical && req.termsFile == "" {
		return errOperator
	}
	var terms options.ContractTerms
	if req.termsFile != "" {
		terms, err = req.contractTerms()
		if err != nil {
			return errSnapshot
		}
	}
	records, err := loadOptionsSnapshots(req.dir, req.observed)
	if err != nil {
		return errSnapshot
	}
	var report options.VerticalComparison
	if selectVertical {
		report, err = terms.CompareWithSelector(records, req.spots, req.roots, req.cash, req.fee, req.closeDTE, req.cooldownSessions)
	} else {
		report.StrategyComparison, err = terms.CompareStrategies(records, req.spots, req.roots, req.cash, req.fee, req.closeDTE, req.cooldownSessions)
	}
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	if req.compareOut != "" && publishComparison(req.compareOut, data) != nil {
		return errSnapshot
	}
	_, err = out.Write(data)
	return err
}

// Replace only a canonical private comparison, never another operator's
// output. commitAudit rechecks target, staging file and directory identity.
func priorComparison(root *os.Root, name string) (os.FileInfo, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errSnapshot
	}
	data, err := readPrivate(root, name, forwardLimit)
	var report options.VerticalComparison
	if err != nil || json.Unmarshal(data, &report) != nil || !report.Tier3Locked ||
		report.Route != "ROUTE_SHADOW_ONLY" || report.Qualification != "NOT_QUALIFIED" ||
		report.Feed != "indicative" || report.Disclaimer != "Indicative != OPRA" ||
		report.OptionsLiveUnlockUSD != "2500.00" || len(report.Observations) < 2 || len(report.FeeStress) != 3 {
		return nil, errSnapshot
	}
	if s := report.Selector; s != nil && (report.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" ||
		s.MaxDragBPS != 150 || s.Cap.Sign() <= 0 || s.Cap.Cmp(money.Int(75)) > 0 || len(s.Selections) != 3) {
		return nil, errSnapshot
	}
	canonical, err := json.Marshal(report)
	if err != nil || !bytes.Equal(data, append(canonical, '\n')) || !auditUnchanged(root, name, info) {
		return nil, errSnapshot
	}
	return info, nil
}

func publishComparison(path string, data []byte) error {
	parent, name := filepath.Dir(path), filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || name == "HEAD" ||
		strings.HasPrefix(name, ".") || snapshotName.MatchString(name) ||
		strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT-") || strings.Contains(path, "/gelt-datalake/") {
		return errSnapshot
	}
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
	prior, err := priorComparison(root, name)
	if err != nil {
		return errSnapshot
	}
	update := forwardUpdate{name: name, data: data}
	defer func() {
		if update.tmp != "" {
			_ = root.Remove(update.tmp)
		}
	}()
	if update.stage(root) != nil || commitAudit(root, parent, dir, &update, prior) != nil {
		return errSnapshot
	}
	return nil
}
