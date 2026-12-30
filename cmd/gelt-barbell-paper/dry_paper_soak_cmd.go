package main

import (
	"encoding/json"
	"io"

	"gelt/internal/barbellpaper"
)

func soakDryPaper(args []string, out io.Writer) error {
	if len(args) != 2 || args[1] != "--dry-run=true" {
		return errArgs
	}
	report, err := barbellpaper.SoakDryPaper()
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
