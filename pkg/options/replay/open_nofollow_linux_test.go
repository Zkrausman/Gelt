//go:build linux

package replay

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

const linuxOPath = 0x200000 // Linux O_PATH; syscall omits it on linux/amd64.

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
		} else {
			// O_PATH opens a FIFO, device, or socket without waiting for or
			// interacting with it. Inspect the pinned inode before opening data.
			flags = linuxOPath | syscall.O_CLOEXEC | syscall.O_NOFOLLOW
		}
		openedFD, err := syscall.Openat(directoryFD, component, flags, 0)
		if err != nil {
			return nil, ErrReplayFixtureInvalid
		}
		if index == len(components)-1 {
			_ = syscall.Close(directoryFD)
			directoryFD = -1
			var info syscall.Stat_t
			if err := syscall.Fstat(openedFD, &info); err != nil || info.Mode&syscall.S_IFMT != syscall.S_IFREG {
				_ = syscall.Close(openedFD)
				return nil, ErrReplayFixtureInvalid
			}
			// The proc descriptor link refers to the already-checked open inode,
			// so this read open cannot re-resolve a caller-controlled path.
			readFD, err := syscall.Open("/proc/self/fd/"+strconv.Itoa(openedFD), syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
			_ = syscall.Close(openedFD)
			if err != nil {
				return nil, ErrReplayFixtureInvalid
			}
			return os.NewFile(uintptr(readFD), path), nil
		}
		_ = syscall.Close(directoryFD)
		directoryFD = openedFD
	}
	return nil, ErrReplayFixtureInvalid
}

func createReplayTestFIFO(path string) error {
	return syscall.Mkfifo(path, 0o600)
}
