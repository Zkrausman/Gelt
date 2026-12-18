package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/ai"
	"gelt/pkg/shadow"
	"golang.org/x/sys/unix"
)

// The production binary links neither the trading stack nor a budget
// writer. Construct the pinned #292 schema only under t.TempDir.
const fixtureSchema = `CREATE TABLE crypto_stage2 (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		approval BLOB NOT NULL CHECK (length(approval) = 32),
		file_id TEXT NOT NULL,
		account_pending INTEGER NOT NULL CHECK (account_pending IN (0,1)),
		settled_floor INTEGER NOT NULL CHECK (settled_floor >= 0),
		reservations INTEGER NOT NULL CHECK (reservations >= 0),
		last_slot INTEGER NOT NULL CHECK (last_slot >= 0 AND last_slot % 300 = 0),
		observations INTEGER NOT NULL CHECK (observations >= 0),
		last_hash BLOB,
		CHECK ((last_slot = 0 AND observations = 0 AND last_hash IS NULL) OR
			(last_slot > 0 AND observations > 0 AND last_hash IS NOT NULL AND length(last_hash) = 32))
	) STRICT;
	CREATE TABLE crypto_observations (
		slot_end INTEGER PRIMARY KEY CHECK (slot_end > 0 AND slot_end % 300 = 0),
		receipt TEXT NOT NULL
	) STRICT;
CREATE TRIGGER shadow_reservation AFTER INSERT ON ai_budget_reservations BEGIN
			UPDATE crypto_stage2 SET reservations=reservations+1 WHERE singleton=1;
		END;
CREATE TRIGGER shadow_settlement AFTER UPDATE OF spent_microusd ON ai_monthly_budget
		WHEN NEW.spent_microusd > OLD.spent_microusd BEGIN
			UPDATE crypto_stage2 SET settled_floor=settled_floor+(NEW.spent_microusd-OLD.spent_microusd)
			WHERE singleton=1;
		END;
CREATE TRIGGER observer_no_reserve BEFORE INSERT ON ai_budget_reservations BEGIN
			SELECT RAISE(ABORT, 'observer only');
		END`

type evidenceFixture struct {
	inspector
	a    approval
	hash [32]byte
	t    *testing.T
}

func evidenceSetup(t *testing.T) *evidenceFixture {
	t.Helper()
	f := localFiles(t)
	a := fixtureApproval()
	raw := encoded(t, a)
	e := &evidenceFixture{inspector{f, f.admin, localID(os.Getegid())}, a, sha256.Sum256(raw), t}
	write(t, f.path(privateDir+"/approval.json"), raw, 0440)
	for _, n := range []string{runnerLock, controlFile + ".lock"} {
		write(t, e.name(n), nil, 0600)
	}
	sw := false
	control := shadow.PaperRunnerControlState{SchemaVersion: 1, Initialized: true, AccountID: a.Account, UpdatedAt: a.From,
		SessionDate: a.From.Format(time.DateOnly), DayStartEquityUSD: 100.65, HighWaterEquityUSD: 100.65, OperatorKillSwitchLatched: &sw}
	b, err := json.MarshalIndent(control, "", "  ")
	must(t, err)
	write(t, e.name(controlFile), b, 0600)
	header := a.From.AppendFormat(bytes.Clone(e.hash[:]), "2006-01-02T15:04:05.000000000Z")
	binding := fmt.Appendf(bytes.Clone(header), "/%s/%g", a.Account, 100.65)
	for _, key := range []string{runnerLock, controlFile + ".lock"} {
		info, err := os.Lstat(e.name(key))
		must(t, err)
		st := identity(info)
		binding = fmt.Appendf(binding, "/%d/%d/%d/%d", st.dev, st.ino, st.changed.Sec, st.changed.Nsec)
	}
	final := sha256.Sum256(binding)
	write(t, e.name("campaign.ready"), append(header, final[:]...), 0600)
	name := e.name("stage2.sqlite")
	write(t, name, nil, 0600)
	s, err := ai.NewBudgetStore(name)
	must(t, err)
	must(t, s.Close())
	e.edit(fixtureSchema)
	info, err := os.Lstat(name)
	must(t, err)
	ident := identity(info)
	e.edit("INSERT INTO ai_monthly_budget VALUES (?,0,0)", a.Month)
	e.edit("INSERT INTO crypto_stage2 VALUES(1,?,?,0,0,0,0,0,NULL)", e.hash[:], fmt.Sprintf("%d/%d", ident.dev, ident.ino))
	return e
}

func (e *evidenceFixture) edit(query string, args ...any) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.name("stage2.sqlite"))
	must(e.t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec(query, args...)
	must(e.t, err)
	must(e.t, db.Close())
}

