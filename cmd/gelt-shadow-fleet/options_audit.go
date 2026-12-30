package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"gelt/internal/options"
)

const optionsAuditOp = "audit-options-corpus"

func auditOptionsCorpus(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsAuditOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "out", "calibration-out", "observed-at-file", "contract-terms-file", "close-dte"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 ||
		values["op"] != optionsAuditOp || values["dir"] == "" {
		return errOperator
	}
	calibration := values["calibration-out"]
	if calibration != "" && !validCalibrationOutput(values) {
		return errOperator
	}
	closeDTE := 2
	if raw := values["close-dte"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || strconv.Itoa(n) != raw || n < 2 || n >= 45 {
			return errOperator
		}
		closeDTE = n
	}
	var terms options.ContractTerms
	if path := values["contract-terms-file"]; path != "" {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return errOperator
		}
		var err error
		terms, err = (optionsRequest{termsFile: path}).contractTerms()
		if err != nil {
			return errSnapshot
		}
	}
	records, err := readSortedOptionsSeries(values["dir"], values["observed-at-file"], 1)
	if err != nil {
		return errSnapshot
	}
	report, err := terms.AuditCorpus(records, closeDTE)
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	if calibration != "" {
		// Cobalt accepts only the original byte-canonical audit. Publish
		// the bound companion separately, with atomic no-replace semantics.
		data, err = calibrationBytes(records, report, data)
		if err != nil || publishViability(calibration, data) != nil {
			return errSnapshot
		}
	} else if path := values["out"]; path != "" {
		if path == values["observed-at-file"] || path == values["contract-terms-file"] ||
			filepath.Dir(path) == values["dir"] || publishAudit(path, data) != nil {
			return errSnapshot
		}
	}
	_, err = out.Write(data)
	return err
}

// Only replace a prior canonical audit. Refuse unrelated private files,
// including other operators' receipts, even in a shared output directory.
func priorAudit(root *os.Root, name string) (os.FileInfo, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errSnapshot
	}
	data, err := readPrivate(root, name, forwardLimit)
	var report options.CorpusAudit
	if err != nil || json.Unmarshal(data, &report) != nil || !report.Tier3Locked ||
		report.Route != "ROUTE_SHADOW_ONLY" || report.Qualification != "NOT_QUALIFIED" ||
		report.Feed != "indicative" || report.Disclaimer != "Indicative != OPRA" ||
		report.OptionsLiveUnlockUSD != "2500.00" || report.Roots["SPY"] == nil ||
		report.Roots["QQQ"] == nil || report.Roots["IBIT"] == nil {
		return nil, errSnapshot
	}
	canonical, err := json.Marshal(report)
	if err != nil || !bytes.Equal(data, append(canonical, '\n')) || !auditUnchanged(root, name, info) {
		return nil, errSnapshot
	}
	return info, nil
}

// Compare inode and change time, including same-length in-place writes.
func auditUnchanged(root *os.Root, name string, before os.FileInfo) bool {
	after, err := root.Lstat(name)
	if before == nil {
		return errors.Is(err, os.ErrNotExist)
	}
	return err == nil && os.SameFile(before, after) && before.Size() == after.Size() &&
		before.Sys().(*syscall.Stat_t).Ctim == after.Sys().(*syscall.Stat_t).Ctim
}

func publishAudit(path string, data []byte) error {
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
	prior, err := priorAudit(root, name)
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

func commitAudit(root *os.Root, parent string, dir *os.File, update *forwardUpdate, prior os.FileInfo) error {
	// Pin the directory after staging changes its ctime, then walk the
	// original absolute path again before publishing through the locked fd.
	locked, err := dir.Stat()
	if err != nil {
		return errSnapshot
	}
	staged, err := root.Lstat(update.tmp)
	if err != nil {
		return errSnapshot
	}
	raw, err := readPrivate(root, update.tmp, forwardLimit)
	if err != nil || !bytes.Equal(raw, update.data) {
		return errSnapshot
	}
	current, err := etfPrivateRoot(parent)
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = current.Close() }()
	if !auditUnchanged(current, update.tmp, staged) ||
		!auditUnchanged(current, update.name, prior) || !auditUnchanged(current, ".", locked) ||
		commitForward(dir, update.tmp, update.name, prior == nil) != nil {
		return errSnapshot
	}
	update.tmp = ""
	return dir.Sync()
}
