//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const overlayOp = "replay-combined-overlay"

// Reserve misplaced operation flags before legacy positional file reads.
func overlayRequested(args []string) bool {
	for _, s := range args {
		key, _, _ := strings.Cut(s, "=")
		if key == "-op" || key == "--op" || s == overlayOp {
			return true
		}
	}
	return false
}

func combinedOverlay(args []string) int {
	if len(args) != 10 || args[0] != "-op" || args[1] != overlayOp {
		return 2
	}
	var crisis, macro, cb, ap string
	paths := map[string]*string{"-crisis-etf-tape": &crisis, "-etf-tape": &macro, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for i := 2; i < len(args); i += 2 {
		dst := paths[args[i]]
		if dst == nil || *dst != "" || args[i+1] == "" {
			return 2
		}
		*dst = args[i+1]
	}
	report, err := barbell500.CombinedOverlay(crisis, macro, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "combined overlay refused invalid Train+Val inputs or replay")
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