func (e *evidenceFixture) claim() *os.File {
	e.t.Helper()
	name := e.name("campaign.used")
	must(e.t, os.Rename(e.name("campaign.ready"), name))
	h, err := os.Open(filepath.Clean(name))
	must(e.t, err)
	must(e.t, unix.Flock(int(h.Fd()), unix.LOCK_EX|unix.LOCK_NB))
	return h
}
func (e *evidenceFixture) check(state string, at time.Time, ok bool) inspection {
	e.t.Helper()
	before, err := os.Lstat(e.name("stage2.sqlite"))
	must(e.t, err)
	v, err := e.inspect(e.t.Context(), state, at)
	if (err == nil) != ok {
		e.t.Fatalf("inspection %s err=%v wanted success=%t", state, err, ok)
	}
	after, err := os.Lstat(e.name("stage2.sqlite"))
	must(e.t, err)
	if identity(before) != identity(after) {
		e.t.Fatal("inspection mutated ledger")
	}
	return v
}

func sample(a approval) receipt {
	slot := a.From.Add(2 * time.Minute)
	at := func(n time.Duration) time.Time { return slot.Add(n * time.Second) }
	return receipt{3135, 0, "unknown", revision, slot, at(30), at(31), at(32), at(33), at(34), at(35), "95000.123400", "3250.0001"}
}

func TestReceiptInspectionLifecycle(t *testing.T) {
	e := evidenceSetup(t)
	e.check(prepared, e.a.From, true)
	h := e.claim()
	raw := encoded(t, sample(e.a))
	hash := sha256.Sum256(raw)
	slot := e.a.From.Add(2 * time.Minute).Unix()
	e.edit("INSERT INTO crypto_observations VALUES(?,?)", slot, string(raw))
	e.edit("UPDATE crypto_stage2 SET observations=1,last_slot=?,last_hash=?", slot, hash[:])
	at := e.a.From.Add(3 * time.Minute)
	s := shadow.NewStore(e.name("paper"), "")
	c, err := s.LoadCryptoReplayControl()
	must(t, err)
	c.UpdatedAt = sample(e.a).Collected
	must(t, s.SavePaperRunnerControl(c))
	v := e.check(active, at, true)
	if v.Data.Count != 1 || v.Data.Last != slot || *v.Data.Receipt != string(raw) || *v.Data.Hash != digest(raw) {
		t.Fatal("projection changed")
	}
	e.edit("UPDATE crypto_observations SET receipt='{}'")
	e.check(active, at, false)
	e.edit("UPDATE crypto_observations SET receipt=?", string(raw))
	must(t, h.Close())
	e.check(active, at, false)
	write(t, e.name("campaign.halt"), []byte("attempted\n"), 0600)
	e.check(terminal, e.a.Until, false)
	must(t, s.LatchPaperRunnerLockout(e.a.Until, "operator_kill_switch"))
	e.check(terminal, e.a.Until, true)
	must(t, os.Remove(e.name("campaign.halt")))
	e.check(terminal, e.a.Until, false)
}

func TestNoProjectionForUnknownOrPopulatedState(t *testing.T) {
	for _, q := range []string{
		"UPDATE crypto_stage2 SET account_pending=1", "UPDATE crypto_stage2 SET settled_floor=1",
		"UPDATE crypto_stage2 SET reservations=1", "UPDATE crypto_stage2 SET file_id='foreign'",
		"UPDATE crypto_stage2 SET approval=zeroblob(32)", "UPDATE ai_monthly_budget SET spent_microusd=1",
		"UPDATE ai_monthly_budget SET reserved_microusd=1", "DELETE FROM ai_monthly_budget",
		"UPDATE ai_budget_admission_state SET paused=1", "DELETE FROM ai_budget_admission_state",
		"DROP TRIGGER observer_no_reserve", "INSERT INTO ai_budget_overrun_latches VALUES ('fixture',1,2)",
	} {
		t.Run(q, func(t *testing.T) { e := evidenceSetup(t); e.edit(q); e.check(prepared, e.a.From, false) })
	}
	for _, name := range []string{runnerLock, controlFile + ".lock", controlFile, "campaign.ready"} {
		t.Run(name, func(t *testing.T) {
			e := evidenceSetup(t)
			must(t, os.Rename(e.name(name), e.name("saved")))
			e.check(prepared, e.a.From, false)
			if !missing(e.name(name)) {
				t.Fatal("evidence recreated")
			}
			write(t, e.name(name), nil, 0600)
			e.check(prepared, e.a.From, false)
		})
	}
}

func TestExactRowLimits(t *testing.T) {
	a := fixtureApproval()
	r := sample(a)
	r.Admitted = r.Started.Add(80 * time.Second)
	raw := string(encoded(t, r))
	valid := func(b string) bool { return validRow(a, a.Until, r.Slot.Unix(), b) }
	if !valid(raw) {
		t.Fatal("exact 80s lost")
	}
	for _, change := range [][2]string{{"14:00:30Z", "14:00:29.999999999Z"}, {"14:01:50Z", "14:01:50.000000001Z"},
		{"3135", "0"}, {"unknown", "zero"}, {"95000.123400", "1e3"}, {"3250.0001", "0"}, {revision, strings.Repeat("7", 40)}} {
		if valid(strings.Replace(raw, change[0], change[1], 1)) {
			t.Fatalf("accepted %q", change[1])
		}
	}
}

