//go:build !linux

package reportdir

func LoadDirectory(string) ([]byte, error) { return nil, ErrUnsupported }
