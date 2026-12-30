//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const weeklyFlag = "-weekly-cadence-screen"

// Reject malformed screen invocations before any legacy packet reads.
func weeklyRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == weeklyFlag || key == "-"+weeklyFlag {
			return true
		}
	}
	return false
}

func weeklyCadence(args []string) int {
	if len(args) != 7 || args[0] != weeklyFlag {
		return 2
	}
	var etf, cb, ap string
	paths := map[string]*string{"-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for i := 1; i < len(args); i += 2 {
		dst := paths[args[i]]
		if dst == nil || *dst != "" || args[i+1] == "" {
			return 2
		}
		*dst = args[i+1]
	}
	report, err := barbell500.WeeklyCadenceScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "weekly cadence refused invalid Train+Val inputs or replay")
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
