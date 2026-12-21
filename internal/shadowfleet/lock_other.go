//go:build !linux

package shadowfleet

import (
	"errors"
	"os"
)

func lock(*os.Root) (*os.File, error) { return nil, errors.New("shadow fleet requires Linux") }
