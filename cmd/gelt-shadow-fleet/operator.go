package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/lifecycle"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/backtest"
)

// Inspect the whole invocation before legacy parsing can consume -op as a
// value or stop at a positional argument and enter live-forward.
func operatorRequested(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-op" || name == "--op" || name == "-manifest" || name == "--manifest" ||
			name == "-enforce-breaker" || name == "--enforce-breaker" || name == "-lowvol" || name == "--lowvol" {
			return true
		}
	}
	return false
}

var errOperator = errors.New("invalid offline operator arguments")

// Only qualification manifests select a replay. The digest also inventories
// benchmark pins, which must never authorize this operation.
func pinnedQualification(pin string) (qualificationCandidate, error) {
	switch pin {
	case qualificationPin:
		return qualificationCandidate{"barbell500-225-225", pin, barbell500.Qualify}, nil
	case conjunctionPin:
		return qualificationCandidate{conjunctionCandidate, pin, barbell500.QualifyConjunction}, nil
	case cappedCorePin:
		return qualificationCandidate{cappedCoreCandidate, pin, barbell500.QualifyCappedCore}, nil
	default:
		return qualificationCandidate{}, errOperator
	}
}

func operator(args []string, out io.Writer) error {
	return operatorWithTransport(args, out, nil)
}

func operatorWithTransport(args []string, out io.Writer, transport http.RoundTripper) error {
	return operatorAt(args, out, transport, time.Now().UTC())
}

