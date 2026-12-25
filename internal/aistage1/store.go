//go:build legacy_parked

package aistage1

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// One database and one connection per process. Only the reviewed release
// selects its location. Missing or damaged state must not re-arm the smoke.
type ledger struct {
	db       *sql.DB
	approval approval
}

const schema = `
CREATE TABLE stage1_control (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    ledger_nonce TEXT NOT NULL,
    scope BLOB CHECK(length(scope)=32),
    generation INTEGER NOT NULL CHECK(generation>=0),
    operator_paused INTEGER NOT NULL CHECK(operator_paused IN (0,1)),
    liability_paused INTEGER NOT NULL CHECK(liability_paused IN (0,1))
) STRICT;
CREATE TABLE stage1_reservations (
    id TEXT PRIMARY KEY,
    generation INTEGER NOT NULL UNIQUE CHECK(generation>0),
    owner TEXT NOT NULL UNIQUE,
    month TEXT NOT NULL,
    request_hash BLOB NOT NULL CHECK(length(request_hash)=32),
    price_version TEXT NOT NULL,
    reserved INTEGER NOT NULL CHECK(reserved>0),
    phase TEXT NOT NULL CHECK(phase IN ('reserved','consumed','unknown','recorded','settled')),
    observed_exposure INTEGER CHECK(observed_exposure>=0),
    settled_exposure INTEGER CHECK(settled_exposure>=0),
    unquantified TEXT CHECK(unquantified IN ('usage_count_out_of_range','usage_cost_uncomputable')),
    CHECK(unquantified IS NULL OR (phase='unknown' AND observed_exposure IS NULL)),
    CHECK((phase='settled')=(settled_exposure IS NOT NULL)),
    CHECK(phase NOT IN ('recorded','settled') OR observed_exposure IS NOT NULL),
    CHECK(phase NOT IN ('reserved','consumed') OR observed_exposure IS NULL)
) STRICT;
CREATE UNIQUE INDEX stage1_one_active ON stage1_reservations((1)) WHERE phase!='settled';
CREATE TABLE stage1_receipts (
    id TEXT PRIMARY KEY REFERENCES stage1_reservations(id),
    commitment BLOB NOT NULL CHECK(length(commitment)=32),
    response_hash BLOB NOT NULL UNIQUE CHECK(length(response_hash)=32),
    input INTEGER NOT NULL, output INTEGER NOT NULL,
    cached INTEGER NOT NULL, reasoning INTEGER NOT NULL, exposure INTEGER NOT NULL
) STRICT;`

func (a approval) scope() [32]byte {
	// Use the same commitment at initial admission and after a cold restart.
	// Keep the independently reviewed expected digest out of its own input.
	p := a.parent
	terms := fmt.Appendf(nil, "stage1/v2|%x|%s|%x|%x|%s|%s|%d|%d|%d|%d|%s|%d|%d",
		a.ledgerID, a.project, a.keySHA256, a.requestSHA256, a.validFrom.UTC().Format(time.RFC3339Nano),
		a.expires.UTC().Format(time.RFC3339Nano), a.hardLimit, a.priorLocal, a.otherGross,
		a.verifiedInputBound, priceVersion, inputPrice, outputPrice)
	terms = fmt.Appendf(terms, "|%d|%d|%d|%d|%d|%x|%x|%x",
		maxInputTokens, maxOutputTokens, campaignLimit, monthlyLimit, totalLimit,
		a.inputEvidence, a.rateEvidence, a.ceilingEvidence)
	return sha256.Sum256(fmt.Appendf(terms, "|%x|%d|%d|%d|%d|%x",
		sha256.Sum256([]byte(p.path)), p.uid, p.device, p.inode, p.fsType, p.installation))
}

func (l *ledger) validate(ctx context.Context) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := l.validateTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *ledger) validateTx(ctx context.Context, tx *sql.Tx) error {
	scope := l.approval.scope()
	var nonce string
	var generation, latest, count int64
	var consumed bool
	err := tx.QueryRowContext(ctx, `SELECT ledger_nonce,generation,
        (SELECT COALESCE(MAX(generation),0) FROM stage1_reservations),
        (SELECT COUNT(*) FROM stage1_reservations),
        EXISTS(SELECT 1 FROM stage1_reservations WHERE phase!='reserved')
        FROM stage1_control WHERE singleton=1
        AND (liability_paused=1 OR NOT EXISTS(SELECT 1 FROM stage1_reservations
            WHERE phase='unknown' AND (unquantified IS NOT NULL OR observed_exposure IS NOT NULL)))
        AND ((generation=0 AND scope IS NULL) OR (generation>0 AND scope=?))`, scope[:]).
		Scan(&nonce, &generation, &latest, &count, &consumed)
	if err != nil || generation != latest || generation != count {
		return errDenied
	}
	root, err := l.approval.parent.open()
	if err != nil {
		return errDenied
	}
	defer func() { _ = root.Close() }()
	dir := l.approval.parent.path
	id, err := ledgerIdentity(dir, nonce)
	if err != nil || id != l.approval.ledgerID {
		return errDenied
	}
	_, err = os.Lstat(filepath.Join(dir, attemptFile))
	if errors.Is(err, os.ErrNotExist) && !consumed {
		return nil
	}
	if err != nil || generation == 0 {
		return errDenied
	}
	_, err = privateEntry(filepath.Join(dir, attemptFile), false)
	return err
}

