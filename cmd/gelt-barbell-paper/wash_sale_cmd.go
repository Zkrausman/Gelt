package main

import (
	"encoding/json"
	"io"

	"gelt/internal/barbellpaper"
)

func auditWashSales(args []string, out io.Writer) error {
	if len(args) != 2 {
		return errArgs
	}
	raw, err := readQuotes(args[1])
	if err != nil {
		return errArgs
	}
	report, err := barbellpaper.AuditWashSales(raw)
	if err != nil {
		return errArgs
	}
	return json.NewEncoder(out).Encode(report)
}