func TestStrictPrivateFiles(t *testing.T) {
	f := localFiles(t)
	name := f.path(inboxDir + "/intent")
	write(t, name, []byte("abc"), 0600)
	if _, err := readFile(name, f.admin, 0600, 3); err != nil {
		t.Fatal(err)
	}
	other := f.path(inboxDir + "/alias")
	must(t, os.Link(name, other))
	if _, err := readFile(name, f.admin, 0600, 3); err == nil {
		t.Fatal("hard link")
	}
	must(t, os.Remove(other))
	must(t, os.Symlink(name, other))
	if _, err := readFile(other, f.admin, 0600, 3); err == nil {
		t.Fatal("symlink")
	}
	must(t, os.Remove(other))
	must(t, unix.Mkfifo(other, 0600))
	if _, err := readFile(other, f.admin, 0600, 3); err == nil {
		t.Fatal("FIFO")
	}
	// Add a masked named entry to a disposable fixture. The effective mode
	// remains 0600. Permission-bit checks alone cannot detect this entry.
	acl := make([]byte, 44)
	binary.LittleEndian.PutUint32(acl, 2)
	for i, r := range []struct {
		tag, mask uint16
		uid       uint32
	}{{1, 6, 0xffffffff}, {2, 4, 65432}, {4, 0, 0xffffffff}, {16, 0, 0xffffffff}, {32, 0, 0xffffffff}} {
		b := acl[4+8*i:]
		binary.LittleEndian.PutUint16(b, r.tag)
		binary.LittleEndian.PutUint16(b[2:], r.mask)
		binary.LittleEndian.PutUint32(b[4:], r.uid)
	}
	must(t, unix.Setxattr(name, "system.posix_acl_access", acl, 0))
	st, err := os.Lstat(name)
	must(t, err)
	if st.Mode() != 0600 || noACL(name) {
		t.Fatal("undetected masked ACL")
	}
}

func TestTerminalControlRetainsOriginalSession(t *testing.T) {
	e := evidenceSetup(t)
	h := e.claim()
	must(t, h.Close())
	write(t, e.name("campaign.halt"), []byte("attempted\n"), 0600)
	s := shadow.NewStore(e.name("paper"), "")
	must(t, s.LatchPaperRunnerLockout(e.a.Until, "operator_kill_switch"))
	c, err := s.LoadCryptoReplayControl()
	must(t, err)
	c.SessionDate = "2001-10-01"
	must(t, s.SavePaperRunnerControl(c))
	e.check(terminal, e.a.Until, false)
}

func TestFrozenAuthority(t *testing.T) {
	a := fixtureApproval()
	m := fixtureMandate(t, a)
	if !a.valid() || !m.matches(a, digest(encoded(t, a))) {
		t.Fatal("control refused")
	}
	for _, change := range []func(*mandate){
		func(x *mandate) { x.Group = x.ServiceGroup }, func(x *mandate) { x.Owner = 0 }, func(x *mandate) { x.Service = x.Owner },
		func(x *mandate) { x.Approval = x.Operator }, func(x *mandate) { x.Evidence = x.Operator }, func(x *mandate) { x.Observer = x.Operator },
		func(x *mandate) { x.Local.Holds = 1 }, func(x *mandate) { x.Local.Calls = 0 }, func(x *mandate) { x.Local.Settled = 0 },
		func(x *mandate) { x.Gates.Rollback = false }, func(x *mandate) { x.Gates.Supervision = false }, func(x *mandate) { x.Checked = x.From - 1 },
	} {
		n := m
		change(&n)
		if n.matches(a, digest(encoded(t, a))) {
			t.Fatal("unsafe record")
		}
	}
	for _, change := range []func(*approval){
		func(x *approval) { x.From = x.From.Add(2 * time.Minute); x.Until = x.Until.Add(2 * time.Minute) },
		func(x *approval) { x.Until = x.Until.Add(time.Nanosecond) }, func(x *approval) { x.External = "0" },
		func(x *approval) { x.Prior = 3134 }, func(x *approval) { x.Prior = 90_000_000 }, func(x *approval) { x.Incremental = 1 },
		func(x *approval) { x.Mode = "live" }, func(x *approval) { x.Base = "https://paper.invalid" },
		func(x *approval) { x.Clear = false }, func(x *approval) { x.Exclusive = false }, func(x *approval) { x.Free = false },
		func(x *approval) { x.Binary = strings.Repeat("0", 64) }, func(x *approval) { x.Revision = strings.Repeat("a", 40) },
	} {
		changed := a
		change(&changed)
		if changed.valid() {
			t.Fatal("wrong scope")
		}
	}
	for _, args := range [][]string{nil, {"--start"}, {"--supervise", "other.timer"}, {"--prepare"}, {"--read-only", "not-a-mode", "other"}} {
		if execute(args) != 2 {
			t.Fatal("unexpected entry point")
		}
	}
}
