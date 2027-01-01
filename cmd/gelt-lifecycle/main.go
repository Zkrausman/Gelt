// Command gelt-lifecycle evaluates an offline fleet export once.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"gelt/internal/buildinfo"
	"gelt/internal/lifecycle"
	"gelt/internal/router"
	_ "gelt/pkg/notify"    // Bind the default alert dispatcher.
	_ "gelt/pkg/robinhood" // Bind the read-only quotes port reached through portfolio.
)

func run(args []string) (int, error) {
	return execute(args, os.Stdout)
}

func execute(args []string, out io.Writer) (int, error) {
	if len(args) > 0 && breakerStressFlag(args[0]) {
		return 0, runBreakerStress(args, out)
	}
	if len(args) > 0 && scorecardFlag(args[0]) {
		return 0, runScorecard(args, out)
	}
	if len(args) > 0 && afterTaxFlag(args[0]) {
		return 0, runAfterTaxCarry(args, out)
	}
	if len(args) > 0 && carryGuardFlag(args[0]) {
		return 0, runCarryGuard(args, out)
	}
	if len(args) > 0 && feeSealArgs(args[:1]) {
		return 0, runFeeSeal(args, out)
	}
	if len(args) > 0 && mentionsOp(args[:1]) {
		return 0, evalVenueFees(args, out)
	}
	mentionsCarry := carryArgs(args)
	if mentionsCarry && carryArgs(args[:1]) {
		return 0, routeCrossSleeve(args, out)
	}
	mentionsTier3 := tier3Args(args)
	if mentionsTier3 && tier3Args(args[:1]) {
		return 0, auditTier3(args, out)
	}
	if sequenceArgs(args) {
		if mentionsTier3 {
			return 0, errTier3Usage
		}
		return 0, sequenceWithExecution(args, out)
	}
	flags := flag.NewFlagSet("gelt-lifecycle", flag.ContinueOnError)
	flags.Func("breaker-stress", "stress a synthetic small account against the breaker (standalone)", func(string) error {
		return errBreakerUsage
	})
	flags.Func("after-tax-carry", "compare synthetic sweep and T-Bill carry (standalone)", func(string) error {
		return errAfterTaxUsage
	})
	flags.Func("carry-guard", "audit a synthetic carry sequence (standalone)", func(string) error {
		return errCarryGuardUsage
	})
	flags.BoolFunc("seal-tier3-fee-audit", "emit the synthetic Tier 3 fee seal (standalone)", func(string) error {
		return errFeeSealUsage
	})
	flags.Func("verify-tier3-fee-audit", "verify a local synthetic Tier 3 fee seal (standalone)", func(string) error {
		return errFeeSealUsage
	})
	flags.Func("op", "eval-venue-fee-regression -input synthetic.json (standalone, put -op first)", func(string) error {
		return errVenueUsage
	})
	// Only a leading audit flag can run the diagnostic. Let flag.Parse
	// distinguish a mixed command from an existing option's filename.
	flags.Func("audit-tier3-readiness", "audit a synthetic JSON fixture for owner review only (standalone)", func(string) error {
		return errTier3Usage
	})
	flags.Func("cross-sleeve-carry", "compare synthetic idle cash routes (standalone)", func(string) error {
		return errCarryUsage
	})
	flags.Bool("sequence-audit", false, "audit synthetic sequences (standalone, optional --seed 849 --count 1000)")
	verify := flags.Bool("verify-multi-sleeve", false, "verify synthetic small500 sleeve isolation and print JSON (standalone)")
	multi := flags.String("route-multi-sleeve", "", "route a synthetic multi-sleeve JSON file (standalone)")
	policy := flags.String("policy", "", "offline policy JSON (capital.small500.json requires synthetic replay)")
	fleet := flags.String("fleet", "", "shadow fleet export")
	evidence := flags.String("evidence", "", "optional per-bar evidence JSON array")
	state := flags.String("state", "", "private offline output directory")
	asof := flags.String("as-of", "", "required RFC3339 simulation clock")
	route := flags.Bool("route-plan", false, "print simulated routes without committing lifecycle state")
	positions := flags.String("positions", "", "synthetic inventory or small500 close history for -route-plan")
	digest := flags.Bool("digest", false, "summarize explicit offline exports without writing state")
	period := flags.String("period", "", "digest window: daily or weekly")
	format := flags.String("format", "", "digest output: json (includes Markdown) or markdown")
	snapshot := flags.String("lifecycle", "", "lifecycle snapshot JSON")
	store := flags.String("store", "", "fleet store JSONL export")
	research := flags.String("research", "", "research funnel JSON")
	// flag.Parse otherwise echoes malformed values both here and in main's log.
	mentionsBreaker := slices.ContainsFunc(args, breakerStressFlag)
	mentionsGuard := slices.ContainsFunc(args, carryGuardFlag)
	mentionsAfterTax := slices.ContainsFunc(args, afterTaxFlag)
	if mentionsBreaker || mentionsTier3 || mentionsCarry || mentionsGuard || mentionsAfterTax || mentionsOp(args) || feeSealArgs(args) {
		flags.SetOutput(io.Discard)
	}
	digestArgs, verifyArgs, multiArgs := false, false, false
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-route-multi-sleeve" || name == "--route-multi-sleeve" {
			multiArgs = true
			flags.SetOutput(io.Discard)
		}
		if name == "-digest" || name == "--digest" {
			digestArgs = true
			flags.SetOutput(io.Discard)
		}
		if name == "-verify-multi-sleeve" || name == "--verify-multi-sleeve" {
			verifyArgs = true
			flags.SetOutput(io.Discard)
		}
	}
	if err := flags.Parse(args); err != nil {
		if mentionsBreaker {
			return 0, errBreakerUsage
		}
		if mentionsAfterTax {
			return 0, errAfterTaxUsage
		}
		if mentionsGuard {
			return 0, errCarryGuardUsage
		}
		if feeSealArgs(args) {
			return 0, errFeeSealUsage
		}
		if mentionsOp(args) {
			return 0, errVenueUsage
		}
		if mentionsCarry {
			return 0, errCarryUsage
		}
		if mentionsTier3 {
			return 0, errTier3Usage
		}
		if multiArgs {
			return 0, errMultiInput
		}
		if digestArgs || verifyArgs {
			if errors.Is(err, flag.ErrHelp) {
				flags.SetOutput(os.Stderr)
				flags.Usage()
				return 0, flag.ErrHelp
			}
			if verifyArgs {
				return 0, errors.New("invalid isolation options")
			}
			return 0, errors.New("invalid digest options")
		}
		return 0, err
	}
	if slices.ContainsFunc(flags.Args(), breakerStressFlag) {
		return 0, errBreakerUsage
	}
	if slices.ContainsFunc(flags.Args(), scorecardFlag) {
		return 0, errScorecardUsage
	}
	if slices.ContainsFunc(flags.Args(), afterTaxFlag) {
		return 0, errAfterTaxUsage
	}
	if slices.ContainsFunc(flags.Args(), carryGuardFlag) {
		return 0, errCarryGuardUsage
	}
	if feeSealArgs(flags.Args()) {
		return 0, errFeeSealUsage
	}
	if mentionsOp(flags.Args()) {
		return 0, errVenueUsage
	}
	if carryArgs(flags.Args()) {
		return 0, errCarryUsage
	}
	if tier3Args(flags.Args()) {
		return 0, errTier3Usage
	}
	if multiArgs {
		name, _, inline := strings.Cut(args[0], "=")
		if (name != "-route-multi-sleeve" && name != "--route-multi-sleeve") ||
			(inline && len(args) != 1) || (!inline && len(args) != 2) || *multi == "" || strings.HasPrefix(*multi, "-") {
			return 0, errMultiInput
		}
		return 0, routeMultiFile(*multi, out)
	}
	if verifyArgs {
		if !*verify || len(args) != 1 {
			return 0, errors.New("-verify-multi-sleeve must run alone")
		}
		report, err := router.VerifyMultiSleeveSuite()
		if err != nil {
			return 0, err
		}
		audit, err := router.AuditExecution(0, 4)
		if err != nil {
			return 0, err
		}
		return 0, json.NewEncoder(out).Encode(struct {
			router.IsolationReport
			Execution router.ExecutionAudit `json:"execution_audit"`
		}{report, audit})
	}
	at, err := time.Parse(time.RFC3339, *asof)
	if *digest {
		if *route || *positions != "" || err != nil || flags.NArg() != 0 || *policy != "" || *evidence != "" || *state != "" || (*format != "" && *format != "json" && *format != "markdown") {
			return 0, errors.New("invalid digest arguments or missing RFC3339 as-of")
		}
		report, err := lifecycle.Digest(lifecycle.DigestInputs{Fleet: *fleet, Lifecycle: *snapshot, Store: *store, Research: *research}, *period, at)
		if err != nil {
			return 0, err
		}
		if *format == "markdown" {
			_, err = io.WriteString(out, report.Markdown)
			return 0, err
		}
		return 0, json.NewEncoder(out).Encode(report)
	}
	if *route && (*positions == "" || flags.NArg() != 0) || !*route && *positions != "" {
		return 0, errors.New("route plan requires -positions and no positional arguments")
	}
	if *period != "" || *format != "" || *snapshot != "" || *store != "" || *research != "" {
		return 0, errors.New("digest options require -digest")
	}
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
	if *route {
		raw, err := os.ReadFile(*positions)
		if err != nil {
			return 0, err
		}
		plan, err := router.Simulate(*state, p, f, extra, at, raw)
		if err != nil {
			return 0, err
		}
		return 0, json.NewEncoder(out).Encode(plan)
	}
	n, err := lifecycle.Run(*state, p, f, extra, at)
	if err == nil {
		slog.New(slog.NewJSONHandler(out, nil)).Info("offline lifecycle evaluated", "new_receipts", n)
	}
	return n, err
}

func main() {
	if buildinfo.PrintVersion("gelt-lifecycle") {
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	_, err := run(os.Args[1:])
	if err != nil && len(os.Args) > 1 && carryGuardFlag(os.Args[1]) {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
		os.Exit(1)
	}
	if errors.Is(err, errVenueHold) {
		// The checklist already emitted the single JSON decision.
		os.Exit(1)
	}
	if err != nil {
		log.Error("offline lifecycle failed", "error", err)
		os.Exit(1)
	}
}
