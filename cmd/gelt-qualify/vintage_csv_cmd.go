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
	raw, err := io.ReadAll(in)
	if err != nil {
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
