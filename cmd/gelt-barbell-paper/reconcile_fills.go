package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"gelt/internal/barbellpaper"
	"gelt/internal/money"
	"gelt/internal/observer"
)

// All names are fixed relative to the same pinned private mock journal.
// Never consult the snapshot producer's approval or credential files.
func reconcileFills(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "-reconcile-fills" && args[0] != "--reconcile-fills" {
		return errArgs
	}
	root, err := journalRoot(args[1])
	if err != nil {
		return errArgs
	}
	defer func() { _ = root.Close() }()
	result, err := barbellpaper.PublishFills(ctx, root)
	if err != nil {
		return errArgs
	}
	return json.NewEncoder(out).Encode(result)
}

func journalRoot(path string) (*os.Root, error) {
	dir, err := stateDirectory(path)
	if err != nil {
		return nil, errArgs
	}
	defer func() { _ = dir.Close() }()
	return os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", dir.Fd()))
}

func auditConfirmedCycle(ctx context.Context, shadowPath, dir string, enc *json.Encoder) error {
	root, err := journalRoot(dir)
	if err != nil {
		return errArgs
	}
	defer func() { _ = root.Close() }()
	cycle, err := barbellpaper.AuditConfirmedCycle(ctx, root)
	if err != nil {
		return errArgs
	}
	shadow, info, err := read(shadowPath, ".jsonl")
	if err != nil {
		return errArgs
	}
	if len(cycle.Paper) != 0 {
		paper, err := root.Stat("paper.jsonl")
		if err != nil || os.SameFile(info, paper) {
			return errArgs
		}
	}
	// An empty cycle still reports unfinished exposure. The existing
	// comparator fails closed rather than claiming zero price drift.
	report, err := observer.CompareShadowVsPaperFills(shadow, cycle.Paper, money.Decimal{})
	if writeErr := enc.Encode(struct {
		observer.DriftAudit
		barbellpaper.Exposure
	}{report, cycle.Exposure}); writeErr != nil {
		return writeErr
	}
	return err
}
