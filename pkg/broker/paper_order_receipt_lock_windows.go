//go:build windows

package broker

import (
	"os"

	"golang.org/x/sys/windows"
)

func lockPaperOrderReceipt(path string) (func() error, error) {
	lockPath := path + ".update-lock"
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, ErrPaperOrderJournal
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = file.Close()
		return nil, ErrPaperOrderJournal
	}
	var overlapped windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &overlapped); err != nil {
		_ = file.Close()
		return nil, ErrPaperOrderJournal
	}
	return func() error {
		unlockErr := windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
		closeErr := file.Close()
		if unlockErr != nil || closeErr != nil {
			return ErrPaperOrderJournal
		}
		return nil
	}, nil
}
