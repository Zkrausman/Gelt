//go:build !linux

package shadow

import (
	"os"
	"syscall"
)

// Saved shadow status loading fails closed where descriptor-relative no-follow
// opens are unavailable.
func openRecordedStatusJournal(string) (*os.File, error) {
	return nil, syscall.ENOTSUP
}
