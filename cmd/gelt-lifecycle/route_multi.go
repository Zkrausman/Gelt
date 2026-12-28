package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"gelt/internal/router"
)

var errMultiInput = errors.New("expected standalone -route-multi-sleeve with a local synthetic JSON file")

func routeMultiFile(path string, out io.Writer) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > router.MultiSleeveLimit {
		return errMultiInput
	}
	f, err := os.Open(path) // #nosec G304 -- explicit offline input, bounded regular file only.
	if err != nil {
		return errMultiInput
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) || !actual.Mode().IsRegular() {
		_ = f.Close()
		return errMultiInput
	}
	raw, err := io.ReadAll(io.LimitReader(f, router.MultiSleeveLimit+1))
	if closeErr := f.Close(); err != nil || closeErr != nil || int64(len(raw)) != info.Size() {
		return errMultiInput
	}
	report, err := router.RouteMultiSleeve(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
