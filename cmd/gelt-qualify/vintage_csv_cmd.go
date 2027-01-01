package main

import (
	"encoding/json"
	"io"

	"gelt/pkg/data"
)

const vintageCSVFlag = "-audit-vintage-csv"

// Only stdin supplies bytes. Never echo an argument, input or I/O error.
func vintageCSV(args []string, in io.Reader, out io.Writer) int {
	if len(args) != 1 || args[0] != vintageCSVFlag {
		return 2
	}
	const maxBytes = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(in, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return 2
	}
	receipt := data.AuditVintageCSV(raw)
	if json.NewEncoder(out).Encode(receipt) != nil {
		return 2
	}
	if !receipt.Accepted {
		return 1
	}
	return 0
}
