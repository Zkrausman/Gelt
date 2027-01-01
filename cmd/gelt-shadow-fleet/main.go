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
	"slices"
	"strings"
	"syscall"
	"time"

	"gelt/internal/buildinfo"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
)

// Recognize watch-file before legacy parsing can consume it as a value.
func watchRequested(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-watch-file" || name == "--watch-file" {
			return true
		}
	}
	return false
}

// Keep collection flags separate from the read-only digest.
func watchedOptions(args []string, out io.Writer, tr http.RoundTripper, now time.Time) error {
	fs := flag.NewFlagSet("collect-options", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"op", "out", "env-file", "watch-file"} {
		fs.Func(name, "", func(v string) error {
			if _, seen := values[name]; seen || strings.HasPrefix(v, "-") || v == "" && name != "watch-file" {
				return errOperator
			}
			values[name] = v
			return nil
		})
	}
	fs.Bool("json", false, "compact JSON")
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != "collect-options" || values["out"] == "" {
		return errOperator
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return collectWatchedOptions(ctx, values["out"], values["env-file"], values["watch-file"], out, tr, now.UTC())
}

func main() {
	if buildinfo.PrintVersion("gelt-shadow-fleet") {
		return
	}
	alertAudit := len(os.Args) > 1 && os.Args[1] == alertAuditOp
	quoteAudit := len(os.Args) > 1 && os.Args[1] == quoteGuardOp
	trend := len(os.Args) > 1 && os.Args[1] == calibrationTrendOp
	roll := len(os.Args) > 1 && os.Args[1] == rollViabilityOp
	watch := watchRequested(os.Args[1:])
	journal := journalRequested(os.Args[1:])
	expanded := len(os.Args) > 1 && os.Args[1] == expandedOp || requestedOptionsOp(os.Args[1:], expandedOp)
	if alertAudit || quoteAudit || roll || trend || journal || expanded || watch || operatorRequested(os.Args[1:]) {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
		var err error
		switch {
		case alertAudit:
			err = auditAlerts(os.Args[2:], os.Stdout)
		case quoteAudit:
			err = auditQuotes(os.Args[2:], os.Stdout)
		case roll:
			err = optionsRollViability(os.Args[2:], os.Stdout)
		case trend:
			err = optionsCalibrationTrend(os.Args[2:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsAssignmentOp):
			err = auditOptionsAssignment(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsPortfolioGuardOp):
			err = optionsPortfolioGuard(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsVerticalBenchOp):
			err = optionsDebitCreditBench(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsRollBenchOp):
			err = optionsRollBench(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsShadowGateOp):
			err = optionsShadowGate(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsLiquidityCalibrationOp):
			err = optionsLiquidityCalibration(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], optionsForwardStressOp):
			err = optionsForwardStress(os.Args[1:], os.Stdout)
		case journal:
			err = verifyJournal(os.Args[1:], os.Stdout)
		case expanded:
			err = simulateExpanded(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], gics11Op):
			err = simulateGICS11(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], barbellLifecycleOp):
			err = evalBarbellLifecycle(os.Args[1:], os.Stdout, time.Now().UTC())
		case requestedOptionsOp(os.Args[1:], optionsAuditOp):
			err = auditOptionsCorpus(os.Args[1:], os.Stdout)
		case requestedOptionsOp(os.Args[1:], "daily-digest"):
			err = dailyDigest(os.Args[1:], os.Stdout, time.Now().UTC())
		case requestedOptionsOp(os.Args[1:], barbellForwardOp):
			err = simulateBarbellForward(os.Args[1:], os.Stdout, time.Now().UTC())
		case barbellBenchRequested(os.Args[1:]):
			err = replayBarbellBench(os.Args[1:], os.Stdout)
		case optionsReplayRequested(os.Args[1:]):
			err = replayOptionsSnapshots(os.Args[1:], os.Stdout)
		case watch:
			err = watchedOptions(os.Args[1:], os.Stdout, nil, time.Now())
		default:
			err = operator(os.Args[1:], os.Stdout)
		}
		if err != nil {
			if !errors.Is(err, errJournalRedirect) {
				slog.Error("offline operator stopped", "error", err)
			}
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
	// String flags may consume the command name as a legitimate value.
	// Reject only misplaced positional requests before starting the fleet.
	if slices.Contains(flag.Args(), expandedOp) || slices.Contains(flag.Args(), alertAuditOp) {
		os.Exit(1)
	}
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
