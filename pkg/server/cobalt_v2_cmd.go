//go:build ignore

// Run from the repository root with go run pkg/server/cobalt_v2_cmd.go.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"gelt/pkg/server"
)

func main() {
	var paths server.CobaltFiles
	port := flag.Int("port", 8086, "loopback port")
	flag.StringVar(&paths.Fleet, "fleet", "", "fleet.forward.json or fleet.export.json")
	flag.StringVar(&paths.Lifecycle, "lifecycle", "", "lifecycle snapshot")
	flag.StringVar(&paths.Funnel, "funnel", "", "research funnel export")
	flag.StringVar(&paths.Audit, "audit", "", "notification audit JSONL")
	flag.StringVar(&paths.Observer, "observer", "", "saved observer status")
	flag.StringVar(&paths.Benchmark, "benchmark", "", "historical benchmark leaderboard")
	flag.StringVar(&paths.Diagnostics, "diagnostics", "", "optional Cobalt strategy diagnostics v1 snapshot")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Cobalt read-only console")
		flag.PrintDefaults()
		fmt.Fprintln(flag.CommandLine.Output(), "Optional absolute receipt paths (0600 files in a 0700 directory): GELT_COBALT_BARBELL_FORWARD (fixed) and GELT_COBALT_BARBELL_INVVOL (bounded inverse volatility).")
	}
	flag.Parse()
	s := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", *port), Handler: server.NewCobaltConsole(paths), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	logger.Info("Cobalt read-only console", "address", s.Addr)
	if err := s.ListenAndServe(); err != nil {
		logger.Error("Cobalt server stopped", "error", err)
		os.Exit(1)
	}
}
