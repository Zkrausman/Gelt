package ai

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gelt/pkg/config"
	"golang.org/x/sys/unix"
)

// This owner record covers an entire closed set of liabilities for a
// bounded interval. It cannot be inferred from a balance, a first read,
// or an empty Stage 2 ledger. The referenced evidence stays in custody.
type shadowApproval struct {
	Authority    string    `json:"authority"`
	Revision     string    `json:"revision"`
	Mode         string    `json:"mode"`
	PaperBase    string    `json:"paper_base"`
	Account      string    `json:"paper_account"`
	Equity       string    `json:"flat_equity_usd"`
	From         time.Time `json:"from_utc"`
	Until        time.Time `json:"until_utc"`
	Month        string    `json:"utc_month"`
	Evidence     string    `json:"evidence_sha256"`
	FeedApproved bool      `json:"feed_approved_no_extra_charge"`
	Exclusive    bool      `json:"exclusive_writers"`
	Complete     bool      `json:"liabilities_complete"`
	LagCovered   bool      `json:"enforcement_lag_covered"`
	Clear        bool      `json:"no_overrun_or_pause"`
	Prior        int64     `json:"prior_local_microusd"`
	Other        int64     `json:"outside_microusd"`
	Limit        int64     `json:"aggregate_limit_microusd"`
}

var (
	shadowCommit    = regexp.MustCompile("^[0-9a-f]{40}$")
	shadowEvidence  = regexp.MustCompile("^[0-9a-f]{64}$")
	shadowAccountID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
)

func (a shadowApproval) inWindow(at time.Time) bool {
	return !at.Before(a.From) && at.Before(a.Until) && at.UTC().Format("2006-01") == a.Month
}

func (a shadowApproval) room(spent int64) bool {
	return spent >= 0 && spent <= aiGrossMonthlyLimitMicroUSD && a.Prior >= 0 &&
		a.Prior <= aiGrossMonthlyLimitMicroUSD-spent && cryptoHeadroom(a.Limit, a.Other, a.Prior+spent) > 0
}

func (a shadowApproval) digest() []byte {
	b, _ := json.Marshal(a) // only called for a successfully round-tripped record
	digest := sha256.Sum256(b)
	return digest[:]
}

func (a shadowApproval) equity() float64 {
	equity, err := strconv.ParseFloat(a.Equity, 64)
	if err != nil {
		return 0
	}
	return equity
}

func (c cryptoShadowCommand) approval(at time.Time) (shadowApproval, error) {
	var a shadowApproval
	raw, err := shadowPrivateInput(c.approvalPath, 8192)
	if err != nil || json.Unmarshal(raw, &a) != nil {
		return shadowApproval{}, errShadowApproval
	}
	// Strict, explicit encoding also rejects aliases, nulls, omitted zero
	// amounts and duplicate keys. Neither a hash nor these declarations
	// authenticates the provider's cap. That is an independent owner gate.
	b, err := json.Marshal(a)
	_, baseErr := config.NormalizePaperAlpacaBaseURL(a.PaperBase)
	if err != nil || !bytes.Equal(bytes.TrimSuffix(raw, []byte("\n")), b) ||
		a.Authority != "FLEET-467/paper-observation-only" || a.Mode != "paper" || baseErr != nil ||
		!shadowCommit.MatchString(a.Revision) || a.Revision != c.revision ||
		!shadowAccountID.MatchString(a.Account) || a.Account == "00000000-0000-0000-0000-000000000000" ||
		len(a.Equity) > 48 || !cryptoEquity.MatchString(a.Equity) || a.equity() <= 0 ||
		a.From.Location() != time.UTC || a.Until.Location() != time.UTC ||
		!a.inWindow(at) || a.From.Format("2006-01") != a.Month || a.Until.Add(-time.Nanosecond).Format("2006-01") != a.Month ||
		!shadowEvidence.MatchString(a.Evidence) || a.Evidence == strings.Repeat("0", 64) ||
		!a.FeedApproved || !a.Exclusive || !a.Complete || !a.LagCovered || !a.Clear || !a.room(0) {
		return shadowApproval{}, errShadowApproval
	}
	return a, nil
}

// Inputs live at fixed, independently administered locations. Do not
// follow links or block on a device, pipe or socket. The approval may be
// root:service-group 0440. Credential files must be private to this uid.
func shadowPrivateInput(path string, limit int64) ([]byte, error) {
	if !canonicalShadowPath(path) {
		return nil, errShadowApproval
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errShadowApproval
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
		return nil, errShadowApproval
	}
	st := info.Sys().(*syscall.Stat_t)
	private := int(st.Uid) == os.Geteuid() && (info.Mode() == 0400 || info.Mode() == 0600)
	switch path {
	case shadowApprovalPath:
		private = st.Uid == 0 && info.Mode() == 0440
	case shadowCredentialDir + "paper-key", shadowCredentialDir + "paper-secret":
		private = int(st.Uid) == os.Geteuid() && info.Mode() == 0400
		if st.Uid == 0 && info.Mode() == 0440 {
			var acl [44]byte
			n, err := unix.Fgetxattr(int(f.Fd()), "system.posix_acl_access", acl[:])
			private = err == nil && n == len(acl) && shadowCredentialACL(acl[:], os.Geteuid())
		}
	}
	if st.Nlink != 1 || !private {
		return nil, errShadowApproval
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errShadowApproval
	}
	return data, nil
}

// systemd LoadCredential prefers a root-owned file with a single named
// user ACL. The group bits in stat report the ACL mask, not group access.
// Match exactly the Linux POSIX ACL v2 header and five little-endian entries
// (owner, named service user, owning group, mask, other). No extra readers.
func shadowCredentialACL(data []byte, uid int) bool {
	const undefined = 0xffffffff
	const read = 4
	order := binary.LittleEndian
	if len(data) != 44 || order.Uint32(data) != 2 {
		return false
	}
	for i, entry := range []struct {
		tag, perm uint16
		id        int64
	}{
		{1, read, undefined}, {2, read, int64(uid)}, {4, 0, undefined}, {16, read, undefined}, {32, 0, undefined},
	} {
		b := data[4+i*8:]
		if order.Uint16(b) != entry.tag || order.Uint16(b[2:]) != entry.perm || int64(order.Uint32(b[4:])) != entry.id {
			return false
		}
	}
	return true
}

func canonicalShadowPath(path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && filepath.IsAbs(path) && path == resolved
}

func shadowPrivateRoot(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !canonicalShadowPath(path) || fi.Mode() != os.ModeDir|0700 ||
		int(fi.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return false
	}
	// The journal implementation opens these two cooperative locks with
	// O_CREATE. Reject pre-existing aliases and special files first.
	for _, name := range []string{shadowLock, shadowControl + ".lock"} {
		if _, err := shadowFileID(filepath.Join(path, name)); err != nil && !os.IsNotExist(err) {
			return false
		}
	}
	return true
}
