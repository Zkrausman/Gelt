//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const shyFlag = "-shy-carry-screen"

// Reserve misplaced screen flags before legacy positional file reads.
func shyRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == shyFlag || key == "-"+shyFlag {
			return true
		}
	}
	return false
}

func shyCarryScreen(args []string) int {
	if len(args) != 9 || args[0] != shyFlag {
		return 2
	}
	var crisis, macro, cb, ap string
	paths := map[string]*string{"-crisis-etf-tape": &crisis, "-etf-tape": &macro, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for i := 1; i < len(args); i += 2 {
		dst := paths[args[i]]
		if dst == nil || *dst != "" || args[i+1] == "" {
			return 2
		}
		*dst = args[i+1]
	}
	report, err := barbell500.ShyCarryScreen(crisis, macro, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "SHY carry refused invalid Train+Val inputs or replay")
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
