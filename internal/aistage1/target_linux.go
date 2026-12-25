//go:build legacy_parked

package aistage1

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Commit to the owner's exact absolute directory without publishing the
// home path. The release must supply the same path in reviewed source.
// No flag, environment, directory discovery or first-use enrollment.
const approvedUID = 1000
const approvedPathSHA256 = "1353df032f3d3c010b208133ffb2584a75677f5aad5b3c37b4951d7e9c838630"

type persistentParent struct {
	path          string
	uid           int
	device, inode uint64
	fsType        int64
	installation  [32]byte
}

// The selected parent is not established yet. Never learn the missing
// installation, device or inode from the host running this command.
func reviewedParent() persistentParent {
	return persistentParent{uid: approvedUID, fsType: unix.EXT4_SUPER_MAGIC}
}

func (p persistentParent) complete() bool {
	return p.path != "" && p.uid >= 0 && p.device != 0 && p.inode != 0 &&
		p.fsType != 0 && p.installation != [32]byte{}
}

// A Linux installation identifier is private. Bind an application-specific
// digest only. This does not attest hardware or protect against disk clones.
func installationDigest(raw []byte) [32]byte {
	if len(raw) != 33 || raw[32] != '\n' {
		return [32]byte{}
	}
	var id [16]byte
	if _, err := hex.Decode(id[:], raw[:32]); err != nil || id == [16]byte{} {
		return [32]byte{}
	}
	mac := hmac.New(sha256.New, id[:])
	_, _ = mac.Write([]byte("gelt/stage1/installation/v1"))
	return [32]byte(mac.Sum(nil))
}

// Both released commands use the same fixed policy. A path digest alone
// cannot supply a directory or select the machine that runs the binary.
func (p persistentParent) selected() bool {
	return p.matchesTarget(approvedPathSHA256, os.Geteuid(), func() ([]byte, error) {
		return os.ReadFile("/etc/machine-id")
	})
}

func (p persistentParent) matchesTarget(pathDigest string, uid int, installation func() ([]byte, error)) bool {
	if !p.complete() || p.uid != approvedUID || p.fsType != unix.EXT4_SUPER_MAGIC ||
		p.uid != uid || p.path == "/" || !filepath.IsAbs(p.path) || filepath.Clean(p.path) != p.path {
		return false
	}
	pathHash := sha256.Sum256([]byte(p.path))
	if hex.EncodeToString(pathHash[:]) != pathDigest {
		return false
	}
	raw, err := installation()
	return err == nil && installationDigest(raw) == p.installation
}

// ext2, ext3 and ext4 share a superblock magic number. Resolve the open
// directory's mount ID in the process's own mount namespace as well.
func ext4Mount(dir *os.File) bool {
	var st unix.Statx_t
	if unix.Statx(int(dir.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st) != nil ||
		st.Mask&unix.STATX_MNT_ID == 0 || st.Mnt_id == 0 {
		return false
	}
	info, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	defer func() { _ = info.Close() }()
	return ext4MountID(info, st.Mnt_id)
}

func ext4MountID(info io.Reader, id uint64) bool {
	prefix := strconv.FormatUint(id, 10) + " "
	lines := bufio.NewScanner(info)
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, prefix) {
			_, fs, ok := strings.Cut(line, " - ")
			return ok && strings.HasPrefix(fs, "ext4 ")
		}
	}
	return false
}

// Compare the canonical name SQLite uses with the open handle. Check the
// filesystem on that handle, not on an ancestor of a missing directory.
func (p persistentParent) directory(root *os.Root) (*os.File, error) {
	if !p.complete() || p.uid != os.Geteuid() || root.Name() != p.path {
		return nil, errDenied
	}
	path, err := filepath.EvalSymlinks(p.path)
	if err != nil || path != p.path {
		return nil, errDenied
	}
	named, err := os.Lstat(p.path)
	if err != nil || named.Mode() != os.ModeDir|0700 {
		return nil, errDenied
	}
	parent, ok := named.Sys().(*syscall.Stat_t)
	if !ok || int(parent.Uid) != p.uid || parent.Dev != p.device || parent.Ino != p.inode {
		return nil, errDenied
	}
	dir, err := root.Open(".")
	if err != nil {
		return nil, errDenied
	}
	opened, err := dir.Stat()
	var fs unix.Statfs_t
	if err != nil || !os.SameFile(opened, named) || unix.Fstatfs(int(dir.Fd()), &fs) != nil ||
		int64(fs.Type) != p.fsType || fs.Flags&unix.ST_RDONLY != 0 ||
		(p.fsType == unix.EXT4_SUPER_MAGIC && !ext4Mount(dir)) {
		_ = dir.Close()
		return nil, errDenied
	}
	return dir, nil
}

func (p persistentParent) open() (*os.Root, error) {
	root, err := privateRoot(p.path)
	if err != nil {
		return nil, errDenied
	}
	dir, err := p.directory(root)
	if err != nil || dir.Close() != nil {
		_ = root.Close()
		return nil, errDenied
	}
	return root, nil
}
