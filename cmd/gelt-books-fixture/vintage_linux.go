package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"gelt/pkg/macro"
)

const vintageFlag = "--verify-vintage-bundle"

var (
	errVintageInput = errors.New("expected a regular local pre-cutoff vintage bundle")
	vintagePathDate = regexp.MustCompile(`^([0-9]{4})[-_./]([0-9]{1,2})[-_./]([0-9]{1,2})`)
	vintageCompact  = regexp.MustCompile(`^[0-9]{4}(0[1-9]|1[0-2])(0[1-9]|[12][0-9]|3[01])`)
)

// Check every offset, including overlapping and partitioned dates, before
// opening any part of the path. Include the cwd for relative input.
func vintagePathOK(path string) bool {
	if strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." || part == "gelt-datalake" || part == "etf-8-1d-catalog" {
			return false
		}
	}
	for i := 0; i+8 <= len(path); i++ {
		if path[i:i+4] < "2025" {
			continue
		}
		if vintageCompact.MatchString(path[i:]) && path[i:i+8] >= "20250911" {
			return false
		}
		if m := vintagePathDate.FindStringSubmatch(path[i:]); m != nil {
			month, _ := strconv.Atoi(m[2])
			day, _ := strconv.Atoi(m[3])
			if m[1] > "2025" || month > 9 || month == 9 && day >= 11 {
				return false
			}
		}
	}
	return true
}

// Walk by directory descriptor, refusing links on every component. Nonblocking
// open prevents a FIFO from stalling validation before the regular-file check.
func openVintage(path string) (*os.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil || path == "" || !vintagePathOK(path) || !vintagePathOK(abs) {
		return nil, errVintageInput
	}
	const flags = syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	fd, err := syscall.Open("/", flags|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, errVintageInput
	}
	parts := strings.Split(strings.TrimPrefix(abs, "/"), "/")
	for i, part := range parts {
		mode := flags
		if i < len(parts)-1 {
			mode |= syscall.O_DIRECTORY
		}
		next, err := syscall.Openat(fd, part, mode, 0)
		_ = syscall.Close(fd)
		if err != nil {
			return nil, errVintageInput
		}
		fd = next
	}
	var info syscall.Stat_t
	if syscall.Fstat(fd, &info) != nil || info.Mode&syscall.S_IFMT != syscall.S_IFREG ||
		info.Nlink != 1 || info.Size <= 0 || info.Size > macro.VintageMaxBytes {
		_ = syscall.Close(fd)
		return nil, errVintageInput
	}
	return os.NewFile(uintptr(fd), abs), nil
}

func vintageCLI(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != vintageFlag || strings.HasPrefix(args[1], "-") {
		return errors.New("usage: gelt-books-fixture --verify-vintage-bundle FILE")
	}
	f, err := openVintage(args[1])
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	summary, err := macro.LoadVintageBundle(f)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(summary)
}
