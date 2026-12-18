package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"time"
)

// All connections use immediate writer transactions. The immutable event
// chain and separately committed-in-the-same-transaction head detect a
// damaged row, a gap, or a truncated journal in the trusted test directory.
const ledgerSchema = `
CREATE TABLE head (id INTEGER PRIMARY KEY CHECK(id=1), version INTEGER NOT NULL, hash TEXT NOT NULL) STRICT;
INSERT INTO head VALUES(1,0,'');
CREATE TABLE history (seq INTEGER PRIMARY KEY, body BLOB NOT NULL, hash TEXT NOT NULL) STRICT;
CREATE TRIGGER keep_history BEFORE UPDATE ON history BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TRIGGER no_history_delete BEFORE DELETE ON history BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TRIGGER no_history_replace BEFORE INSERT ON history WHEN NEW.seq<>(SELECT version+1 FROM head)
 OR EXISTS(SELECT 1 FROM history WHERE seq=NEW.seq) BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TABLE fake_orders (id TEXT PRIMARY KEY, body BLOB NOT NULL, hash TEXT NOT NULL) STRICT;`

func restore(tx *sql.Tx) (book, receipt, string, error) {
	var b book
	r, err := frozen(tx)
	if err != nil {
		return b, r, "", errRefused
	}
	b.Synthetic = true
	b.Last = r.DecisionClock
	var version int64
	var expected string
	if tx.QueryRow("SELECT version,hash FROM head WHERE id=1").Scan(&version, &expected) != nil {
		return book{}, r, "", errRefused
	}
	rows, err := tx.Query("SELECT seq,body,hash FROM history ORDER BY seq")
	if err != nil {
		return book{}, r, "", errRefused
	}
	defer func() { _ = rows.Close() }()
	var link string
	for rows.Next() {
		var seq int64
		var raw []byte
		var hash string
		var e event
		if rows.Scan(&seq, &raw, &hash) != nil || seq != b.Version+1 || digest(append([]byte(link), raw...)) != hash ||
			json.Unmarshal(raw, &e) != nil || !b.apply(r, e) {
			return book{}, r, "", errRefused
		}
		link = hash
	}
	if rows.Err() != nil || version != b.Version || link != expected {
		return book{}, r, "", errRefused
	}
	return b, r, link, nil
}

func inspect(db *sql.DB) (book, error) {
	tx, err := db.Begin()
	if err != nil {
		return book{}, errRefused
	}
	defer func() { _ = tx.Rollback() }()
	b, _, _, err := restore(tx)
	return b, err
}

// A failed clock check has its own durable disposition. A caller cannot
// roll the synthetic clock back into the window to resume an expired run.
func transition(db *sql.DB, e event) (book, error) {
	tx, err := db.Begin()
	if err != nil {
		return book{}, errRefused
	}
	defer func() { _ = tx.Rollback() }()
	b, denied, err := stage(tx, e)
	if err != nil || tx.Commit() != nil || denied {
		return book{}, errRefused
	}
	return b, nil
}

func stage(tx *sql.Tx, e event) (book, bool, error) {
	b, r, link, err := restore(tx)
	if err != nil {
		return book{}, false, err
	}
	denied := false
	if e.Kind == "reserve" || e.Kind == "dispatch" {
		if !e.At.follows(b.Last) || !e.At.follows(r.DecisionClock) {
			e = event{Kind: "clock-fault"}
			denied = true
		} else if !e.At.UTC.Before(r.Session.Add(120*time.Second)) || e.At.Boot-r.DecisionClock.Boot >= r.Session.Add(120*time.Second).Sub(r.Cutoff) {
			e = event{Kind: "expiry"}
			denied = true
		}
	}
	if !b.apply(r, e) {
		return book{}, false, errRefused
	}
	// The grant is connection-local and cannot be reconstructed from a
	// durable reservation by a second worker or after process death.
	switch e.Kind {
	case "reserve":
		if _, err = tx.Exec("CREATE TEMP TABLE grant_once (hash TEXT PRIMARY KEY)"); err != nil {
			return book{}, false, errRefused
		}
		if _, err = tx.Exec("INSERT INTO temp.grant_once VALUES(?)", e.PayloadHash); err != nil {
			return book{}, false, errRefused
		}
	case "dispatch":
		var authorized string
		if tx.QueryRow("DELETE FROM temp.grant_once WHERE hash=? RETURNING hash", e.PayloadHash).Scan(&authorized) != nil || authorized != e.PayloadHash {
			return book{}, false, errRefused
		}
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return book{}, false, errRefused
	}
	hash := digest(append([]byte(link), raw...))
	if _, err = tx.Exec("INSERT INTO history VALUES(?,?,?)", b.Version, raw, hash); err != nil {
		return book{}, false, errRefused
	}
	result, err := tx.Exec("UPDATE head SET version=?,hash=? WHERE id=1 AND version=? AND hash=?", b.Version, hash, b.Version-1, link)
	if err != nil {
		return book{}, false, errRefused
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return book{}, false, errRefused
	}
	return b, denied, nil
}

// A separate durability boundary models acceptance without returning the
// acknowledgement. Only a simulated dispatch can populate the fake broker.
// Never hold a journal transaction during the lookup.
func fakeAccept(db *sql.DB, s snapshot) error {
	b, err := inspect(db)
	if err != nil || b.FakeDispatches != 1 || !b.reconcile(s) {
		return errRefused
	}
	body, err := json.Marshal(s)
	if err != nil {
		return errRefused
	}
	_, err = db.Exec("INSERT INTO fake_orders VALUES(?,?,?)", s.Order.ClientID, body, digest(body))
	return err
}

func recoverOrder(db *sql.DB) (book, error) {
	b, err := transition(db, event{Kind: "recover"})
	if err != nil || b.FakeDispatches != 1 {
		return book{}, errRefused
	}
	var body []byte
	var hash string
	var s snapshot
	if db.QueryRow("SELECT body,hash FROM fake_orders WHERE id=?", b.Order.ClientID).Scan(&body, &hash) != nil ||
		digest(body) != hash || json.Unmarshal(body, &s) != nil {
		return book{}, errRefused
	}
	canonical, err := json.Marshal(s)
	if err != nil || !bytes.Equal(canonical, body) {
		return book{}, errRefused
	}
	return transition(db, event{Kind: "report", Report: s})
}
