package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// The production root is /. Tests supply a disposable filesystem tree.
// No argument, environment variable or request can change a production path.
type files struct {
	root  string
	admin uint32
}

func (f files) path(name string) string { return filepath.Join(f.root, name) }

type id struct{ dev, ino uint64 }
type stamp struct {
	id
	changed syscall.Timespec
	size    int64
}

func identity(info os.FileInfo) stamp {
	st := info.Sys().(*syscall.Stat_t)
	return stamp{id{st.Dev, st.Ino}, st.Ctim, info.Size()}
}

// Require successful, bounded, no-follow enumeration. Reject both
// access and default ACLs, including extra entries masked by mode bits.
// A kernel without getxattr for ACLs can still enumerate present names.
func noACL(name string) bool {
	var names [4096]byte
	n, err := unix.Llistxattr(name, names[:])
	return err == nil && n >= 0 && n <= len(names) && !bytes.Contains(names[:n], []byte("system.posix_acl_"))
}

func (f files) trustedParents(path string) bool {
	for p := filepath.Dir(path); ; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != f.admin {
			return false
		}
		if p == f.root {
			return true
		}
		if p == "/" {
			return false
		}
	}
}

func (f files) directory(dir string, uid uint32, mode os.FileMode) (id, error) {
	p := f.path(dir)
	st, err := os.Lstat(p)
	if err != nil || st.Mode() != os.ModeDir|mode || st.Sys().(*syscall.Stat_t).Uid != uid ||
		!f.trustedParents(p) || !noACL(p) {
		return id{}, errEvidence
	}
	parent, err := os.Lstat(filepath.Dir(p))
	if err != nil || identity(st).dev != identity(parent).dev {
		return id{}, errEvidence
	}
	return identity(st).id, nil
}

func attribute(name string, uid uint32, mode os.FileMode, limit int64) (stamp, error) {
	st, err := os.Lstat(name)
	if err != nil {
		return stamp{}, err
	}
	meta := st.Sys().(*syscall.Stat_t)
	if st.Mode() != mode || !st.Mode().IsRegular() || meta.Nlink != 1 || meta.Uid != uid ||
		st.Size() < 0 || st.Size() > limit || !noACL(name) {
		return stamp{}, errEvidence
	}
	return identity(st), nil
}

// Never follow a replaced file, wait on a FIFO or accept a second link. Check
// the original directory separately before and after reading owner intents.
func readFile(name string, uid uint32, mode os.FileMode, limit int64) ([]byte, error) {
	before, err := attribute(name, uid, mode, limit)
	if err != nil {
		return nil, err
	}
	h, err := os.OpenFile(filepath.Clean(name), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, errEvidence
	}
	defer func() { _ = h.Close() }()
	info, err := h.Stat()
	if err != nil || identity(info) != before {
		return nil, errEvidence
	}
	b, err := io.ReadAll(io.LimitReader(h, limit+1))
	after, e := attribute(name, uid, mode, limit)
	if err != nil || e != nil || after != before || int64(len(b)) != before.size {
		return nil, errEvidence
	}
	return b, nil
}

func missing(name string) bool {
	_, err := os.Lstat(name)
	return errors.Is(err, os.ErrNotExist)
}

func (f files) approved(serviceGroup uint32) (approval, string, error) {
	var a approval
	p := f.path(privateDir + "/approval.json")
	st, err := os.Lstat(p)
	if err != nil || !f.trustedParents(p) || st.Sys().(*syscall.Stat_t).Gid != serviceGroup {
		return a, "", errEvidence
	}
	b, err := readFile(p, f.admin, 0440, 8192)
	b = bytes.TrimSuffix(b, []byte("\n"))
	if err != nil || !canonical(b, &a) || !a.valid() {
		return a, "", errEvidence
	}
	return a, digest(b), nil
}

func (f files) mandate() (mandate, error) {
	var m mandate
	p := f.path(privateDir + "/operator.json")
	if !f.trustedParents(p) {
		return m, errEvidence
	}
	b, err := readFile(p, f.admin, 0400, 4096)
	if err != nil || !canonical(bytes.TrimSuffix(b, []byte("\n")), &m) {
		return m, errEvidence
	}
	a, hash, err := f.approved(m.ServiceGroup)
	if err != nil || !m.matches(a, hash) {
		return m, errEvidence
	}
	return m, nil
}

// A previously hashed, unchanged root-owned inode is sufficient between
// polls. Any replacement, even a byte-identical one, loses custody.
func (f files) pin(name, hash string, binary bool, original stamp) (stamp, error) {
	p := f.path(name)
	mode, limit := os.FileMode(0644), int64(64<<10)
	if binary {
		mode, limit = 0755, 64<<20
	}
	info, err := attribute(p, f.admin, mode, limit)
	if err != nil || info.size == 0 || !f.trustedParents(p) {
		return stamp{}, errEvidence
	}
	if original != (stamp{}) {
		if info != original {
			return stamp{}, errEvidence
		}
		return info, nil
	}
	h, err := os.OpenFile(filepath.Clean(p), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return stamp{}, errEvidence
	}
	defer func() { _ = h.Close() }()
	handle, err := h.Stat()
	if err != nil || identity(handle) != info {
		return stamp{}, errEvidence
	}
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(h, limit+1))
	end, e := attribute(p, f.admin, mode, limit)
	if err != nil || e != nil || info != end || n != info.size || hex.EncodeToString(sum.Sum(nil)) != hash {
		return stamp{}, errEvidence
	}
	return info, nil
}

