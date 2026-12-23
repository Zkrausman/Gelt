// Package journallock serializes journal writers across processes.
package journallock

import (
	"errors"
	"os"
	"path/filepath"
)

var ErrControl = errors.New("invalid paper runner control state")

func paperRunnerLockPath(tradeJournalPath string) string {
	return tradeJournalPath + ".paper-runner.lock"
}

func WithPaperRunnerLock(filePath string, fn func() error) (err error) {
	if filePath == "" || fn == nil {
		return ErrControl
	}
	path := paperRunnerLockPath(filePath)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return ErrControl
	}
	unlock, err := Lock(path)
	if err != nil {
		return err
	}
	defer func() {
		if unlockErr := unlock(); err == nil && unlockErr != nil {
			err = unlockErr
		}
	}()
	return fn()
}
