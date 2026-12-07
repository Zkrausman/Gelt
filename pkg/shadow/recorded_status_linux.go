//go:build linux

package shadow

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// openRecordedStatusJournal opens an absolute journal path component by
// component so neither a parent nor the journal itself can be a symlink. The
// nonblocking flag also makes special files such as FIFOs fail the regular-file
// check without waiting for a writer.
func openRecordedStatusJournal(path string) (*os.File, error) {
	if !filepath.IsAbs(path) {
		return nil, syscall.EINVAL
	}
	for _, component := range strings.Split(strings.TrimPrefix(path, string(filepath.Separator)), string(filepath.Separator)) {
		if component == "" || component == "." || component == ".." {
			return nil, syscall.EINVAL
		}
	}
	clean := filepath.Clean(path)
	current, err := syscall.Open(string(filepath.Separator), syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	relative := strings.TrimPrefix(clean, string(filepath.Separator))
	components := strings.Split(relative, string(filepath.Separator))
	for _, component := range components[:len(components)-1] {
		next, openErr := syscall.Openat(current, component, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		_ = syscall.Close(current)
		if openErr != nil {
			return nil, openErr
		}
		current = next
	}
	journalFD, err := syscall.Openat(current, components[len(components)-1], syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	_ = syscall.Close(current)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(journalFD), "shadow status journal")
	if file == nil {
		_ = syscall.Close(journalFD)
		return nil, syscall.EBADF
	}
	return file, nil
}