type custody struct {
	files
	m         mandate
	pins      [5]stamp
	dirs      [4]id
	claimPins [4]stamp
	staging   id
	stopPin   stamp
	markerPin stamp
}

func (c *custody) check() bool {
	m, err := c.mandate()
	if err != nil || m != c.m {
		return false
	}
	for i, v := range []struct{ name, hash string }{
		{operatorPath, m.Operator}, {binaryPath, m.Observer}, {unitDir + timer, timerSHA},
		{unitDir + service, serviceSHA}, {unitDir + watch, watchSHA},
	} {
		pin, err := c.pin(v.name, v.hash, i < 2, c.pins[i])
		if err != nil {
			return false
		}
		c.pins[i] = pin
	}
	for i, d := range []struct {
		name string
		uid  uint32
		mode os.FileMode
	}{
		{inboxDir, m.Owner, 0700}, {outputDir, c.admin, 0710}, {stopDir, m.Owner, 0755}, {ledgerDir, m.Service, 0700},
	} {
		ident, err := c.directory(d.name, d.uid, d.mode)
		if err != nil || (c.dirs[i] != (id{}) && ident != c.dirs[i]) {
			return false
		}
		c.dirs[i] = ident
	}
	st, err := os.Lstat(c.path(outputDir))
	return err == nil && st.Sys().(*syscall.Stat_t).Gid == m.Group
}

func (c *custody) intent(name string) (*intent, error) {
	if ident, err := c.directory(inboxDir, c.m.Owner, 0700); err != nil || ident != c.dirs[0] {
		return nil, errEvidence
	}
	b, err := readFile(c.path(inboxDir+"/"+name), c.m.Owner, 0600, 256)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var i intent
	if err != nil || !canonical(b, &i) || i.window != c.m.window || i.Issued <= 0 {
		return nil, errEvidence
	}
	return &i, nil
}

func (c *custody) start() (*signedStart, error) {
	// The commit rename is the publication point. Never parse either
	// private staging file while the authorized writer is still syncing.
	if dir, err := c.directory(inboxDir, c.m.Owner, 0700); err != nil || dir != c.dirs[0] {
		return nil, errEvidence
	}
	committed, err := readFile(c.path(inboxDir+"/start.request.committed"), c.m.Owner, 0600, 256)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var i signedStart
	if err != nil || !canonical(committed, &i) || !i.authenticated(c.m) {
		return nil, errEvidence
	}
	raw, err := readFile(c.path(inboxDir+"/start.request"), c.m.Owner, 0600, 256)
	if err != nil || !bytes.Equal(committed, raw) || !missing(c.path(inboxDir+"/start.request.pending")) {
		return nil, errEvidence
	}
	return &i, nil
}

func (c *custody) claimFiles() ([4]stamp, error) {
	var pins [4]stamp
	if dir, err := c.directory(outputDir, c.admin, 0710); err != nil || dir != c.dirs[1] {
		return pins, errEvidence
	}
	for index, name := range []string{inboxDir + "/start.request", inboxDir + "/start.request.committed", outputDir + "/start.claimed", outputDir + "/armed"} {
		uid, mode := c.m.Owner, os.FileMode(0600)
		if index >= 2 {
			uid, mode = c.admin, 0440
		}
		pin, err := attribute(c.path(name), uid, mode, 256)
		if err != nil {
			return pins, errEvidence
		}
		pins[index] = pin
	}
	return pins, nil
}

func (c *custody) bound(i signedStart) bool {
	pins, err := c.claimFiles()
	if err != nil || pins != c.claimPins {
		return false
	}
	current, err := c.start()
	if err != nil || current == nil || *current != i {
		return false
	}
	original, err := readFile(c.path(outputDir+"/start.claimed"), c.admin, 0440, 256)
	var claim signedStart
	if err != nil || !canonical(original, &claim) || claim != i {
		return false
	}
	raw, err := readFile(c.path(outputDir+"/armed"), c.admin, 0440, 256)
	var w armedCampaign
	if err != nil || !canonical(raw, &w) || w != (armedCampaign{c.m.window, c.m.Signer}) {
		return false
	}
	end, err := c.claimFiles()
	return err == nil && end == pins
}

