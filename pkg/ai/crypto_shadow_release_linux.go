//go:build legacy_parked

package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	observerWatchSHA   = "7c11ebfc3e1ca924ba163d1642e80cc256fa8b0be277f46f0b38491e0fe7e9b5"
	observerBinary     = "/opt/gelt/bin/linux/gelt-crypto-shadow"
	observerUnit       = "/etc/systemd/system/gelt-crypto-shadow."
	observerServiceSHA = "ab76d9f688de7a260524ad913673f3ff60947098851c3a8287814334458175ee"
	observerTimerSHA   = "d8c12cf9b817529925b0991f1d406bbe57432189e9fa28e27ae0d3ba92876322"
)

// Only the reviewed installed paths are eligible. The owner authenticates
// the build digest independently. The static units are also pinned in code,
// so re-signing a changed unit on the host cannot authorize it. An operator
// still checks the effective loaded units and manager environment separately.
func observerRelease(binary string) bool {
	return observerFile(observerBinary, binary, true) &&
		observerFile(observerUnit+"service", observerServiceSHA, false) &&
		observerFile(observerUnit+"timer", observerTimerSHA, false) &&
		observerFile("/etc/systemd/system/gelt-crypto-shadow-watch.service", observerWatchSHA, false)
}

func observerTrustedParents(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return false
		}
		if parent == "/" {
			return true
		}
	}
}

func observerFile(path, want string, running bool) bool {
	if !canonicalShadowPath(path) || !observerTrustedParents(path) {
		return false
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return false
	}
	st := info.Sys().(*syscall.Stat_t)
	if st.Uid != 0 || st.Nlink != 1 || info.Mode()&^0755 != 0 {
		return false
	}
	limit := int64(64 << 10)
	if running {
		exe, err := os.Stat("/proc/self/exe")
		if err != nil || !os.SameFile(exe, info) || info.Mode().Perm()&0111 == 0 {
			return false
		}
		limit = 64 << 20
	}
	if info.Size() > limit {
		return false
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(f, limit+1))
	return err == nil && n == info.Size() && hex.EncodeToString(digest.Sum(nil)) == want
}
