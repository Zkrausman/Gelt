package main

import (
	"encoding/json"
	"errors"
	"io"

	"gelt/internal/barbellpaper"
)

func auditPresubmit(args []string, out io.Writer) error {
	if len(args) != 2 {
		return errArgs
	}
	raw, err := readQuotes(args[1])
	if err != nil {
		return errArgs
	}
	report, err := barbellpaper.AuditPresubmit(raw)
	if err != nil {
		return errArgs
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Verdict != barbellpaper.ApproveDryRun {
		return errors.New("pre-submit dry run refused")
	}
	return nil
}
