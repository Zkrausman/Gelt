package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
)

func main() {
	if operatorRequested(os.Args[1:]) {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
		if err := operator(os.Args[1:], os.Stdout); err != nil {
			slog.Error("offline operator stopped", "error", err)
			os.Exit(1)
		}
		return
	}

	flag.Usage = func() {
		flag.PrintDefaults()
		_, _ = os.Stderr.WriteString("Offline: -op status|verify-invariants|digest|dossier [--json] (see docs/specs/FLEET-571.md)\n")
	}
	var o shadowfleet.Options
	flag.StringVar(&o.Mode, "mode", "replay", "replay or live-forward")
	flag.StringVar(&o.Dir, "state", "", "private state directory")
	flag.StringVar(&o.Manifests, "manifests", "cmd/gelt-shadow-fleet/manifests", "manifest directory")
	flag.StringVar(&o.Tape, "tape", "", "local tape (forward spine requires a JSON array of completed fixture frames)")
	flag.StringVar(&o.SHA256, "sha256", "", "expected replay tape digest")
	spine := flag.Bool("spine", false, "offline integrated replay or incremental simulated forward ticks")
	paper := flag.Bool("paper", false, "reserved for mock Paper sleeves with -mode live-forward -spine (activation locked)")
	summary := flag.Bool("spine-summary", false, "with -spine, print the synthetic replay report instead of the Cobalt view")
	flag.Parse()
	logs := os.Stdout
	if o.Mode == "replay" || *spine || *summary {
		logs = os.Stderr
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var states []shadowfleet.State
	var err error
	// The legacy feed must not run if parsing stopped early, consumed the
	// opt-in as another flag's value, or a duplicate flag masked the opt-in.
	requested := false
	for _, arg := range os.Args[1:] {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-paper" || name == "--paper" {
			requested = true
		}
	}
	if requested && (!*paper || !*spine || o.Mode != "live-forward") {
		err = wiring.ErrPaperDisabled
	} else if *summary && !*spine {
		err = errors.New("-spine-summary requires -spine")
	} else if *spine {
		var result wiring.Result
		if o.Mode == "live-forward" {
			explicit := false
			flag.Visit(func(f *flag.Flag) {
				if f.Name == "manifests" {
					explicit = true
				}
			})
			if !explicit || *summary || flag.NArg() != 0 {
				err = errors.New("simulated forward spine requires explicit -manifests and does not accept replay summaries or positional arguments")
			} else if *paper {
				result, err = wiring.ForwardPaper(ctx, o, nil)
			} else {
				result, err = wiring.Forward(ctx, o)
			}
		} else {
			result, err = wiring.Replay(ctx, o)
		}
		if err == nil && *summary {
			_, err = os.Stdout.Write(result.Summary)
		} else if err == nil {
			var snapshot []byte
			snapshot, err = cobaltSnapshot(ctx, result)
			if err == nil {
				_, err = os.Stdout.Write(snapshot)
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

func cobaltSnapshot(ctx context.Context, result wiring.Result) ([]byte, error) {
	out := httptest.NewRecorder()
	result.Console.ServeHTTP(out, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/state", nil))
	if out.Code != http.StatusOK || !json.Valid(out.Body.Bytes()) {
		return nil, errors.New("invalid Cobalt snapshot")
	}
	return out.Body.Bytes(), nil
}