// The only permitted temporary alias is the worker's no-replace link to
// the final path. A staging body can still be incomplete. Do not read it.
func (c *custody) stopStaging() error {
	if dir, err := c.directory(inboxDir, c.m.Owner, 0700); err != nil || dir != c.dirs[0] {
		return errEvidence
	}
	final := c.path(inboxDir + "/stop.request")
	pending := final + ".pending"
	info, err := os.Lstat(pending)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || info.Mode() != 0600 || info.Size() < 0 || info.Size() > 256 || !noACL(pending) {
		return errEvidence
	}
	meta, ident := info.Sys().(*syscall.Stat_t), identity(info).id
	if meta.Uid != c.m.Owner || meta.Nlink < 1 || meta.Nlink > 2 || ident.dev != c.dirs[0].dev ||
		c.stopPin != (stamp{}) || (c.staging != (id{}) && c.staging != ident) {
		return errEvidence
	}
	other, e := os.Lstat(final)
	if e == nil {
		if !os.SameFile(info, other) || other.Sys().(*syscall.Stat_t).Nlink != 2 {
			return errEvidence
		}
	} else if !errors.Is(e, os.ErrNotExist) || meta.Nlink != 1 {
		return errEvidence
	}
	c.staging = ident
	return errPublishing
}

// Staging immediately vetoes launch. Only its original, fully published
// inode can establish a request time. Never overwrite a failed read with
// a later staging observation or a replacement record.
func (c *custody) stop() (*intent, error) {
	if err := c.stopStaging(); err != nil {
		return nil, err
	}
	const name = "stop.request"
	path := c.path(inboxDir + "/" + name)
	before, err := attribute(path, c.m.Owner, 0600, 256)
	if errors.Is(err, os.ErrNotExist) {
		if c.staging != (id{}) || c.stopPin != (stamp{}) {
			return nil, errEvidence
		}
		return nil, c.stopStaging()
	}
	if err != nil || (c.staging != (id{}) && c.staging != before.id) || (c.stopPin != (stamp{}) && c.stopPin != before) {
		return nil, errEvidence
	}
	i, err := c.intent(name)
	if err != nil || i == nil {
		return nil, errEvidence
	}
	after, err := attribute(path, c.m.Owner, 0600, 256)
	if err != nil || before != after || c.stopStaging() != nil {
		return nil, errEvidence
	}
	c.stopPin = before
	return i, nil
}

func (c *custody) marker() (bool, error) {
	if ident, err := c.directory(stopDir, c.m.Owner, 0755); err != nil || ident != c.dirs[2] {
		return true, errEvidence
	}
	dir, err := os.OpenFile(c.path(stopDir), os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return true, errEvidence
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(2)
	if errors.Is(err, io.EOF) && len(names) == 0 && c.markerPin == (stamp{}) {
		return false, nil
	}
	if err != nil || len(names) != 1 || names[0] != "STOP" {
		return true, errEvidence
	}
	name := c.path(stopDir + "/STOP")
	st, err := os.Lstat(name)
	if err != nil || st.Mode() != os.ModeDir|0700 || st.Sys().(*syscall.Stat_t).Uid != c.m.Owner ||
		identity(st).dev != c.dirs[2].dev || !noACL(name) || (c.markerPin != (stamp{}) && identity(st) != c.markerPin) {
		return true, errEvidence
	}
	c.markerPin = identity(st)
	return true, nil
}

// Only the operator writes this root-controlled directory. The owner's
// private primary group has read/traverse access and no mutation authority.
func (c *custody) put(name string, value any, replace bool) error {
	b, err := json.Marshal(value)
	if err != nil || len(b) > 16384 {
		return errEvidence
	}
	id, err := c.directory(outputDir, c.admin, 0710)
	if err != nil || id != c.dirs[1] {
		return errEvidence
	}
	dir, err := os.OpenFile(c.path(outputDir), os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errEvidence
	}
	defer func() { _ = dir.Close() }()
	dest := c.path(outputDir + "/" + name)
	tmp := dest + ".new"
	h, err := os.OpenFile(filepath.Clean(tmp), os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return errEvidence
	}
	n, writeErr := h.Write(b)
	if writeErr != nil || n != len(b) || h.Chown(-1, int(c.m.Group)) != nil || h.Chmod(0440) != nil || h.Sync() != nil {
		_ = h.Close()
		return errEvidence
	}
	if h.Close() != nil {
		return errEvidence
	}
	flags := uint(unix.RENAME_NOREPLACE)
	if replace {
		flags = 0
	}
	fd := int(dir.Fd())
	if unix.Renameat2(fd, name+".new", fd, name, flags) != nil || dir.Sync() != nil {
		return errEvidence
	}
	return nil
}

func (c *custody) claim(i signedStart) error {
	dir, err := os.OpenFile(c.path(inboxDir), os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errEvidence
	}
	defer func() { _ = dir.Close() }()
	st, err := dir.Stat()
	if err != nil || identity(st).id != c.dirs[0] || dir.Sync() != nil {
		return errEvidence
	}
	if c.put("start.claimed", i, false) != nil {
		return errEvidence
	}
	c.claimPins, err = c.claimFiles()
	if err != nil || !c.bound(i) {
		return errEvidence
	}
	return nil
}

func (h *host) report(s snapshot) error {
	return h.put("snapshot.json", s, true)
}
