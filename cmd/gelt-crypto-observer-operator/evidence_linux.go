package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

const (
	schemaSHA   = "1aea2f7cef0361e136a0958be18195e29696c3cc2e1c40a554ee20fb212f8d40"
	controlFile = "paper.paper-runner-control.json"
	runnerLock  = "paper.paper-runner.lock.lock"
)

// Frozen #292 wire type. Keep the privileged command free of broker,
// model and notification imports, including package initialization.
type paperControl struct {
	SchemaVersion      int       `json:"schema_version"`
	Initialized        bool      `json:"initialized"`
	AccountID          string    `json:"account_id,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
	SessionDate        string    `json:"session_date,omitempty"`
	DayStartEquityUSD  float64   `json:"day_start_equity_usd,omitempty"`
	HighWaterEquityUSD float64   `json:"high_water_equity_usd,omitempty"`
	BreakerTripped     bool      `json:"breaker_tripped"`
	// nil means the state predates independent operator-latch tracking.
	OperatorKillSwitchLatched *bool  `json:"operator_kill_switch_latched,omitempty"`
	LockoutLatched            bool   `json:"lockout_latched"`
	LockoutReason             string `json:"lockout_reason,omitempty"`
	ReconciliationPending     bool   `json:"reconciliation_pending"`
	PendingClientOrderID      string `json:"pending_client_order_id,omitempty"`
}

type receipt struct {
	Known       int64       `json:"known_local_microusd"`
	Incremental int64       `json:"incremental_spend_microusd"`
	External    string      `json:"external_exposure"`
	Revision    string      `json:"revision"`
	Slot        time.Time   `json:"slot_end_utc"`
	Started     time.Time   `json:"started_utc"`
	Flat        time.Time   `json:"paper_flat_utc"`
	BTCAt       time.Time   `json:"btc_received_utc"`
	ETHAt       time.Time   `json:"eth_received_utc"`
	Collected   time.Time   `json:"collected_utc"`
	Admitted    time.Time   `json:"admitted_utc"`
	BTC         json.Number `json:"btc_usd"`
	ETH         json.Number `json:"eth_usd"`
}

func positive(n json.Number) bool {
	value, err := n.Float64()
	return err == nil && len(n) <= 32 && decimal.MatchString(string(n)) && value > 0
}

func validRow(a approval, now time.Time, slot int64, raw string) bool {
	var r receipt
	if len(raw) > 2048 || !canonical([]byte(raw), &r) || r.Known != a.Prior || r.Incremental != 0 || r.External != "unknown" ||
		r.Revision != revision || !positive(r.BTC) || !positive(r.ETH) ||
		!r.Slot.Equal(time.Unix(slot, 0)) || slot%300 != 0 || r.Slot.Before(a.From.Add(2*time.Minute)) ||
		r.Started.Before(r.Slot.Add(30*time.Second)) || r.Admitted.Sub(r.Started) > 80*time.Second ||
		r.Admitted.Sub(r.Slot) > 120*time.Second || !r.Admitted.Before(a.Until) || r.Admitted.After(now) {
		return false
	}
	var prev time.Time
	for _, t := range []time.Time{r.Slot, r.Started, r.Flat, r.BTCAt, r.ETHAt, r.Collected, r.Admitted} {
		if t.Location() != time.UTC || t.Before(prev) {
			return false
		}
		prev = t
	}
	return true
}

// The independent inspector runs as the isolated service UID. It reads
// only an idle, prepared #292 database with the pinned complete schema.
func verifiedSchema(ctx context.Context, tx *sql.Tx) bool {
	rows, err := tx.QueryContext(ctx, `SELECT type,name,tbl_name,coalesce(sql,'')
  FROM sqlite_schema ORDER BY type,name LIMIT 128`)
	if err != nil {
		return false
	}
	defer func() { _ = rows.Close() }()
	h := sha256.New()
	for rows.Next() {
		var kind, name, table, ddl string
		if rows.Scan(&kind, &name, &table, &ddl) != nil {
			return false
		}
		_, _ = fmt.Fprintf(h, "%q %q %q %q\n", kind, name, table, ddl)
	}
	return rows.Err() == nil && hex.EncodeToString(h.Sum(nil)) == schemaSHA
}

func readProjection(ctx context.Context, tx *sql.Tx, a approval, hash []byte, file string, now time.Time, trail *[]string) (*projection, error) {
	p := &projection{Slots: []int64{}}
	var binding []byte
	var pending int
	if !verifiedSchema(ctx, tx) || tx.QueryRowContext(ctx, `SELECT observations,last_slot,last_hash,account_pending
  FROM crypto_stage2 WHERE singleton=1 AND file_id=? AND approval=?
  AND settled_floor=0 AND reservations=0
  AND (SELECT count(*) FROM crypto_stage2)=1
  AND (SELECT count(*) FROM ai_monthly_budget)=1
  AND EXISTS(SELECT 1 FROM ai_monthly_budget WHERE month=? AND typeof(month)='text'
   AND typeof(reserved_microusd)='integer' AND reserved_microusd=0
   AND typeof(spent_microusd)='integer' AND spent_microusd=0)
  AND (SELECT count(*) FROM ai_budget_admission_state)=1
  AND EXISTS(SELECT 1 FROM ai_budget_admission_state WHERE singleton=1 AND typeof(paused)='integer' AND paused=0)
  AND NOT EXISTS(SELECT 1 FROM ai_budget_reservations)
  AND NOT EXISTS(SELECT 1 FROM ai_budget_dispatches)
  AND NOT EXISTS(SELECT 1 FROM ai_usage_receipts)
  AND NOT EXISTS(SELECT 1 FROM ai_budget_unquantified_latches)
  AND NOT EXISTS(SELECT 1 FROM ai_budget_overrun_latches)`, file, hash, a.Month).Scan(&p.Count, &p.Last, &binding, &pending) != nil ||
		p.Count < 0 || p.Count > 288 {
		return nil, errEvidence
	}
	if pending == 1 {
		return nil, errInFlight
	}
	if pending != 0 {
		return nil, errEvidence
	}
	rows, err := tx.QueryContext(ctx, `SELECT slot_end,receipt FROM crypto_observations ORDER BY slot_end LIMIT 289`)
	if err != nil {
		return nil, errEvidence
	}
	defer func() { _ = rows.Close() }()
	var last int64
	for rows.Next() {
		var slot int64
		var raw string
		if rows.Scan(&slot, &raw) != nil || slot <= last || !validRow(a, now, slot, raw) {
			return nil, errEvidence
		}
		p.Slots = append(p.Slots, slot)
		*trail = append(*trail, digest([]byte(raw)))
		p.Receipt = &raw
		last = slot
	}
	if rows.Err() != nil || p.Count != len(p.Slots) || p.Last != last {
		return nil, errEvidence
	}
	if p.Receipt != nil {
		sum := digest([]byte(*p.Receipt))
		if sum != hex.EncodeToString(binding) {
			return nil, errEvidence
		}
		p.Hash = &sum
	} else if binding != nil {
		return nil, errEvidence
	}
	return p, nil
}

type inspection struct {
	Approval string     `json:"approval"`
	File     string     `json:"file"`
	Permit   string     `json:"permit"`
	State    string     `json:"state"`
	At       int64      `json:"at"`
	Trail    []string   `json:"trail"`
	Data     projection `json:"data"`
}

type inspector struct {
	files
	uid uint32
	gid uint32
}

func (s inspector) name(key string) string { return s.path(ledgerDir + "/" + key) }

func (s inspector) permit(a approval, raw []byte, state string) (string, error) {
	base, err := strconv.ParseFloat(a.Equity, 64)
	if err != nil {
		return "", errEvidence
	}
	header := a.From.AppendFormat(bytes.Clone(raw), "2006-01-02T15:04:05.000000000Z")
	binding := fmt.Appendf(bytes.Clone(header), "/%s/%g", a.Account, base)
	for _, key := range []string{runnerLock, controlFile + ".lock"} {
		st, err := attribute(s.name(key), s.uid, 0600, 0)
		if err != nil {
			return "", errEvidence
		}
		binding = fmt.Appendf(binding, "/%d/%d/%d/%d", st.dev, st.ino, st.changed.Sec, st.changed.Nsec)
	}
	sum := sha256.Sum256(binding)
	seal := append(header, sum[:]...)
	want, absent := "campaign.used", "campaign.ready"
	if state == prepared {
		want, absent = absent, want
	}
	if !missing(s.name(absent)) {
		return "", errEvidence
	}
	data, err := readFile(s.name(want), s.uid, 0600, 94)
	if err != nil || !bytes.Equal(data, seal) {
		return "", errEvidence
	}
	lease, err := os.OpenFile(s.name(want), os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", errEvidence
	}
	defer func() { _ = lease.Close() }()
	err = unix.Flock(int(lease.Fd()), unix.LOCK_SH|unix.LOCK_NB)
	if (state == active && !errors.Is(err, unix.EWOULDBLOCK)) || (state != active && err != nil) {
		return "", errEvidence
	}
	if state == terminal {
		attempt, e := readFile(s.name("campaign.halt"), s.uid, 0600, 32)
		if e != nil || string(attempt) != "attempted\n" {
			return "", errEvidence
		}
	} else if !missing(s.name("campaign.halt")) {
		return "", errEvidence
	}
	return digest(seal), nil
}

func (s inspector) control(a approval, state string, now time.Time) (paperControl, error) {
	raw, err := readFile(s.name(controlFile), s.uid, 0600, 16<<10)
	var c paperControl
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return paperControl{}, errEvidence
	}
	exact, err := json.MarshalIndent(c, "", "  ")
	v, e := strconv.ParseFloat(a.Equity, 64)
	if err != nil || e != nil || !bytes.Equal(exact, raw) || c.SchemaVersion != 1 || !c.Initialized || c.AccountID != a.Account ||
		c.DayStartEquityUSD != v || c.HighWaterEquityUSD != v || c.ReconciliationPending || c.PendingClientOrderID != "" ||
		c.BreakerTripped || c.OperatorKillSwitchLatched == nil || c.UpdatedAt.Location() != time.UTC ||
		c.UpdatedAt.Before(a.From) || c.UpdatedAt.After(now) {
		return paperControl{}, errEvidence
	}
	if state == terminal {
		// #292's operator latch changes UpdatedAt, not the last observed session.
		if !c.LockoutLatched || !*c.OperatorKillSwitchLatched || c.LockoutReason != "operator_kill_switch" {
			return paperControl{}, errEvidence
		}
	} else if c.LockoutLatched || *c.OperatorKillSwitchLatched || c.LockoutReason != "" ||
		!c.UpdatedAt.Before(a.Until) || c.SessionDate != c.UpdatedAt.Format(time.DateOnly) {
		return paperControl{}, errEvidence
	}
	return c, nil
}

func (s inspector) inspect(ctx context.Context, state string, now time.Time) (inspection, error) {
	var out inspection
	if state != prepared && state != active && state != terminal {
		return out, errEvidence
	}
	if _, err := s.directory(ledgerDir, s.uid, 0700); err != nil {
		return out, errEvidence
	}
	a, hash, err := s.approved(s.gid)
	if err != nil || now.Before(a.From) || (state != terminal && !now.Before(a.Until)) {
		return out, errEvidence
	}
	raw, err := hex.DecodeString(hash)
	if err != nil {
		return out, errEvidence
	}
	lock, err := os.OpenFile(s.name(runnerLock), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return out, errEvidence
	}
	defer func() { _ = lock.Close() }()
	if leaseErr := unix.Flock(int(lock.Fd()), unix.LOCK_SH|unix.LOCK_NB); leaseErr != nil {
		if errors.Is(leaseErr, unix.EWOULDBLOCK) {
			return out, errInFlight
		}
		return out, errEvidence
	}
	seal, err := s.permit(a, raw, state)
	if err != nil {
		return out, errEvidence
	}
	control, err := s.control(a, state, now)
	if err != nil {
		return out, errEvidence
	}
	name := s.name("stage2.sqlite")
	info, err := attribute(name, s.uid, 0600, 64<<20)
	if err != nil || info.size == 0 || !missing(name+"-wal") || !missing(name+"-shm") || !missing(name+"-journal") {
		return out, errEvidence
	}
	file := fmt.Sprintf("%d/%d", info.dev, info.ino)
	u := url.URL{Scheme: "file", Path: filepath.Clean(name), RawQuery: "mode=ro&_pragma=query_only(ON)&_pragma=trusted_schema(OFF)&_pragma=temp_store(MEMORY)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return out, errEvidence
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, errEvidence
	}
	defer func() { _ = tx.Rollback() }()
	trail := []string{}
	data, err := readProjection(ctx, tx, a, raw, file, now, &trail)
	if err == errInFlight {
		return out, errInFlight
	}
	if err != nil || (state == prepared && data.Count != 0) || tx.Commit() != nil {
		return out, errEvidence
	}
	end, e := attribute(name, s.uid, 0600, 64<<20)
	if e != nil || info != end {
		return out, errEvidence
	}
	// Latching rewrites UpdatedAt but preserves the original session date.
	// An idle, unlatched control with history must match the last paired read.
	if data.Receipt != nil {
		var r receipt
		if !canonical([]byte(*data.Receipt), &r) || control.SessionDate != r.Collected.Format(time.DateOnly) ||
			control.UpdatedAt.Before(r.Collected) || (state != terminal && !control.UpdatedAt.Equal(r.Collected)) {
			return out, errEvidence
		}
	} else if control.SessionDate != a.From.Format(time.DateOnly) && control.SessionDate != a.From.Add(150*time.Second).Format(time.DateOnly) {
		return out, errEvidence
	}
	return inspection{hash, file, seal, state, control.UpdatedAt.UnixMilli(), trail, *data}, nil
}
