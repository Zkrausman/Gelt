//go:build gelt_btc_paper

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type instant struct {
	UTC   time.Time
	Boot  int64
	Epoch string
}

func clock() instant {
	var ts unix.Timespec
	id, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || len(id) == 0 || unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts) != nil {
		return instant{}
	}
	return instant{time.Now().UTC(), ts.Nano(), digest(id)}
}

type plan struct {
	Account, Release, Qty, Price, MaxFeeUSD, CapUSD, Cash string
	Start                                                 instant
	End                                                   time.Time
}

func (m plan) bytes() []byte { b, _ := json.Marshal(m); return b }

func (m plan) approval() string { return digest(m.bytes()) }

func (m plan) client() string { return "btc-" + m.approval()[:40] }

func (m plan) valid() bool {
	if !validID(m.Account) || len(m.Release) != sha256.Size*2 || m.Start.Epoch == "" || m.Start.Boot <= 0 || m.Start.UTC.IsZero() ||
		m.End.Location() != time.UTC || !m.End.After(m.Start.UTC) || m.End.After(m.Start.UTC.Add(24*time.Hour)) {
		return false
	}
	for _, v := range []string{m.Qty, m.Price, m.MaxFeeUSD, m.CapUSD, m.Cash} {
		if n := num(v); n == nil || n.Sign() <= 0 {
			return false
		}
	}
	full := new(big.Rat).Mul(num(m.Qty), num(m.Price))
	return full.Add(full, num(m.MaxFeeUSD)).Cmp(num(m.CapUSD)) <= 0 && num(m.CapUSD).Cmp(num(m.Cash)) <= 0
}

func (m plan) remaining(now instant) time.Duration {
	if !m.valid() {
		return 0
	}
	return remainingWindow(m.Start, m.End, now)
}

func remainingWindow(start instant, end time.Time, now instant) time.Duration {
	elapsed := time.Duration(now.Boot - start.Boot)
	if now.Boot < start.Boot || now.Epoch != start.Epoch || elapsed < 0 || now.UTC.Before(start.UTC) || !now.UTC.Before(end) {
		return 0
	}
	return min(end.Sub(now.UTC), end.Sub(start.UTC)-elapsed)
}

// One permanent slot for this owner, not a caller-selected campaign path.
// All cooperating invocations serialize only local changes, never HTTP.
type store struct{ dir *os.File }

func openStore(home string) (store, error) {
	return openPrivateDir(filepath.Join(home, ".gelt-btc-paper-once"))
}

func openPrivateDir(path string) (store, error) {
	home := filepath.Dir(path)
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return store{}, errHold
	}
	// #nosec G304 -- fixed slot in the OS owner home, final links refused and owner checked.
	dir, err := os.OpenFile(path, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return store{}, errHold
	}
	var st unix.Stat_t
	if unix.Fstat(int(dir.Fd()), &st) != nil || st.Mode&0777 != 0700 || int(st.Uid) != os.Getuid() || os.Getuid() != os.Geteuid() {
		_ = dir.Close()
		return store{}, errHold
	}
	// #nosec G304 -- fsync only the OS owner home.
	parent, err := os.Open(home)
	if err != nil {
		_ = dir.Close()
		return store{}, errHold
	}
	defer func() { _ = parent.Close() }()
	if parent.Sync() != nil {
		_ = dir.Close()
		return store{}, errHold
	}
	return store{dir}, nil
}

func (s store) locked(fn func() error) error {
	if unix.Flock(int(s.dir.Fd()), unix.LOCK_EX) != nil {
		return errHold
	}
	defer func() { _ = unix.Flock(int(s.dir.Fd()), unix.LOCK_UN) }()
	return fn()
}