type owner struct {
	id, nonce, month     string
	generation, reserved int64
	hash                 [32]byte
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return errDenied
	}
	return nil
}

// Liability is derived directly from the immutable holds and committed
// settlements. There are no independently resettable balance caches.
func (l *ledger) affordable(ctx context.Context, tx *sql.Tx, at time.Time, additional int64) error {
	a := l.approval
	if !a.current(at) || additional < 0 || additional > campaignLimit || l.validateTx(ctx, tx) != nil {
		return errDenied
	}
	var campaign, local int64
	err := tx.QueryRowContext(ctx, `WITH exposure AS (
        SELECT month,COALESCE(settled_exposure,MAX(reserved,COALESCE(observed_exposure,0))) AS amount FROM stage1_reservations
    ) SELECT COALESCE(SUM(amount),0),COALESCE(SUM(CASE WHEN month=? THEN amount ELSE 0 END),0) FROM exposure`, month(at)).Scan(&campaign, &local)
	if err != nil || campaign < 0 || local < 0 || campaign > campaignLimit-additional ||
		local > monthlyLimit-a.priorLocal-additional || local > a.hardLimit-a.otherGross-a.priorLocal-additional {
		return errDenied
	}
	return nil
}

// BEGIN IMMEDIATE serializes cold processes before the first budget read.
// The nonce belongs only to the process which obtained this new generation.
// There is no takeover, even when a process died before using its permit.
func (l *ledger) reserve(ctx context.Context, id string, amount int64, at time.Time) (owner, error) {
	if id == "" || amount <= 0 {
		return owner{}, errDenied
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return owner{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := l.affordable(ctx, tx, at, amount); err != nil {
		return owner{}, err
	}
	scope := l.approval.scope()
	grant := owner{id: id, nonce: rand.Text(), month: month(at), reserved: amount, hash: l.approval.requestSHA256}
	err = tx.QueryRowContext(ctx, `UPDATE stage1_control SET scope=?,generation=generation+1
        WHERE singleton=1 AND ((generation=0 AND scope IS NULL) OR scope=?) AND operator_paused=0 AND liability_paused=0 AND generation<?
        AND generation=(SELECT COUNT(*) FROM stage1_reservations)
        AND generation=(SELECT COALESCE(MAX(generation),0) FROM stage1_reservations)
        AND NOT EXISTS(SELECT 1 FROM stage1_reservations WHERE phase!='settled' OR id=?)
        RETURNING generation`, scope[:], scope[:], math.MaxInt64, id).Scan(&grant.generation)
	if err != nil {
		return owner{}, errDenied
	}
	err = changed(tx.ExecContext(ctx, `INSERT INTO stage1_reservations
        (id,generation,owner,month,request_hash,price_version,reserved,phase)
        VALUES(?,?,?,?,?,?,?,'reserved')`, id, grant.generation, grant.nonce, grant.month, grant.hash[:], priceVersion, amount))
	if err != nil {
		return owner{}, err
	}
	if err := tx.Commit(); err != nil {
		return owner{}, err
	}
	return grant, nil
}

// Every mutation uses the same owner predicate. Neither knowledge of the
// operation ID nor reopening the database grants dispatch authority.
const matchOwner = `id=? AND generation=? AND owner=? AND month=? AND request_hash=?
    AND price_version=? AND reserved=? AND generation=(SELECT generation FROM stage1_control WHERE singleton=1 AND scope=?)`

func (l *ledger) args(o owner) []any {
	scope := l.approval.scope()
	return []any{o.id, o.generation, o.nonce, o.month, o.hash[:], priceVersion, o.reserved, scope[:]}
}

func (l *ledger) consume(ctx context.Context, o owner, now func() time.Time) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	at := now()
	if o.month != month(at) || o.hash != l.approval.requestSHA256 || l.affordable(ctx, tx, at, 0) != nil {
		return errDenied
	}
	err = changed(tx.ExecContext(ctx, `UPDATE stage1_reservations SET phase='consumed'
        WHERE phase='reserved' AND NOT EXISTS(SELECT 1 FROM stage1_receipts WHERE id=stage1_reservations.id)
        AND EXISTS(SELECT 1 FROM stage1_control WHERE singleton=1 AND operator_paused=0 AND liability_paused=0)
        AND `+matchOwner, l.args(o)...))
	if err != nil || l.sealAttempt() != nil || l.validateTx(ctx, tx) != nil {
		return errDenied
	}
	return tx.Commit()
}

// Unknown results keep their full hold even if this write also fails.
// A bounded but rejected response can only raise the liability.
func (l *ledger) unknown(ctx context.Context, o owner, r receipt) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	observed := sql.NullInt64{Int64: r.exposure, Valid: r.overrun(l.approval)}
	reason := sql.NullString{String: r.unquantified, Valid: r.unquantified != ""}
	if err := changed(tx.ExecContext(ctx, `UPDATE stage1_reservations SET phase='unknown',observed_exposure=?,unquantified=?
        WHERE phase='consumed' AND `+matchOwner, append([]any{observed, reason}, l.args(o)...)...)); err != nil {
		return err
	}
	if r.unquantified != "" || r.overrun(l.approval) {
		if err := changed(tx.ExecContext(ctx, `UPDATE stage1_control SET liability_paused=1 WHERE singleton=1`)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A consistency digest detects accidental cross-wiring between reservations,
// prices, responses and usage counts. It is not a provider signature.
func (l *ledger) commitment(o owner, r receipt) [32]byte {
	return sha256.Sum256(fmt.Appendf(nil, "%x|%s|%s|%s|%d|%d|%x|%s|%s|%s|%x|%d|%d|%d|%d|%d",
		l.approval.scope(), o.id, o.nonce, o.month, o.generation, o.reserved, o.hash, model, effort, priceVersion,
		r.response, r.input, r.output, r.cached, r.reasoning, r.exposure))
}

func (l *ledger) record(ctx context.Context, o owner, r receipt) error {
	if !r.valid() {
		return errPending
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := changed(tx.ExecContext(ctx, `UPDATE stage1_reservations SET phase='recorded',observed_exposure=?
        WHERE phase='consumed' AND `+matchOwner, append([]any{r.exposure}, l.args(o)...)...)); err != nil {
		return err
	}
	digest := l.commitment(o, r)
	if err := changed(tx.ExecContext(ctx, `INSERT INTO stage1_receipts
        (id,commitment,response_hash,input,output,cached,reasoning,exposure) VALUES(?,?,?,?,?,?,?,?)`,
		o.id, digest[:], r.response[:], r.input, r.output, r.cached, r.reasoning, r.exposure)); err != nil {
		return err
	}
	if r.overrun(l.approval) {
		if err := changed(tx.ExecContext(ctx, `UPDATE stage1_control SET liability_paused=1 WHERE singleton=1`)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// reconcile returns sql.ErrNoRows only when this operation was never claimed.
// It cannot accept an amount, take ownership, or clear an operator pause.
func (l *ledger) reconcile(ctx context.Context, id string) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := l.validateTx(ctx, tx); err != nil {
		return errDenied
	}
	o := owner{id: id, hash: l.approval.requestSHA256}
	var phase, version string
	var hash, digest, response []byte
	var recorded, settled sql.NullInt64
	var reason sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT generation,owner,month,reserved,request_hash,price_version,phase,observed_exposure,settled_exposure,unquantified
        FROM stage1_reservations WHERE id=?`, id).Scan(&o.generation, &o.nonce, &o.month, &o.reserved, &hash, &version, &phase, &recorded, &settled, &reason)
	if err != nil {
		return err
	}
	if phase == "unknown" && reason.Valid {
		return errUnquantified
	}
	if phase == "unknown" && recorded.Valid {
		return errOverrun
	}
	if phase != "recorded" && phase != "settled" || o.month != month(l.approval.validFrom) ||
		version != priceVersion || !bytes.Equal(hash, o.hash[:]) || o.nonce == "" || o.reserved != campaignLimit {
		return errPending
	}
	var r receipt
	err = tx.QueryRowContext(ctx, `SELECT commitment,response_hash,input,output,cached,reasoning,exposure
        FROM stage1_receipts WHERE id=?`, id).Scan(&digest, &response, &r.input, &r.output, &r.cached, &r.reasoning, &r.exposure)
	if err != nil || len(response) != len(r.response) {
		return errPending
	}
	copy(r.response[:], response)
	expected := l.commitment(o, r)
	if !r.valid() || !recorded.Valid || r.exposure != recorded.Int64 || !bytes.Equal(expected[:], digest) {
		return errPending
	}
	if r.overrun(l.approval) {
		var paused bool
		if err := tx.QueryRowContext(ctx, `SELECT liability_paused FROM stage1_control WHERE singleton=1`).Scan(&paused); err != nil || !paused {
			return errPending
		}
	}
	if phase == "settled" {
		if !settled.Valid || settled.Int64 != r.exposure {
			return errPending
		}
	} else {
		if err := changed(tx.ExecContext(ctx, `UPDATE stage1_reservations SET phase='settled',settled_exposure=?
            WHERE phase='recorded' AND `+matchOwner, append([]any{r.exposure}, l.args(o)...)...)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if r.overrun(l.approval) {
		return errOverrun
	}
	return nil
}
