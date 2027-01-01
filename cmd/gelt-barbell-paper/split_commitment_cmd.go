package main

import (
	"encoding/json"
	"errors"
	"io"

	"gelt/internal/barbellpaper"
)

func splitCommitment(args []string, out io.Writer) error {
	if len(args) != 2 {
		return errArgs
	}
	raw, err := readQuotes(args[1])
	if err != nil {
		return errArgs
	}
	report, err := barbellpaper.AdjustSplitCommitment(raw)
	if err != nil {
		return errArgs
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Status == barbellpaper.SplitHold {
		return errors.New(barbellpaper.SplitHold)
	}
	return nil
}
