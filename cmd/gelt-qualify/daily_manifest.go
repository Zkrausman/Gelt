//go:build legacy_batches

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
)

// Intercept malformed invocations before legacy packet dispatch. Recognition
// is intentionally broader than the exact spelling accepted by the runner.
func dailyRequested(args []string, flags ...string) bool {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		for _, flag := range flags {
			if key == flag || key == "-"+flag {
				return true
			}
		}
	}
	return false
}

func runDailyManifest[T any](args []string, flag string, batch int,
	screen func(string, string, string) (T, error), write func(io.Writer, T, bool) error) int {
	markdown := len(args) == 8 && args[7] == "-markdown"
	if markdown {
		args = args[:7]
	}
	if len(args) != 7 || args[0] != flag {
		return 2
	}
	var etf, cb, ap string
	paths := map[string]*string{"-etf-tape": &etf, "-coinbase-crypto-tape": &cb, "-alpaca-crypto-tape": &ap}
	for k := 1; k < len(args); k += 2 {
		dst := paths[args[k]]
		if dst == nil || *dst != "" || args[k+1] == "" {
			return 2
		}
		*dst = args[k+1]
	}
	report, err := screen(etf, cb, ap)
	if err == nil && write(os.Stdout, report, markdown) == nil {
		return 0
	}
	// Only the plateau command reports an output failure on stderr.
	if batch == 47 {
		fmt.Fprintln(os.Stderr, "Batch 47 refused input, replay or output")
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "Batch %d refused input or replay\n", batch)
	}
	return 2
}

func writeDailyReceipt[T any](w io.Writer, report T, markdown bool, render func(io.Writer, T) error) error {
	if markdown {
		return render(w, report)
	}
	return json.NewEncoder(w).Encode(report)
}

// Calmar is always the final value and is undefined at zero drawdown.
func dailyMetrics(batch int, calmar *string, values ...string) ([]string, error) {
	if calmar != nil {
		values = append(values, *calmar)
	}
	for i, s := range values {
		v, ok := new(big.Rat).SetString(s)
		if !ok {
			return nil, fmt.Errorf("invalid Batch %d metric", batch)
		}
		values[i] = v.FloatString(6)
	}
	if calmar == nil {
		values = append(values, "—")
	}
	return values, nil
}
