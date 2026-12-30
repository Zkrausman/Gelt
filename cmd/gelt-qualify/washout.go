//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"

	"gelt/internal/barbell500"
)

func washoutScreen(args []string) int {
	var etf, cb, ap string
	paths := map[string]*string{"-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for len(args) >= 2 {
		dst := paths[args[0]]
		if dst == nil || *dst != "" || args[1] == "" {
			break
		}
		*dst, args = args[1], args[2:]
	}
	if len(args) != 0 || etf == "" || cb == "" || ap == "" {
		fmt.Fprintln(os.Stderr, "usage: gelt-qualify -crypto-washout-screen -etf-tape ETF -coinbase-crypto-tape CB -alpaca-crypto-tape AP")
		return 2
	}
	report, err := barbell500.CryptoWashoutScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
