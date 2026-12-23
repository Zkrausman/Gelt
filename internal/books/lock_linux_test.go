package books

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"gelt/pkg/shadow"
)

func TestBooksAndShadowKeepPaperLockIdentity(t *testing.T) {
	j := edgeJournal(t)
	path := filepath.Join(j.Dir, "paper")
	store := shadow.NewStore(path, "")
	root, err := os.OpenRoot(j.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for name, lock := range map[string]func(func() error) error{"books": j.lock, "shadow": store.WithPaperRunnerLock} {
		t.Run(name, func(t *testing.T) {
			sentinel := errors.New("callback")
			err := lock(func() error {
				// A separate descriptor must contend on the original on-disk name.
				f, err := root.OpenFile("paper.paper-runner.lock.lock", os.O_RDWR, 0)
				if err != nil {
					return err
				}
				defer func() { _ = f.Close() }()
				if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
					t.Fatalf("expected lock contention, got %v", err)
				}
				return sentinel
			})
			if err != sentinel {
				t.Fatalf("callback error changed: %v", err)
			}
		})
	}
}
