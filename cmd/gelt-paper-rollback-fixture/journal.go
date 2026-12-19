package main

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"time"

	_ "modernc.org/sqlite"
)

// One pre-provisioned disposable database per synthetic authorization.
// Never create or reset a missing journal on recovery.
const schema = `
CREATE TABLE gate(id INTEGER PRIMARY KEY CHECK(id=1), stopped INTEGER NOT NULL CHECK(stopped IN(0,1))) STRICT;
INSERT INTO gate VALUES(1,0);
CREATE TABLE intent(id INTEGER PRIMARY KEY CHECK(id=1), binding TEXT NOT NULL, client TEXT NOT NULL UNIQUE, payload TEXT NOT NULL, cap INTEGER NOT NULL, at INTEGER NOT NULL) STRICT;
CREATE TABLE dispatch(id INTEGER PRIMARY KEY CHECK(id=1), at INTEGER NOT NULL) STRICT;
CREATE TABLE broker(client TEXT PRIMARY KEY, body BLOB NOT NULL, digest TEXT NOT NULL) STRICT;
CREATE TABLE observed(id INTEGER PRIMARY KEY CHECK(id=1), body BLOB NOT NULL, digest TEXT NOT NULL) STRICT;
CREATE TABLE canceled(id INTEGER PRIMARY KEY CHECK(id=1), target TEXT NOT NULL, status INTEGER NOT NULL CHECK(status=204)) STRICT;
`

func journal(path string, create bool) (*sql.DB, error) {
	mode := "rw"
	if create {
		mode = "rwc"
	}
	u := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite", u.String()+"?mode="+mode+"&_txlock=immediate&_pragma=synchronous(FULL)&_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, errRefused
	}
	db.SetMaxOpenConns(1)
	if create {
		_, err = db.Exec(schema)
	}
	if err != nil || db.Ping() != nil {
		_ = db.Close()
		return nil, errRefused
	}
	return db, nil
}

func stop(db *sql.DB) error {
	res, err := db.Exec("UPDATE gate SET stopped=1 WHERE id=1")
	if err != nil {
		return errRefused
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return errRefused
	}
	return nil
}

// The initial caller alone holds a connection-local dispatch grant.
// An uncommitted transaction or a closed connection loses that grant.
func stage(tx *sql.Tx, m manifest, b baseline, at time.Time) error {
	var stopped int
	if !m.allows(b, at) || tx.QueryRow("SELECT stopped FROM gate WHERE id=1").Scan(&stopped) != nil || stopped != 0 {
		return errRefused
	}
	o := m.order()
	if _, err := tx.Exec("INSERT INTO intent VALUES(1,?,?,?,?,?)", hash(m), o.ClientID, hash(o), m.Cap, at.UnixNano()); err != nil {
		return errRefused
	}
	_, err := tx.Exec("CREATE TEMP TABLE grant_once(id INTEGER PRIMARY KEY); INSERT INTO grant_once VALUES(1)")
	return err
}

func reserve(db *sql.DB, m manifest, b baseline, at time.Time) error {
	tx, err := db.Begin()
	if err != nil {
		return errRefused
	}
	defer func() { _ = tx.Rollback() }()
	if !m.allows(b, at) {
		return deny(tx)
	}
	if stage(tx, m, b, at) != nil {
		return errRefused
	}
	return tx.Commit()
}

func bound(tx *sql.Tx, m manifest) (int64, error) {
	var at int64
	if m != approved() {
		return 0, errRefused
	}
	o := m.order()
	err := tx.QueryRow("SELECT at FROM intent WHERE id=1 AND binding=? AND client=? AND payload=? AND cap=?", hash(m), o.ClientID, hash(o), m.Cap).Scan(&at)
	if err != nil || at < m.Start.UnixNano() || at >= m.End.UnixNano() {
		return 0, errRefused
	}
	return at, nil
}

func deny(tx *sql.Tx) error {
	if _, err := tx.Exec("UPDATE gate SET stopped=1"); err != nil {
		return errRefused
	}
	if tx.Commit() != nil {
		return errRefused
	}
	return errRefused
}

// The commit is the only simulated send admission. This command has no
// HTTP implementation. A crash after commit always means lookup only.
func dispatch(db *sql.DB, m manifest, b baseline, at time.Time) error {
	tx, err := db.Begin()
	if err != nil {
		return errRefused
	}
	defer func() { _ = tx.Rollback() }()
	if !m.allows(b, at) {
		return deny(tx)
	}
	start, err := bound(tx, m)
	var stopped, grant int
	if err != nil || tx.QueryRow("SELECT stopped FROM gate WHERE id=1").Scan(&stopped) != nil || stopped != 0 ||
		tx.QueryRow("SELECT id FROM grant_once WHERE id=1").Scan(&grant) != nil {
		return errRefused
	}
	if at.UnixNano() < start {
		return deny(tx)
	}
	if _, err = tx.Exec("DELETE FROM grant_once"); err != nil {
		return errRefused
	}
	if _, err = tx.Exec("INSERT INTO dispatch VALUES(1,?)", at.UnixNano()); err != nil {
		return errRefused
	}
	return tx.Commit()
}

