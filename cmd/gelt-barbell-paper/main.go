// Command gelt-barbell-paper plans offline by default. Only explicit snapshot fetches use Paper.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gelt/internal/barbellpaper"
	"gelt/internal/buildinfo"
	"gelt/internal/money"
	"gelt/internal/observer"
)

var errArgs = errors.New("expected local JSON fixtures or --audit-paper-drift shadow.jsonl paper.jsonl")

func read(path, ext string) ([]byte, os.FileInfo, error) {
	if filepath.Ext(path) != ext {
		return nil, nil, errArgs
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 G703 -- explicit read-only fixture, no final symlink.
	if err != nil {
		return nil, nil, errArgs
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 4<<20 {
		return nil, nil, errArgs
	}
	data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, nil, errArgs
	}
	return data, info, nil
}

// Attach only a complete object. Preserve the original bytes and field
// order so the planner still rejects duplicate keys and noncanonical input.
// A later fixture may supply its own updated inline ledger after fills.
func withBudget(raw, budget []byte, post bool) ([]byte, error) {
	fields := object(raw)
	if post && (fields == nil || fields["sleeve_budget"] != nil) {
		// Let SimulateWithPost check this after persisting the initial stop.
		return raw, nil
	}
	if budget == nil {
		// A large opening snapshot needs a separately supplied ledger.
		// Keep the legacy post-fill path for a small account that appreciated.
		if equity, ok := fields.number("equity", 2); !post && ok && equity.Cmp(money.Int(500)) > 0 {
			return nil, errArgs
		}
		return raw, nil
	}
	if fields == nil || fields["sleeve_budget"] != nil || object(budget) == nil {
		return nil, errArgs
	}
	budget, err := barbellpaper.PlanningBudget(budget)
	if err != nil {
		return nil, errArgs
	}
	raw = bytes.TrimRight(raw, " \t\r\n")
	joined := append(raw[:len(raw)-1], `,"sleeve_budget":`...)
	joined = append(joined, budget...)
	return append(joined, '}'), nil
}

// Let flag consume option values before counting occurrences. A filename
// can itself look like a flag, including a leading dash and an equals sign.
type singleOption struct {
	flag.Value
	seen bool
}

func (o *singleOption) Set(value string) error {
	if o.seen {
		return errArgs
	}
	o.seen = true
	return o.Value.Set(value)
}

func (o *singleOption) IsBoolFlag() bool {
	b, ok := o.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func parseOnce(flags *flag.FlagSet, args []string) error {
	flags.VisitAll(func(f *flag.Flag) {
		f.Value = &singleOption{Value: f.Value}
	})
	return flags.Parse(args)
}

func run(ctx context.Context, args []string, out io.Writer) error {
	return runWith(ctx, args, out, nil, time.Now)
}

func runWith(ctx context.Context, args []string, out io.Writer, rt http.RoundTripper, now func() time.Time) error {
	// Dispatch only in command position. A later token may name a mock journal.
	if len(args) > 0 && (args[0] == "-split-commitment" || args[0] == "--split-commitment") {
		return splitCommitment(args, out)
	}
	if len(args) > 0 && (args[0] == "-wash-sale-audit" || args[0] == "--wash-sale-audit") {
		return auditWashSales(args, out)
	}
	if len(args) > 0 && (args[0] == "--audit-taf-rounding" || args[0] == "-audit-taf-rounding") {
		return auditTAFRounding(args, out)
	}
	if len(args) > 0 && (args[0] == "--audit-dividend-settlement" || args[0] == "-audit-dividend-settlement") {
		return auditDividendSettlement(args, out)
	}
	if len(args) > 0 && (args[0] == "-soak-dry-paper" || args[0] == "--soak-dry-paper") {
		return soakDryPaper(args, out)
	}
	if len(args) > 0 && (args[0] == "--audit-presubmit" || args[0] == "-audit-presubmit") {
		return auditPresubmit(args, out)
	}
	if len(args) > 0 && (args[0] == "--audit-collar-replay" || args[0] == "-audit-collar-replay") {
		return auditCollarReplay(args, out)
	}
	if len(args) > 0 && (args[0] == "-verify-recovery-matrix" || args[0] == "--verify-recovery-matrix") {
		return verifyRecoveryMatrix(ctx, args, out)
	}
	enc := json.NewEncoder(out)
	if len(args) > 0 && (args[0] == "-reconcile-fills" || args[0] == "--reconcile-fills") {
		return reconcileFills(ctx, args, out)
	}
	if len(args) == 4 && args[0] == "--audit-paper-drift" && args[2] == "--confirmed-cycle" {
		return auditConfirmedCycle(ctx, args[1], args[3], enc)
	}
	if len(args) == 3 && args[0] == "--audit-paper-drift" {
		shadow, a, err := read(args[1], ".jsonl")
		if err != nil {
			return err
		}
		paper, b, err := read(args[2], ".jsonl")
		if err != nil || os.SameFile(a, b) {
			return errArgs
		}
		report, err := observer.CompareShadowVsPaperFills(shadow, paper, money.Decimal{})
		if writeErr := enc.Encode(report); writeErr != nil {
			return writeErr
		}
		return err
	}
	flags := flag.NewFlagSet("gelt-barbell-paper", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	// Parse fetch in isolation. Never evaluate fixture-reading callbacks in this mode.
	for _, arg := range args {
		name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name != "fetch-snapshot" {
			continue
		}
		fetch := flags.Bool("fetch-snapshot", false, "read an approved Paper snapshot")
		state := flags.String("state-dir", "", "private producer directory")
		dest := flags.String("out", "", "snapshot.json in producer directory")
		dry := flags.Bool("dry-run", true, "plan only")
		if parseOnce(flags, args) != nil || flags.NArg() != 0 || !*fetch || !*dry || *state == "" ||
			*dest != "snapshot.json" && *dest != *state+"/snapshot.json" {
			return errArgs
		}
		return fetchSnapshot(ctx, *state, rt, now)
	}
	var pricing barbellpaper.Pricing
	var budget []byte
	local := func(dst *[]byte) func(string) error {
		return func(path string) error {
			if *dst != nil || path == "" {
				return errArgs
			}
			data, _, err := read(path, ".json")
			if err != nil {
				return errArgs
			}
			*dst = data
			return nil
		}
	}
	flags.Func("sleeve-budget", "frozen virtual sleeve ledger", local(&budget))
	flags.Func("quotes", "private local quote book and freshness policy", func(path string) error {
		if pricing.Quotes != nil {
			return errArgs
		}
		raw, err := readQuotes(path)
		if err != nil {
			return err
		}
		pricing.Quotes, pricing.StrictQuotes = raw, true
		return nil
	})
	flags.Func("spread-floors", "FLEET-795 recommendations (requires quotes)", local(&pricing.Floors))
	dry := flags.Bool("dry-run", true, "plan only")
	forward := flags.String("forward", "", "invvol receipt")
	snapshot := flags.String("snapshot", "", "frozen Paper snapshot")
	post := flags.String("post-snapshot", "", "later mock balances after terminal confirmations")
	replies := flags.String("mock-replies", "", "ordered HTTP response fixtures")
	journal := flags.String("mock-journal", "", "existing local simulation journal directory")
	if parseOnce(flags, args) != nil || flags.NArg() != 0 || *dry && (*replies != "" || *journal != "" || *post != "") ||
		!*dry && (*replies == "" || *journal == "") {
		return errArgs
	}
	receipt, _, err := read(*forward, ".json")
	if err != nil {
		return err
	}
	account, _, err := read(*snapshot, ".json")
	if err != nil {
		return err
	}
	account, err = withBudget(account, budget, false)
	if err != nil {
		return err
	}
	if *dry {
		plan, err := pricing.Reconcile(receipt, account)
		if err != nil {
			return err
		}
		return enc.Encode(plan)
	}
	data, _, err := read(*replies, ".json")
	if err != nil {
		return err
	}
	if *post == "" {
		return pricing.SimulateWithPost(ctx, receipt, account, nil, data, *journal, out)
	}
	after, _, err := read(*post, ".json")
	if err != nil {
		return err
	}
	after, err = withBudget(after, budget, true)
	if err != nil {
		return err
	}
	return pricing.SimulateWithPost(ctx, receipt, account, after, data, *journal, out)
}

func main() {
	if buildinfo.PrintVersion("gelt-barbell-paper") {
		return
	}
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
