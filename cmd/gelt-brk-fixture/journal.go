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
CREATE TABLE head (id TEXT PRIMARY KEY, version INTEGER NOT NULL, hash TEXT NOT NULL) STRICT;
CREATE TRIGGER initialize_head AFTER INSERT ON frozen BEGIN INSERT INTO head VALUES(NEW.id,0,''); END;
CREATE TABLE history (id TEXT NOT NULL, seq INTEGER NOT NULL, body BLOB NOT NULL, hash TEXT NOT NULL, PRIMARY KEY(id,seq)) STRICT;
CREATE TRIGGER keep_history BEFORE UPDATE ON history BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TRIGGER no_history_delete BEFORE DELETE ON history BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TRIGGER no_history_replace BEFORE INSERT ON history WHEN NEW.seq<>(SELECT version+1 FROM head WHERE id=NEW.id)
 OR EXISTS(SELECT 1 FROM history WHERE id=NEW.id AND seq=NEW.seq) BEGIN SELECT RAISE(ABORT,'immutable'); END;
CREATE TABLE fake_orders (id TEXT PRIMARY KEY, body BLOB NOT NULL, hash TEXT NOT NULL) STRICT;`

func restore(tx *sql.Tx, key string) (book, receipt, string, error) {
	var b book
	r, err := frozenSession(tx, key)
	if err != nil {
		return b, r, "", errRefused
	}
	b.Synthetic = true
	b.Last = r.DecisionClock
	var version int64
	var expected string
	if tx.QueryRow("SELECT version,hash FROM head WHERE id=?", key).Scan(&version, &expected) != nil {
		return book{}, r, "", errRefused
	}
	rows, err := tx.Query("SELECT seq,body,hash FROM history WHERE id=? ORDER BY seq", key)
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
			json.Unmarshal(raw, &e) != nil || e.Key != key || !b.apply(r, e) {
			return book{}, r, "", errRefused
		}
		link = hash
	}
	if rows.Err() != nil || version != b.Version || link != expected {
		return book{}, r, "", errRefused
	}
	if b.Terminal {
		proof, err := lookupFake(tx, b.Order.ClientID)
		if err != nil || !b.reconcile(proof) {
			return book{}, r, "", errRefused
		}
	}
	return b, r, link, nil
}

func inspect(db *sql.DB) (book, error) {
	tx, err := db.Begin()
	if err != nil {
		return book{}, errRefused
	}
	defer func() { _ = tx.Rollback() }()
	b, _, _, err := restore(tx, "")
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
	b, r, link, err := restore(tx, e.Key)
	if err != nil {
		return book{}, false, err
	}
	denied := false
	if e.Kind == "reserve" || e.Kind == "dispatch" {
		if !e.At.follows(b.Last) || !e.At.follows(r.DecisionClock) {
			e = event{Key: e.Key, Kind: "clock-fault"}
			denied = true
		} else if !e.At.UTC.Before(r.Session.Add(120*time.Second)) || e.At.Boot-r.DecisionClock.Boot >= r.Session.Add(120*time.Second).Sub(r.Cutoff) {
			e = event{Key: e.Key, Kind: "expiry"}
			denied = true
		}
	}
	if e.Kind == "report" {
		actual, err := lookupFake(tx, b.Order.ClientID)
		if err != nil || !sameReport(actual, e.Report) {
			return book{}, false, errRefused
		}
	}
	if !b.apply(r, e) {
		return book{}, false, errRefused
	}
	// The grant is connection-local and cannot be reconstructed from a
	// durable reservation by a second worker or after process death.
	if (e.Kind == "reserve" || e.Kind == "dispatch") && !scopeFits(tx, e.Key, b) {
		return book{}, false, errRefused
	}
	switch e.Kind {
	case "reserve":
		if _, err = tx.Exec("CREATE TEMP TABLE IF NOT EXISTS grant_once (hash TEXT PRIMARY KEY)"); err != nil {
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
	if _, err = tx.Exec("INSERT INTO history VALUES(?,?,?,?)", e.Key, b.Version, raw, hash); err != nil {
		return book{}, false, errRefused
	}
	result, err := tx.Exec("UPDATE head SET version=?,hash=? WHERE id=? AND version=? AND hash=?", b.Version, hash, e.Key, b.Version-1, link)
	if err != nil {
		return book{}, false, errRefused
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return book{}, false, errRefused
	}
	return b, denied, nil
}

// Each frozen session has an independent ID and event chain. Admission
// checks every other chain under the same immediate SQLite writer lock.
// Prior is settled spend outside this fixture's local journal for the month.
// OtherPending and Outside include the remaining scope-wide liabilities.
func scopeFits(tx *sql.Tx, key string, b book) bool {
	rows, err := tx.Query("SELECT id FROM (SELECT id FROM frozen UNION SELECT id FROM head UNION SELECT id FROM history) WHERE id<>?", key)
	if err != nil {
		return false
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			return false
		}
		keys = append(keys, id)
	}
	if rows.Err() != nil {
		return false
	}
	c := b.Coverage
	for _, id := range keys {
		other, _, _, err := restore(tx, id)
		if err != nil || other.Stopped || other.Expired || other.ClockFault || other.Overrun || other.ModelHeldMicroUSD != 0 {
			return false
		}
		if other.Order.ClientID == "" {
			continue
		}
		// A terminal order releases only its unfilled remainder. This fixture
		// has no evidence source for a later flattening trade.
		if other.Filled != 0 {
			return false
		}
		if !other.Terminal || other.Order.ClientID == b.Order.ClientID || other.Last.UTC.After(b.Last.UTC) {
			return false
		}
		if other.Coverage.Month == c.Month {
			if other.Coverage.Prior != b.Coverage.Prior || other.Coverage.Outside > b.Coverage.Outside ||
				other.ModelSpentMicroUSD > localLimit-c.Prior {
				return false
			}
			c.Prior += other.ModelSpentMicroUSD
		}
	}
	return c.fits(b.Last.UTC, b.ModelHeldMicroUSD)
}

// The durable fake broker commits independently from journal import.
// A missed acknowledgement cannot hide cumulative or per-execution facts.
func lookupFake(q queryer, id string) (snapshot, error) {
	var body []byte
	var hash string
	var s snapshot
	if err := q.QueryRow("SELECT body,hash FROM fake_orders WHERE id=?", id).Scan(&body, &hash); err != nil {
		return s, err
	}
	if digest(body) != hash || json.Unmarshal(body, &s) != nil || s.Order.ClientID != id {
		return snapshot{}, errRefused
	}
	canonical, err := json.Marshal(s)
	if err != nil || !bytes.Equal(canonical, body) {
		return snapshot{}, errRefused
	}
	return s, nil
}
func sameReport(a, b snapshot) bool {
	left, err := json.Marshal(a)
	right, other := json.Marshal(b)
	return err == nil && other == nil && bytes.Equal(left, right)
}
func fakeAccept(db *sql.DB, s snapshot) error { return publish(db, "", s, true) }
func publish(db *sql.DB, key string, s snapshot, firstOnly bool) error {
	tx, err := db.Begin()
	if err != nil {
		return errRefused
	}
	defer func() { _ = tx.Rollback() }()
	b, _, _, err := restore(tx, key)
	if err != nil || b.FakeDispatches != 1 {
		return errRefused
	}
	old, err := lookupFake(tx, b.Order.ClientID)
	switch err {
	case nil:
		if firstOnly || !b.reconcile(old) {
			return errRefused
		}
	case sql.ErrNoRows:
		if b.Sequence != 0 {
			return errRefused
		}
	default:
		return errRefused
	}
	if !b.reconcile(s) {
		return errRefused
	}
	body, err := json.Marshal(s)
	if err != nil {
		return errRefused
	}
	if _, err = tx.Exec(`INSERT INTO fake_orders VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body,hash=excluded.hash`, s.Order.ClientID, body, digest(body)); err != nil {
		return errRefused
	}
	return tx.Commit()
}

func recoverOrder(db *sql.DB) (book, error) {
	return recoverSession(db, "")
}
func recoverSession(db *sql.DB, key string) (book, error) {
	b, err := transition(db, event{Key: key, Kind: "recover"})
	if err != nil || b.FakeDispatches != 1 {
		return book{}, errRefused
	}
	s, err := lookupFake(db, b.Order.ClientID)
	if err != nil {
		return book{}, errRefused
	}
	return transition(db, event{Key: key, Kind: "report", Report: s})
}

// Simulate a broker-side update, then import only that exact durable row.
// A concurrent newer update between these commits invalidates the import.
func simulate(db *sql.DB, e event) (book, error) {
	if e.Kind == "report" && publish(db, e.Key, e.Report, false) != nil {
		return book{}, errRefused
	}
	return transition(db, e)
}
