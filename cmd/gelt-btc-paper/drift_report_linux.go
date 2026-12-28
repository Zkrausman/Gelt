//go:build gelt_btc_paper

package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"gelt/internal/money"
	"gelt/internal/observer"
)

const (
	driftCommand   = "--audit-paper-drift"
	driftFileLimit = 4 << 20
)

var errDriftInput = errors.New("expected distinct regular JSONL files and optional positive threshold")

func driftFile(path string) ([]byte, os.FileInfo, error) {
	name := filepath.Base(path)
	if !strings.HasSuffix(name, ".jsonl") || strings.HasPrefix(name, ".") {
		return nil, nil, errDriftInput
	}
	// Only explicit local reports. Never follow a final symlink or wait for
	// a pipe (in particular the manual and order modes' credential input).
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0) // #nosec G304 G703 -- operator-selected, read-only JSONL input.
	if err != nil {
		return nil, nil, errDriftInput
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > driftFileLimit {
		return nil, nil, errDriftInput
	}
	data, err := io.ReadAll(io.LimitReader(f, driftFileLimit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, nil, errDriftInput
	}
	return data, info, nil
}

func driftAudit(args []string) (observer.DriftAudit, error) {
	invalid := observer.DriftAudit{FailClosed: true, Reason: errDriftInput.Error()}
	if len(args) != 2 && len(args) != 3 {
		return invalid, errDriftInput
	}
	var threshold money.Decimal
	if len(args) == 3 {
		var err error
		threshold, err = money.Parse(args[2])
		if err != nil || threshold.Sign() <= 0 {
			return invalid, errDriftInput
		}
	}
	shadow, a, err := driftFile(args[0])
	if err != nil {
		return invalid, err
	}
	paper, b, err := driftFile(args[1])
	if err != nil || os.SameFile(a, b) {
		return invalid, errDriftInput
	}
	return observer.CompareShadowVsPaperFills(shadow, paper, threshold)
}

func driftReport(args []string, out io.Writer) error {
	report, err := driftAudit(args)
	if writeErr := json.NewEncoder(out).Encode(report); writeErr != nil {
		return writeErr
	}
	return err
}
