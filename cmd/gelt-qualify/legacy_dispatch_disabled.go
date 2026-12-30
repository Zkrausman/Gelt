//go:build !legacy_batches

package main

import (
	"fmt"
	"os"
	"strings"
)

const legacyBatchTags = ""

func dispatchLegacy(args []string) (int, bool) {
	for i, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		// The old selectors reserved double-dash and assignment forms too.
		if strings.HasPrefix(key, "--") {
			key = key[1:]
		}
		switch key {
		case "-batch45-efficiency-veto", "-plateau", "-batch46-dd-scale",
			"-batch48-rank-buffer", "-batch49-crypto-deadband", "-batch50-washout",
			"-crypto-sizing-screen", "-veto-crisis-overlay-screen", "-crypto-compression-screen",
			"-weekly-cadence-screen", "-shy-carry-screen", "-crisis-convexity-screen",
			"-crisis-etf-tape", "-op":
		case "-crypto-washout-screen", "-capped-core-ablation", "-voltarget-stress",
			"-plateau-120d", "-plateau-signedvar", "-plateau-conjunction":
			// These only selected a command in first position. Elsewhere
			// they can be filenames in a dossier or packet invocation.
			if i != 0 {
				continue
			}
		default:
			if arg != "replay-combined-overlay" {
				continue
			}
		}
		fmt.Fprintln(os.Stderr, "gelt-qualify: legacy batch unavailable; rebuild with -tags legacy_batches")
		return 2, true
	}
	return 0, false
}
