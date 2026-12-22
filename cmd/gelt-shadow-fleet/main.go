package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"syscall"

	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
)

func main() {
	var o shadowfleet.Options
	flag.StringVar(&o.Mode, "mode", "replay", "replay or live-forward")
	flag.StringVar(&o.Dir, "state", "", "private state directory")
	flag.StringVar(&o.Manifests, "manifests", "cmd/gelt-shadow-fleet/manifests", "manifest directory")
	flag.StringVar(&o.Tape, "tape", "", "daily JSON or CSV")
	flag.StringVar(&o.SHA256, "sha256", "", "expected replay tape digest")
	spine := flag.Bool("spine", false, "offline integrated replay of 1-20 paired daily JSON bars with two single-leg manifests")
	summary := flag.Bool("spine-summary", false, "with -spine, print the synthetic replay report instead of the Cobalt view")
	flag.Parse()
	logs := os.Stdout
	if o.Mode == "replay" || *summary {
		logs = os.Stderr
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var states []shadowfleet.State
	var err error
	if *summary && !*spine {
		err = errors.New("-spine-summary requires -spine")
	} else if *spine {
		var result wiring.Result
		result, err = wiring.Replay(ctx, o)
		if err == nil && *summary {
			_, err = os.Stdout.Write(result.Summary)
		} else if err == nil {
			out := httptest.NewRecorder()
			result.Console.ServeHTTP(out, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/state", nil))
			if out.Code != http.StatusOK || !json.Valid(out.Body.Bytes()) {
				err = errors.New("invalid Cobalt snapshot")
			} else {
				_, err = io.Copy(os.Stdout, out.Body)
			}
		}
	} else {
		states, err = shadowfleet.Run(ctx, o)
	}
	if err == nil && !*spine && o.Mode == "replay" {
		err = json.NewEncoder(os.Stdout).Encode(states)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("fleet stopped", "error", err)
		os.Exit(1)
	}
}
