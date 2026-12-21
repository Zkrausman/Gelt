// Command daily is the BTC-only subprocess for the offline paper comparison.
// It has no qualification or ranking authority.
package main

import (
	"encoding/json"
	"io"
	"os"

	"gelt/pkg/backtest"
	"gelt/pkg/strategies"
)

func main() {
	var request struct {
		Packet json.RawMessage
		Bars   []backtest.DailyPrice
		Slip   int
	}
	input := json.NewDecoder(os.Stdin)
	input.DisallowUnknownFields()
	if input.Decode(&request) != nil || input.Decode(new(any)) != io.EOF {
		os.Exit(1)
	}
	rule, err := strategies.CompileDaily(request.Packet)
	if err != nil {
		os.Exit(1)
	}
	path, _, err := backtest.ReplayDaily(rule, request.Bars, 152, request.Slip)
	if err != nil || json.NewEncoder(os.Stdout).Encode(path) != nil {
		os.Exit(1)
	}
}
