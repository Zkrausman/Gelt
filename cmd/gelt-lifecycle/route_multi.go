package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"

	"gelt/internal/router"
)

var errMultiInput = errors.New("expected standalone -route-multi-sleeve with a local synthetic JSON file")

func routeMultiFile(path string, out io.Writer) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > router.MultiSleeveLimit {
		return errMultiInput
	}
	f, err := os.Open(path) // #nosec G304 -- explicit offline input, bounded regular file only.
	if err != nil {
		return errMultiInput
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) || !actual.Mode().IsRegular() {
		_ = f.Close()
		return errMultiInput
	}
	raw, err := io.ReadAll(io.LimitReader(f, router.MultiSleeveLimit+1))
	if closeErr := f.Close(); err != nil || closeErr != nil || int64(len(raw)) != info.Size() {
		return errMultiInput
	}
	report, err := router.RouteMultiSleeve(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}

// Keep the standalone sequence parser and original oracle authoritative.
// Publish neither result if the companion replay fails.
func sequenceWithExecution(args []string, out io.Writer) error {
	var raw bytes.Buffer
	if err := sequenceAudit(args, &raw); err != nil {
		return err
	}
	var report router.SequenceReport
	if err := json.Unmarshal(raw.Bytes(), &report); err != nil {
		return err
	}
	audit, err := router.AuditExecution(report.Seed, report.Count)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		router.SequenceReport
		Execution router.ExecutionAudit `json:"execution_audit"`
	}{report, audit})
}
