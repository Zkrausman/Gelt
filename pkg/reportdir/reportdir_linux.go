//go:build linux

// Package reportdir reads a small allowlist of saved reports from a local
// directory without following symbolic links.
package reportdir

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"
)

// LoadDirectory returns a bounded JSON bundle containing only recognized
// direct-child regular files. Every path component and report file is opened
// without following symbolic links.
func LoadDirectory(path string) (bundleBytes []byte, retErr error) {
	directoryFD, err := openDirectoryNoSymlinks(path)
	if err != nil {
		return nil, ErrInvalidDirectory
	}
	directory := os.NewFile(uintptr(directoryFD), "selected report directory")
	if directory == nil {
		_ = syscall.Close(directoryFD)
		return nil, ErrInvalidDirectory
	}
	defer func() {
		if err := directory.Close(); err != nil {
			bundleBytes = nil
			retErr = errors.Join(retErr, fmt.Errorf("close selected report directory: %w", err))
		}
	}()

	entries, err := directory.ReadDir(MaxDirectoryEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, ErrInvalidDirectory
	}
	if len(entries) > MaxDirectoryEntries {
		return nil, ErrTooLarge
	}
	reports := make([]ReportFile, 0)
	totalBytes := int64(0)
	for _, entry := range entries {
		maximum, recognized := allowedFiles[entry.Name()]
		if !recognized {
			continue
		}
		contents, err := readRegularFileAt(directoryFD, entry.Name(), maximum)
		if err != nil {
			return nil, err
		}
		totalBytes += int64(len(contents))
		if totalBytes > MaxTotalReportBytes {
			return nil, ErrTooLarge
		}
		if !utf8.Valid(contents) {
			return nil, ErrUnsafeEntry
		}
		reports = append(reports, ReportFile{FileName: entry.Name(), JSON: string(contents)})
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].FileName < reports[j].FileName })
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(bundle{SchemaVersion: 1, Reports: reports}); err != nil {
		return nil, ErrUnsafeEntry
	}
	if encoded.Len() > MaxBundleBytes {
		return nil, ErrTooLarge
	}
	return encoded.Bytes(), nil
}

func openDirectoryNoSymlinks(path string) (int, error) {
	if !filepath.IsAbs(path) {
		return -1, ErrInvalidDirectory
	}
	for _, component := range strings.Split(strings.TrimPrefix(path, string(filepath.Separator)), string(filepath.Separator)) {
		if component == "." || component == ".." {
			return -1, ErrInvalidDirectory
		}
	}
	clean := filepath.Clean(path)
	current, err := syscall.Open(string(filepath.Separator), syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	relative := strings.TrimPrefix(clean, string(filepath.Separator))
	if relative == "" {
		return current, nil
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		if component == "" || component == "." || component == ".." {
			_ = syscall.Close(current)
			return -1, ErrInvalidDirectory
		}
		next, openErr := syscall.Openat(current, component, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		_ = syscall.Close(current)
		if openErr != nil {
			return -1, openErr
		}
		current = next
	}
	return current, nil
}

func readRegularFileAt(directoryFD int, name string, maximum int64) (contents []byte, retErr error) {
	fileFD, err := syscall.Openat(directoryFD, name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, ErrUnsafeEntry
	}
	file := os.NewFile(uintptr(fileFD), name)
	if file == nil {
		_ = syscall.Close(fileFD)
		return nil, ErrUnsafeEntry
	}
	defer func() {
		if err := file.Close(); err != nil {
			contents = nil
			retErr = errors.Join(retErr, fmt.Errorf("close report file %q: %w", name, err))
		}
	}()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
		return nil, ErrUnsafeEntry
	}
	if info.Size() > maximum {
		return nil, ErrTooLarge
	}
	contents, err = io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, ErrUnsafeEntry
	}
	if int64(len(contents)) > maximum {
		return nil, ErrTooLarge
	}
	return contents, nil
}
