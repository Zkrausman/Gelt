// Command gelt-lifecycle evaluates an offline fleet export once.
package main

import (
	"flag"
	"log/slog"
	"os"
	"time"

	"gelt/internal/lifecycle"
)

func run(args []string) (int, error) {
	flags := flag.NewFlagSet("gelt-lifecycle", flag.ContinueOnError)
	policy := flags.String("policy", "", "lifecycle.policy.v1 JSON")
	fleet := flags.String("fleet", "", "shadow fleet export")
	evidence := flags.String("evidence", "", "optional per-bar evidence JSON array")
	state := flags.String("state", "", "private offline output directory")
	asof := flags.String("as-of", "", "required RFC3339 simulation clock")
	if err := flags.Parse(args); err != nil {
		return 0, err
	}
	at, err := time.Parse(time.RFC3339, *asof)
	if err != nil {
		return 0, err
	}
	p, err := os.ReadFile(*policy)
	if err != nil {
		return 0, err
	}
	f, err := os.ReadFile(*fleet)
	if err != nil {
		return 0, err
	}
	var extra []byte
	if *evidence != "" {
		extra, err = os.ReadFile(*evidence)
		if err != nil {
			return 0, err
		}
	}
	return lifecycle.Run(*state, p, f, extra, at)
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	n, err := run(os.Args[1:])
	if err != nil {
		log.Error("offline lifecycle failed", "error", err)
		os.Exit(1)
	}
	log.Info("offline lifecycle evaluated", "new_receipts", n)
}
