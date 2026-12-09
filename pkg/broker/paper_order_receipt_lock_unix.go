//go:build !windows

package broker

import (
	"fmt"
	"os"
	"syscall"
)

func lockPaperOrderReceipt(path string) (func() error, error) {
	lockPath := path + ".update-lock"
	fd, err := syscall.Open(lockPath, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, ErrPaperOrderJournal
	}
	file := os.NewFile(uintptr(fd), lockPath)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = file.Close()
		return nil, ErrPaperOrderJournal
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
		_ = file.Close()
		return nil, ErrPaperOrderJournal
	}
	return func() error {
		unlockErr := syscall.Flock(fd, syscall.LOCK_UN)
		closeErr := file.Close()
		if unlockErr != nil {
			return fmt.Errorf("paper order journal lock release failed: %w", ErrPaperOrderJournal)
		}
		if closeErr != nil {
			return fmt.Errorf("paper order journal lock close failed: %w", ErrPaperOrderJournal)
		}
		return nil
	}, nil
}
