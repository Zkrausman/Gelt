package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"gelt/internal/shadowfleet"
)

func main() {
	var o shadowfleet.Options
	flag.StringVar(&o.Mode, "mode", "replay", "replay or live-forward")
	flag.StringVar(&o.Dir, "state", "", "private state directory")
	flag.StringVar(&o.Manifests, "manifests", "cmd/gelt-shadow-fleet/manifests", "manifest directory")
	flag.StringVar(&o.Tape, "tape", "", "daily JSON or CSV")
	flag.StringVar(&o.SHA256, "sha256", "", "expected replay tape digest")
	flag.Parse()
	logs := os.Stdout
	if o.Mode == "replay" {
		logs = os.Stderr
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	states, err := shadowfleet.Run(ctx, o)
	if err == nil && o.Mode == "replay" {
		err = json.NewEncoder(os.Stdout).Encode(states)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("fleet stopped", "error", err)
		os.Exit(1)
	}
}
