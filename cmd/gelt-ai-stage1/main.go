// Command gelt-ai-stage1 performs only the bounded Responses connectivity
// check. It has no access to the trading engine or account/order routes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"gelt/internal/aistage1"
)

func run(ctx context.Context, stdout, stderr io.Writer, args []string) int {
	result := aistage1.Result{Status: "disabled"}
	var err error
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--check-offline":
		result, err = aistage1.CheckOffline()
	case len(args) == 1 && args[0] == "--provider-smoke":
		result, err = aistage1.Run(ctx)
	case len(args) == 1 && args[0] == "--prepare-ledger":
		result, err = aistage1.Prepare(ctx)
	default:
		_, _ = fmt.Fprintln(stderr, "usage: gelt-ai-stage1 [--check-offline | --provider-smoke | --prepare-ledger]")
		return 2
	}
	if json.NewEncoder(stdout).Encode(result) != nil {
		_, _ = fmt.Fprintln(stderr, "Stage 1 receipt unavailable")
		return 1
	}
	if errors.Is(err, aistage1.ErrDisabled) {
		_, _ = fmt.Fprintln(stderr, "Stage 1 operation disabled in this release")
		return 2
	}
	if err != nil {
		return 1
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Stdout, os.Stderr, os.Args[1:])
	stop()
	os.Exit(code)
}
