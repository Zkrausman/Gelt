// Package books runs offline BTC/USD shadow books. It has no order transport.
package books

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"gelt/internal/journallock"
)

var ErrHold = errors.New("shadow admission held")

const file = "synthetic-books.json"
const provisioned = "account-provisioned"

type Journal struct{ Dir, Account string }

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func encode(s *State) ([]byte, error) {
	b, err := json.Marshal(s)
	sum := sha256.Sum256(b)
	return append(sum[:], b...), err
}

// One account, one permanent private root. Init is never called on recovery.
func (j Journal) Init(plan Plan) error {
	return j.lock(func() error {
		entries, err := os.ReadDir(j.Dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "paper.paper-runner.lock.lock" {
			return ErrHold
		}
		s, err := initialize(j.Account, plan)
		if err != nil {
			return err
		}
		// A missing snapshot must never look like a fresh account. Create
		// this marker exclusively before publishing the initial snapshot.
		// The directory sync in save commits both before any grant.
		if err := os.Mkdir(filepath.Join(j.Dir, provisioned), 0700); err != nil {
			return err
		}
		return j.save(s)
	})
}

func (j Journal) lock(fn func() error) error {
	st, err := os.Lstat(j.Dir)
	if err != nil || !filepath.IsAbs(j.Dir) || !id.MatchString(j.Account) || !st.IsDir() || st.Mode().Perm() != 0700 || int(st.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return ErrHold
	}
	return journallock.WithPaperRunnerLock(filepath.Join(j.Dir, "paper"), fn)
}

func (j Journal) update(fn func(*State) error) error {
	return j.lock(func() error {
		marker, err := os.Lstat(filepath.Join(j.Dir, provisioned))
		if err != nil || !marker.IsDir() || marker.Mode().Perm() != 0700 {
			return ErrHold
		}
		path := filepath.Join(j.Dir, file)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return ErrHold
		}
		// #nosec G304 -- fixed filename in validated owner-only root.
		raw, err := os.ReadFile(path)
		var s State
		if err != nil || len(raw) <= 32 || json.Unmarshal(raw[32:], &s) != nil || s.Account != j.Account {
			return ErrHold
		}
		canonical, err := encode(&s)
		if err != nil || !bytes.Equal(raw, canonical) {
			return ErrHold
		}
		if err = fn(&s); err != nil {
			return err
		}
		after, err := encode(&s)
		if err != nil || bytes.Equal(after, raw) {
			return err
		}
		return j.save(&s)
	})
}

func (j Journal) save(s *State) error {
	b, err := encode(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(j.Dir, file+".new-*")
	if err != nil {
		return err
	}
	_, writeErr := f.Write(b)
	if err = errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(j.Dir, file)); err != nil {
		return err
	}
	return j.syncDir()
}

func (j Journal) syncDir() error {
	d, err := os.Open(j.Dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (j Journal) Read() (State, error) {
	var out State
	err := j.update(func(s *State) error { out = *s; return nil })
	return out, err
}

func (j Journal) Stop() error { return j.update(func(s *State) error { s.Stopped = true; return nil }) }

// Pause is only for static, pre-allocation fixtures.
func (j Journal) Pause(strategy string, paused bool) error {
	return j.update(func(s *State) error {
		b := s.Books[strategy]
		if b == nil || b.Allocation != nil {
			return ErrHold
		}
		b.Paused = paused
		return nil
	})
}
