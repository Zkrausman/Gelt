//go:build linux

package replay

import (
	"os"
	"strings"
	"syscall"
)

// openNoFollowRegularFile traverses from the filesystem root using directory
// descriptors. O_NOFOLLOW applies to every component, so renaming a checked
// directory or swapping a component for a symlink cannot redirect the open.
func openNoFollowRegularFile(path string) (*os.File, error) {
	if !cleanAbsolutePath(path) {
		return nil, ErrReplayFixtureInvalid
	}
	components := strings.Split(strings.TrimPrefix(path, string(os.PathSeparator)), string(os.PathSeparator))
	if len(components) == 0 || components[0] == "" {
		return nil, ErrReplayFixtureInvalid
	}
	directoryFD, err := syscall.Open(string(os.PathSeparator), syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrReplayFixtureInvalid
	}
	defer func() {
		if directoryFD >= 0 {
			_ = syscall.Close(directoryFD)
		}
	}()

	for index, component := range components {
		if component == "" || component == "." || component == ".." {
			return nil, ErrReplayFixtureInvalid
		}
		flags := syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW
		if index < len(components)-1 {
			flags |= syscall.O_DIRECTORY
		}
		openedFD, err := syscall.Openat(directoryFD, component, flags, 0)
		if err != nil {
			return nil, ErrReplayFixtureInvalid
		}
		if index == len(components)-1 {
			_ = syscall.Close(directoryFD)
			directoryFD = -1
			file := os.NewFile(uintptr(openedFD), path)
			info, err := file.Stat()
			if err != nil || !info.Mode().IsRegular() {
				_ = file.Close()
				return nil, ErrReplayFixtureInvalid
			}
			return file, nil
		}
		_ = syscall.Close(directoryFD)
		directoryFD = openedFD
	}
	return nil, ErrReplayFixtureInvalid
}
