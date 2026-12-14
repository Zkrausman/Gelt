package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"gelt/pkg/ai"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		_, _ = fmt.Fprintln(stderr, "usage: gelt-ai-budget-smoke")
		return 2
	}
	receipt, err := ai.RunSyntheticBudgetSmoke(context.Background())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "gelt-ai-budget-smoke: synthetic offline run failed")
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(receipt); err != nil {
		_, _ = fmt.Fprintln(stderr, "gelt-ai-budget-smoke: could not write sanitized receipt")
		return 1
	}
	return 0
}
