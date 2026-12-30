package main

import (
	"path/filepath"
	"strings"
)

// Preserve relative fixture names, but reject traversal before Abs can
// normalize it away. Pin every directory and read only the final basename.
func readQuotes(path string) ([]byte, error) {
	name := filepath.Base(path)
	if filepath.Clean(path) != path || strings.HasPrefix(path, "-") || strings.HasPrefix(name, ".") ||
		filepath.Ext(name) != ".json" || strings.Contains(strings.ToLower(name), "holdout") {
		return nil, errArgs
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == ".." {
			return nil, errArgs
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, errArgs
	}
	dir, err := stateDirectory(filepath.Dir(absolute))
	if err != nil {
		return nil, errArgs
	}
	defer func() { _ = dir.Close() }()
	raw, err := privateFile(int(dir.Fd()), name, 4<<20)
	if err != nil {
		return nil, errArgs
	}
	return raw, nil
}
