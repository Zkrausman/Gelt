//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gelt/internal/barbell500"
)

const compressionFlag = "-crypto-compression-screen"

// Intercept misplaced or malformed selectors before the legacy packet reader.
func compressionRequested(args []string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == compressionFlag || key == "-"+compressionFlag {
			return true
		}
	}
	return false
}

func cryptoCompression(args []string) int {
	if len(args) != 7 || args[0] != compressionFlag {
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
	report, err := barbell500.CryptoCompressionScreen(etf, cb, ap)
	if err != nil {
		fmt.Fprintln(os.Stderr, "crypto compression refused Train+Val inputs or replay:", err)
		return 2
	}
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		return 2
	}
	return 0
}
