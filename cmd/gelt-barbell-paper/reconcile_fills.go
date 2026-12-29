package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"gelt/internal/barbellpaper"
)

// All names are fixed relative to the same pinned private mock journal.
// Never consult the snapshot producer's approval or credential files.
func reconcileFills(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "-reconcile-fills" && args[0] != "--reconcile-fills" {
		return errArgs
	}
	dir, err := stateDirectory(args[1])
	if err != nil {
		return errArgs
	}
	defer func() { _ = dir.Close() }()
	root, err := os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", dir.Fd()))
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
