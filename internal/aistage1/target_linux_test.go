//go:build legacy_parked

package aistage1

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestStage1Ext4Mount(t *testing.T) {
	const mounts = "420 1 1:2 / /other rw - ext4 /dev/fixture rw\n" +
		"42 1 1:3 / /target rw shared:1 - ext4 /dev/selected rw\n"
	if !ext4MountID(strings.NewReader(mounts), 42) {
		t.Fatal("missing selected ext4 mount")
	}
	for _, s := range []string{"", "42 1 1:3 / /target rw ext4\n",
		strings.Replace(mounts, "42 ", "421 ", 1),
		strings.ReplaceAll(mounts, " - ext4 ", " - ext3 "),
		strings.ReplaceAll(mounts, " - ext4 ", " - ext4dev ")} {
		if ext4MountID(strings.NewReader(s), 42) {
			t.Fatal("accepted missing or mismatched mount")
		}
	}
}

func TestStage1ReleaseSelection(t *testing.T) {
	never := func() ([]byte, error) {
		t.Fatal("incomplete or wrong destination read installation identity")
		return nil, os.ErrInvalid
	}
	p := reviewedParent()
	if p != (persistentParent{uid: 1000, fsType: unix.EXT4_SUPER_MAGIC}) ||
		approvedPathSHA256 != "1353df032f3d3c010b208133ffb2584a75677f5aad5b3c37b4951d7e9c838630" ||
		p.matchesTarget(approvedPathSHA256, 1000, never) {
		t.Fatal("unexpected or armed provisioning release")
	}
	// Isolated synthetic values. Never read the workstation identifier or
	// use a disposable directory as the production target.
	raw := []byte("00112233445566778899aabbccddeeff\n")
	p.installation = installationDigest(raw)
	if fmt.Sprintf("%x", p.installation) != "38091b204eb51b8c4a10b9e848e6d37086800159d909e36a45b5db01b7a09c5f" {
		t.Fatal("unexpected installation digest")
	}
	p.path, p.device, p.inode = "/fixture/private-parent", 1, 2
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(p.path)))
	identity := func() ([]byte, error) { return raw, nil }
	if !p.matchesTarget(digest, 1000, identity) || p.matchesTarget(approvedPathSHA256, 1000, never) ||
		p.matchesTarget(digest, 1001, never) || p.matchesTarget(digest, 1000, func() ([]byte, error) { return raw, os.ErrInvalid }) {
		t.Fatal("installation or target mismatch not enforced")
	}
	for _, invalid := range []string{"", "uninitialized\n", "00000000000000000000000000000000\n",
		"zz112233445566778899aabbccddeeff\n", "ff112233445566778899aabbccddeeff\n", string(raw) + "\n"} {
		if p.matchesTarget(digest, 1000, func() ([]byte, error) { return []byte(invalid), nil }) {
			t.Fatal("accepted missing, malformed or different installation")
		}
	}
	for _, change := range []func(*persistentParent){
		func(q *persistentParent) { q.path += "/." },
		func(q *persistentParent) { q.uid++ },
		func(q *persistentParent) { q.fsType = unix.TMPFS_MAGIC },
		func(q *persistentParent) { q.installation = [32]byte{} },
		func(q *persistentParent) { q.device = 0 },
		func(q *persistentParent) { q.inode = 0 },
	} {
		q := p
		change(&q)
		if q.matchesTarget(digest, q.uid, never) {
			t.Fatal("incomplete or wrong pin accepted")
		}
	}
}

func TestStage1PinnedParentBeforeCredential(t *testing.T) {
	a := fixture(t)
	for name, change := range map[string]func(*persistentParent){
		"uid":        func(p *persistentParent) { p.uid++ },
		"device":     func(p *persistentParent) { p.device++ },
		"inode":      func(p *persistentParent) { p.inode++ },
		"filesystem": func(p *persistentParent) { p.fsType++ },
	} {
		t.Run(name, func(t *testing.T) {
			b := a
			change(&b.parent)
			b.reviewedScope = b.scope()
			result, err := run(t.Context(), b, nil, nil, nil)
			if err != errDenied || result != (Result{Status: "denied"}) {
				t.Fatal("valid ledger accepted at wrong parent")
			}
		})
	}
	// A different private parent at the same path must fail even with the
	// original child and database, which still reproduce the ledger digest.
	l := openTestLedger(t, a)
	grant, err := l.reserve(t.Context(), campaignID, campaignLimit, at)
	if err != nil {
		t.Fatal(err)
	}
	old := a.parent.path + ".previous"
	if err := os.Rename(a.parent.path, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(a.parent.path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(old, "stage1"), filepath.Join(a.parent.path, "stage1")); err != nil {
		t.Fatal(err)
	}
	var nonce string
	if err := l.db.QueryRow("SELECT ledger_nonce FROM stage1_control").Scan(&nonce); err != nil {
		t.Fatal(err)
	}
	if id, err := ledgerIdentity(a.parent.path, nonce); err != nil || id != a.ledgerID {
		t.Fatal("test changed existing ledger identity")
	}
	if l.consume(t.Context(), grant, func() time.Time { return at }) == nil {
		t.Fatal("consumed after the parent identity changed")
	}
	checkState(t, l, "reserved", campaignLimit, 0, 0, 0, 0)
	if _, err := os.Lstat(filepath.Join(a.parent.path, attemptFile)); !os.IsNotExist(err) {
		t.Fatal("unexpected attempt marker")
	}
}
