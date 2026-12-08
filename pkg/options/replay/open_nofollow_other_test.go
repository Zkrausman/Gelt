//go:build !linux

package replay

import "os"

// Local captured files fail closed on platforms without the Linux
// descriptor-relative O_NOFOLLOW traversal used by this suite.
func openNoFollowRegularFile(string) (*os.File, error) {
	return nil, ErrReplayFixtureInvalid
}

func createReplayTestFIFO(string) error {
	return ErrReplayFixtureInvalid
}
