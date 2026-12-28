// Command gelt-barbell-paper plans locally and can replay scripted HTTP responses.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"gelt/internal/barbellpaper"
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

func run(ctx context.Context, args []string, out io.Writer) error {
	enc := json.NewEncoder(out)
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
	var pricing barbellpaper.Pricing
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
	flags.Func("quotes", "local quote book and freshness policy", local(&pricing.Quotes))
	flags.Func("spread-floors", "FLEET-795 recommendations (requires quotes)", local(&pricing.Floors))
	dry := flags.Bool("dry-run", true, "plan only")
	forward := flags.String("forward", "", "invvol receipt")
	snapshot := flags.String("snapshot", "", "frozen Paper snapshot")
	post := flags.String("post-snapshot", "", "later mock balances after terminal confirmations")
	replies := flags.String("mock-replies", "", "ordered HTTP response fixtures")
	journal := flags.String("mock-journal", "", "existing local simulation journal directory")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *dry && (*replies != "" || *journal != "" || *post != "") ||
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
	return pricing.SimulateWithPost(ctx, receipt, account, after, data, *journal, out)
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