func load(row *sql.Row) (proof, error) {
	var raw []byte
	var digest string
	var p proof
	if err := row.Scan(&raw, &digest); err != nil {
		return p, err
	}
	if json.Unmarshal(raw, &p) != nil || hash(p) != digest {
		return proof{}, errRefused
	}
	return p, nil
}

// Fake broker custody is separate from runner observations. It survives
// acknowledgement loss and does not look at the local completion flag.
func publishFake(db *sql.DB, p proof) error {
	tx, err := db.Begin()
	if err != nil {
		return errRefused
	}
	defer func() { _ = tx.Rollback() }()
	m := approved()
	if _, err = bound(tx, m); err != nil {
		return errRefused
	}
	var sent int64
	if tx.QueryRow("SELECT at FROM dispatch WHERE id=1").Scan(&sent) != nil || p.AsOf.Before(time.Unix(0, sent)) {
		return errRefused
	}
	if _, err = reconcile(m, p); err != nil {
		return errRefused
	}
	old, err := load(tx.QueryRow("SELECT body,digest FROM broker WHERE client=?", m.order().ClientID))
	if err == nil {
		prev, e := reconcile(m, old)
		if e != nil {
			return errRefused
		}
		if p.Sequence < old.Sequence {
			if p.AsOf.Before(old.AsOf) && preserves(p, old) {
				return nil
			}
			return errRefused
		}
		if !preserves(old, p) || prev.Terminal && (old.Status != p.Status || old.Cumulative != p.Cumulative) {
			return errRefused
		}
	} else if err != sql.ErrNoRows {
		return errRefused
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return errRefused
	}
	if _, err = tx.Exec("INSERT INTO broker VALUES(?,?,?) ON CONFLICT(client) DO UPDATE SET body=excluded.body,digest=excluded.digest", p.Order.ClientID, raw, hash(p)); err != nil {
		return errRefused
	}
	return tx.Commit()
}

func lookup(tx *sql.Tx, m manifest) (proof, error) {
	if _, err := bound(tx, m); err != nil {
		return proof{}, errRefused
	}
	var sent int64
	if tx.QueryRow("SELECT at FROM dispatch WHERE id=1").Scan(&sent) != nil {
		return proof{}, errRefused
	}
	p, err := load(tx.QueryRow("SELECT body,digest FROM broker WHERE client=?", m.order().ClientID))
	if err != nil || p.AsOf.Before(time.Unix(0, sent)) {
		return proof{}, errRefused
	}
	return p, nil
}

func recoverOrder(db *sql.DB, m manifest) (balance, error) {
	if stop(db) != nil {
		return held(approved()), errRefused
	}
	tx, err := db.Begin()
	hold := held(approved())
	if err != nil {
		return hold, errRefused
	}
	defer func() { _ = tx.Rollback() }()
	p, err := lookup(tx, m)
	if err != nil {
		return hold, errRefused
	}
	old, err := load(tx.QueryRow("SELECT body,digest FROM observed WHERE id=1"))
	if err == nil {
		prev, e := reconcile(m, old)
		if e != nil {
			return hold, errRefused
		}
		if p.Sequence < old.Sequence && p.Order == old.Order && p.BrokerID == old.BrokerID && p.AsOf.Before(old.AsOf) {
			if _, e = reconcile(m, p); e == nil && preserves(p, old) {
				return prev, nil
			}
		}
		if !preserves(old, p) || prev.Terminal && p.Status != old.Status {
			return hold, errRefused
		}
	} else if err != sql.ErrNoRows {
		return hold, errRefused
	}
	b, err := reconcile(m, p)
	if err != nil {
		return hold, errRefused
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return hold, errRefused
	}
	if _, err = tx.Exec("INSERT INTO observed VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body,digest=excluded.digest", raw, hash(p)); err != nil || tx.Commit() != nil {
		return hold, errRefused
	}
	return b, nil
}

// The independent synthetic owner first fences the runner, then
// records exactly one targeted cancellation. A 204 cannot release funds.
func cancelFake(db *sql.DB, m manifest, known string) error {
	if stop(db) != nil {
		return errRefused
	}
	tx, err := db.Begin()
	if err != nil {
		return errRefused
	}
	defer func() { _ = tx.Rollback() }()
	p, err := lookup(tx, m)
	if err != nil {
		return errRefused
	}
	target, err := cancelTarget(m, p)
	if err != nil || known != target {
		return errRefused
	}
	if _, err = tx.Exec("INSERT INTO canceled VALUES(1,?,204)", target); err != nil {
		return errRefused
	}
	return tx.Commit()
}

// Read the fake broker and targeted acknowledgement independently of
// observed. Never consult the runner's latest reconciliation here.
func ownerEvidence(db *sql.DB, m manifest) (rollbackPacket, error) {
	tx, err := db.Begin()
	if err != nil {
		return rollbackPacket{}, errRefused
	}
	defer func() { _ = tx.Rollback() }()
	p := rollbackPacket{Manifest: m}
	if m != approved() || tx.QueryRow("SELECT target,status FROM canceled WHERE id=1").Scan(&p.CancelTarget, &p.CancelStatus) != nil {
		return rollbackPacket{}, errRefused
	}
	p.FinalSnapshot, err = load(tx.QueryRow("SELECT body,digest FROM broker WHERE client=?", m.order().ClientID))
	if err != nil {
		return rollbackPacket{}, errRefused
	}
	return p, nil
}