func operatorAt(args []string, out io.Writer, transport http.RoundTripper, now time.Time) error {
	if requestedOptionsOp(args, optionsForwardLedgerOp) {
		return optionsForwardLedger(args, out)
	}
	if requestedOptionsOp(args, hysteresisOp) {
		return screenETFHysteresis(args, out)
	}
	fs := flag.NewFlagSet("offline operator", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	compact := fs.Bool("json", false, "compact JSON")
	var lowVol, lowVolSet bool
	fs.BoolFunc("lowvol", "also publish the low-volatility ETF shadow book", func(v string) error {
		if lowVolSet || (v != "true" && v != "false") {
			return errOperator
		}
		lowVol, lowVolSet = v == "true", true
		return nil
	})
	mode := barbell500.Audit
	fs.BoolFunc("enforce-breaker", "halt and flatten the barbell after a breach", func(v string) error {
		if v != "true" || mode != barbell500.Audit {
			return errOperator
		}
		mode = barbell500.EnforceBreaker
		return nil
	})
	values := map[string]string{}
	for _, name := range []string{"op", "manifest", "etf-tape", "crypto-tape", "tape", "manifests", "sha256", "period", "as-of", "fleet", "lifecycle", "store", "research", "dir", "addr", "paper-journal", "base-url", "timeframe", "out", "from", "to", "env-file"} {
		fs.Func(name, "", func(v string) error {
			if values[name] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[name] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return errOperator
	}
	op := values["op"]
	delete(values, "op")
	if lowVolSet && op != "simulate-etf-shadow" {
		return errOperator
	}
	if op == "qualify-barbell500-holdout" || op == "qualify-barbell" {
		if fs.NFlag() != 5 || len(values) != 4 || values["manifest"] == "" || values["etf-tape"] == "" ||
			values["crypto-tape"] == "" || values["out"] == "" || args[len(args)-1] == "--" {
			return errOperator
		}
		return qualifyBarbell(values["manifest"], values["etf-tape"], values["crypto-tape"], values["out"], out)
	}
	if values["manifest"] != "" {
		return errOperator
	}
	if op == "replay-barbell500" {
		wantFlags := 4
		if mode == barbell500.EnforceBreaker {
			wantFlags++
		}
		if len(values) != 3 || values["etf-tape"] == "" || values["crypto-tape"] == "" || values["out"] == "" || fs.NFlag() != wantFlags {
			return errOperator
		}
		return replayBarbell(values["etf-tape"], values["crypto-tape"], values["out"], mode, out)
	}
	if mode != barbell500.Audit || values["etf-tape"] != "" || values["crypto-tape"] != "" {
		return errOperator
	}
	if op == "simulate-etf-shadow" {
		if len(values) != 2 || values["tape"] == "" || values["out"] == "" {
			return errOperator
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return simulateETF(ctx, values["tape"], values["out"], out, now, lowVol)
	}
	if op == "collect-options" || op == "collect-etf-bars" {
		if values["out"] == "" {
			return errOperator
		}
		for k := range values {
			if k != "out" && k != "env-file" {
				return errOperator
			}
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if op == "collect-etf-bars" {
			return collectETF(ctx, values["out"], values["env-file"], out, transport, now)
		}
		return collectOptions(ctx, values["out"], values["env-file"], out, transport, now)
	}
	if values["env-file"] != "" {
		return errOperator
	}
	if op != "serve-cobalt" && (values["addr"] != "" || values["paper-journal"] != "") {
		return errOperator
	}
	for key := range values {
		switch key {
		case "base-url", "timeframe", "out", "from", "to":
			if op != "collect-bars" {
				return errOperator
			}
		default:
			if op == "collect-bars" {
				return errOperator
			}
		}
	}
	enc := json.NewEncoder(out)
	if !*compact {
		enc.SetIndent("", "  ")
	}
	switch op {
	case "collect-bars":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return collectBars(ctx, values, enc, transport)
	case "serve-cobalt":
		for name := range values {
			switch name {
			case "addr", "fleet", "lifecycle", "store", "research", "paper-journal":
			default:
				return errOperator
			}
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serveCobalt(ctx, values, out)
	case "status", "verify-invariants":
		if len(values) != 3 || values["tape"] == "" || values["manifests"] == "" || values["sha256"] == "" {
			return errOperator
		}
		data, err := operatorReplay(op, shadowfleet.Options{Mode: "replay", Tape: values["tape"], Manifests: values["manifests"], SHA256: values["sha256"]})
		if err != nil {
			return err
		}
		return enc.Encode(data)
	case "digest":
		at, err := time.Parse(time.RFC3339, values["as-of"])
		if err != nil || values["tape"] != "" || values["manifests"] != "" || values["sha256"] != "" || values["dir"] != "" || len(values) < 3 {
			return errOperator
		}
		d, err := lifecycle.Digest(lifecycle.DigestInputs{Fleet: values["fleet"], Lifecycle: values["lifecycle"], Store: values["store"], Research: values["research"]}, values["period"], at)
		if err != nil {
			return err
		}
		if !*compact {
			_, err = fmt.Fprint(out, d.Markdown)
			return err
		}
		return enc.Encode(d)
	case "dossier":
		if len(values) != 2 || values["dir"] == "" || values["sha256"] == "" {
			return errOperator
		}
		root, openErr := os.OpenRoot(values["dir"])
		if openErr == nil {
			defer func() { _ = root.Close() }()
		}
		// ReadDossier explicitly supports a nil root for MISSING_EVIDENCE.
		// Keep its structured report even when the directory cannot be opened.
		d := backtest.ReadDossier(root, values["sha256"])
		var err error
		if *compact {
			err = enc.Encode(d)
		} else {
			_, err = fmt.Fprint(out, d.Markdown)
		}
		if err == nil && openErr != nil {
			return errors.New("offline dossier directory unavailable")
		}
		if err == nil && d.Status != "PASS" {
			return errors.New("offline dossier did not pass")
		}
		return err
	default:
		return errOperator
	}
}

// Replay checks integrity and reconciles the books before returning. Never
// reuse a fleet directory or publish the scratch database and reports.
func operatorReplay(op string, opts shadowfleet.Options) (data json.RawMessage, err error) {
	info, err := os.Lstat(opts.Tape)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("expected regular replay tape")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts.Dir, err = os.MkdirTemp("", "gelt-operator-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(opts.Dir)) }()
	result, err := wiring.Replay(ctx, opts)
	if err != nil {
		return nil, err
	}
	if op == "verify-invariants" {
		return result.Summary, nil
	}
	return cobaltSnapshot(ctx, result)
}