func (s store) absent(name string) bool {
	var st unix.Stat_t
	return unix.Fstatat(int(s.dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW) == syscall.ENOENT
}

// A partial file burns its slot. Never truncate, repair or recreate it.
func (s store) once(name string, b []byte) error {
	fd, err := unix.Openat(int(s.dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errHold
	}
	f := os.NewFile(uintptr(fd), name)
	n, writeErr := f.Write(b)
	syncErr := f.Sync()
	closeErr := f.Close()
	if s.dir.Sync() != nil || writeErr != nil || n != len(b) || syncErr != nil || closeErr != nil {
		return errHold
	}
	return nil
}

func (s store) read(name string) []byte {
	fd, err := unix.Openat(int(s.dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	limit := int64(4096)
	if name == "seed" {
		limit = 16384
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() > limit {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) != st.Size() {
		return nil
	}
	return b
}

func (s store) stop() error {
	return s.locked(func() error {
		var st unix.Stat_t
		switch unix.Fstatat(int(s.dir.Fd()), "stop", &st, unix.AT_SYMLINK_NOFOLLOW) {
		case nil:
			return s.dir.Sync()
		case syscall.ENOENT:
			return s.once("stop", []byte("stop"))
		default:
			return errHold
		}
	})
}

func (s store) load(pin, release string) (plan, error) {
	var m plan
	raw := s.read("plan")
	if digest(raw) != pin || json.Unmarshal(raw, &m) != nil || !m.valid() || m.Release != release || !bytes.Equal(m.bytes(), raw) {
		return plan{}, errHold
	}
	return m, nil
}

func (m plan) intent() []byte {
	return []byte(fmt.Sprintf("%s\n%s\n%s\n%s", m.approval(), m.CapUSD, m.client(), m.payload()))
}

// Keep a monotonic cumulative floor across restarts. A partial record,
// conflicting broker ID or lower subsequent fill never permits release.
func (s store) bind(o order) error {
	return s.locked(func() error {
		raw, _ := json.Marshal(o)
		for n := 0; n < 1024; n++ {
			name := fmt.Sprintf("observation-%04d", n)
			if s.absent(name) {
				return s.once(name, raw)
			}
			var prior order
			if json.Unmarshal(s.read(name), &prior) != nil || num(prior.Filled) == nil {
				return errHold
			}
			if prior.ID != o.ID {
				_ = s.once("conflict", raw)
				return errHold
			}
			if num(prior.Filled).Cmp(num(o.Filled)) > 0 || prior.terminal() && (o.Status != prior.Status || !same(o.Filled, num(prior.Filled))) {
				// Preserve contradictory evidence even if the next snapshot
				// reverts to the earlier terminal quantity.
				_ = s.once("conflict", raw)
				return errHold
			}
			if prior == o && s.absent(fmt.Sprintf("observation-%04d", n+1)) {
				return nil
			}
		}
		return errHold
	})
}

func activityName(id string) string { return "activity-" + digest([]byte(id)) }

// Pin even a partial scan. Later pages and cold inspections cannot quietly
// replace an execution or fee that was seen before a timeout.
func (s store) remember(name, economics string) bool {
	return s.locked(func() error {
		if s.absent(name) {
			return s.once(name, []byte(economics))
		}
		if string(s.read(name)) != economics {
			_ = s.once("conflict", []byte(name))
			return errHold
		}
		return nil
	}) == nil
}

// Serialize the release check with all cooperating observation writers.
func (s store) consistent(seen map[string]string) bool {
	return s.locked(func() error {
		if !s.absent("conflict") {
			return errHold
		}
		fd, err := unix.Openat(int(s.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return errHold
		}
		d := os.NewFile(uintptr(fd), ".")
		defer func() { _ = d.Close() }()
		names, err := d.Readdirnames(-1)
		if err != nil {
			return errHold
		}
		for _, name := range names {
			if strings.HasPrefix(name, "activity-") && (seen[name] == "" || string(s.read(name)) != seen[name]) {
				return errHold
			}
		}
		return nil
	}) == nil
}

func (s store) conflict(evidence string) {
	_ = s.locked(func() error { return s.once("conflict", []byte(evidence)) })
}
