package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

func plateau(op string, args []string) int {
	var etf, cb, ap string
	paths := map[string]*string{"-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for len(args) >= 2 {
		dst := paths[args[0]]
		if dst == nil || *dst != "" || strings.TrimSpace(args[1]) == "" || strings.HasPrefix(args[1], "-") {
			break
		}
		*dst, args = args[1], args[2:]
	}
	if len(args) != 0 || etf == "" || cb == "" || ap == "" {
		fmt.Fprintf(os.Stderr, "usage: gelt-qualify %s -etf-tape ETF -coinbase-crypto-tape CB -alpaca-crypto-tape AP\n", op)
		return 2
	}
	var report any
	var err error
	if op == "-plateau-signedvar" {
		report, err = barbell500.PlateauSignedVar(etf, cb, ap)
	} else {
		report, err = barbell500.Plateau120d(etf, cb, ap)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
