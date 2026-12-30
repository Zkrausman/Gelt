//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const crisisFlag = "-crisis-convexity-screen"

// Reserve even a misplaced screen flag before legacy packet file reads.
func crisisRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == crisisFlag || key == "-"+crisisFlag || key == "-crisis-etf-tape" || key == "--crisis-etf-tape" {
			return true
		}
	}
	return false
}

func crisisScreen(args []string) int {
	if len(args) != 9 || args[0] != crisisFlag {
		return 2
	}
	var crisis, macro, coinbase, alpaca string
	paths := map[string]*string{"-crisis-etf-tape": &crisis, "-etf-tape": &macro, "-coinbase-crypto-tape": &coinbase, "-alpaca-crypto-tape": &alpaca}
	for i := 1; i < len(args); i += 2 {
		dst := paths[args[i]]
		if dst == nil || *dst != "" || args[i+1] == "" {
			return 2
		}
		*dst = args[i+1]
	}
	report, err := barbell500.CrisisConvexityScreen(crisis, macro, coinbase, alpaca)
	if err != nil {
		fmt.Fprintln(os.Stderr, "crisis screen refused invalid Train+Val inputs or replay")
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
