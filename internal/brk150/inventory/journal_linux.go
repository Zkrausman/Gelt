// Package inventory journals BRK150 paper BTC ownership. It has no order transport.
package inventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"gelt/pkg/shadow"
)

var ErrHold = errors.New("BTC inventory requires reconciliation")

// Journal uses a dedicated private directory, stable across run renewals.
type Journal struct{ Dir, Account string }

type ledger struct {
	Account  string
	Managed  int64
	Orders   []Receipt
	Conflict bool
}

const filename = "brk150-btc.json"

// Init is only for explicit first provisioning. Never initialize on recovery.
func (j Journal) Init() error {
	return j.lock(func() error {
		entries, err := os.ReadDir(j.Dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "paper.paper-runner.lock.lock" {
			return ErrHold
		}
		return j.save(ledger{Account: j.Account})
	})
}

func (j Journal) lock(fn func() error) error {
	st, err := os.Lstat(j.Dir)
	if err != nil || !filepath.IsAbs(j.Dir) || !validID(j.Account) || !st.IsDir() || st.Mode().Perm() != 0700 || int(st.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return ErrHold
	}
	return shadow.NewStore(filepath.Join(j.Dir, "paper"), "").WithPaperRunnerLock(fn)
}

func encode(l ledger) []byte {
	data, _ := json.Marshal(l)
	sum := sha256.Sum256(data)
	return append(sum[:], data...)
}

func (j Journal) update(fn func(*ledger) error) error {
	return j.lock(func() error {
		path := filepath.Join(j.Dir, filename)
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
			return ErrHold
		}
		// #nosec G304 -- fixed name inside owner-only directory.
		data, err := os.ReadFile(path)
		var l ledger
		if err != nil || len(data) <= sha256.Size || json.Unmarshal(data[sha256.Size:], &l) != nil || l.Account != j.Account || !bytes.Equal(data, encode(l)) {
			return ErrHold
		}
		if err := fn(&l); err != nil {
			return err
		}
		if bytes.Equal(data, encode(l)) {
			return nil
		}
		return j.save(l)
	})
}

func (j Journal) save(l ledger) error {
	root, err := os.OpenRoot(j.Dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	// A killed writer may leave a staging file. Only the atomically
	// published snapshot is authoritative, so never reuse a staging name.
	f, err := os.CreateTemp(j.Dir, filename+".new-*")
	if err != nil {
		return err
	}
	_, writeErr := f.Write(encode(l))
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := root.Rename(filepath.Base(f.Name()), filename); err != nil {
		return err
	}
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func client(account, slot string) string {
	return fmt.Sprintf("btc-%.20x", sha256.Sum256([]byte("BRK150\x00"+account+"\x00"+slot)))
}

// ClientID lets the paper adapter persist the same intent before reserving.
// Knowing the ID never grants submission authority.
func (j Journal) ClientID(slot string) string { return client(j.Account, slot) }
