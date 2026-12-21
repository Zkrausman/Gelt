package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var errUnsupportedSchemaVersion = errors.New("unsupported fleet schema version")

const fleetV1 = `
PRAGMA user_version=1;
CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_utc TEXT NOT NULL);
CREATE TABLE strategies(strategy_id TEXT PRIMARY KEY NOT NULL, rule_digest TEXT NOT NULL, symbol TEXT NOT NULL, schema_name TEXT NOT NULL, stage TEXT NOT NULL, config_json TEXT NOT NULL, created_utc TEXT NOT NULL);
CREATE TABLE market_bars(symbol TEXT NOT NULL, timeframe TEXT NOT NULL, bar_ts TEXT NOT NULL, open TEXT, high TEXT, low TEXT, close TEXT, volume TEXT, source TEXT NOT NULL, PRIMARY KEY(symbol,timeframe,bar_ts));
CREATE TABLE virtual_books(strategy_id TEXT PRIMARY KEY NOT NULL REFERENCES strategies(strategy_id), mode TEXT NOT NULL, cash TEXT NOT NULL, qty TEXT NOT NULL, basis TEXT NOT NULL, realized_pnl TEXT NOT NULL, fees TEXT NOT NULL, equity TEXT NOT NULL, peak_equity TEXT NOT NULL, drawdown TEXT NOT NULL, last_bar_ts TEXT, freshness TEXT NOT NULL);
CREATE TABLE fills(strategy_id TEXT NOT NULL, fill_id TEXT NOT NULL, bar_ts TEXT NOT NULL, symbol TEXT NOT NULL, side TEXT NOT NULL, qty TEXT NOT NULL, price TEXT NOT NULL, fee_usd TEXT NOT NULL, slippage_usd TEXT NOT NULL, PRIMARY KEY(strategy_id,fill_id));
CREATE TABLE equity_points(strategy_id TEXT NOT NULL, bar_ts TEXT NOT NULL, equity TEXT NOT NULL, cash TEXT NOT NULL, drawdown TEXT NOT NULL, regime TEXT NOT NULL, PRIMARY KEY(strategy_id,bar_ts));
CREATE TABLE lifecycle_receipts(idempotency_key TEXT PRIMARY KEY NOT NULL, seq INTEGER NOT NULL, ts_utc TEXT NOT NULL, strategy_id TEXT NOT NULL, from_stage TEXT NOT NULL, to_stage TEXT NOT NULL, rule_digest TEXT NOT NULL, reason_code TEXT NOT NULL, metrics_json TEXT NOT NULL);
CREATE TABLE alerts(alert_id TEXT PRIMARY KEY NOT NULL, ts_utc TEXT NOT NULL, event_type TEXT NOT NULL, severity TEXT NOT NULL, strategy_id TEXT, message TEXT NOT NULL, decision TEXT NOT NULL);
`

// OpenFleetStore accepts a dedicated file. Connection-local settings are
// reapplied by the driver each time database/sql replaces a connection.
func OpenFleetStore(dsn string) (*FleetStore, error) {
	if dsn == "" {
		return nil, errors.New("missing fleet path")
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := sql.Open("sqlite", dsn+sep+"_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = migrateFleet(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &FleetStore{db: db}, nil
}

func migrateFleet(db *sql.DB) error {
	var userVersion int
	if err := db.QueryRow("PRAGMA user_version").Scan(&userVersion); err != nil {
		return err
	}
	if userVersion > 1 {
		return fmt.Errorf("%w: %d", errUnsupportedSchemaVersion, userVersion)
	}
	var count, migrations int
	if err := db.QueryRow(`SELECT count(*),count(*) FILTER (WHERE name='schema_migrations') FROM sqlite_master WHERE type='table'`).Scan(&count, &migrations); err != nil {
		return err
	}
	if migrations != 0 {
		var v int
		if err := db.QueryRow("SELECT coalesce(max(version),0) FROM schema_migrations").Scan(&v); err != nil {
			return err
		}
		if v != 1 {
			return fmt.Errorf("%w: %d", errUnsupportedSchemaVersion, v)
		}
		// Only reopen the frozen DDL we created. A matching version or
		// column name alone does not ensure TEXT affinity or unique keys.
		for stmt := range strings.SplitSeq(fleetV1, ";") {
			stmt = strings.TrimSpace(stmt)
			if !strings.HasPrefix(stmt, "CREATE TABLE ") {
				continue
			}
			var found bool
			if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND sql=?)", stmt).Scan(&found); err != nil {
				return err
			}
			if !found {
				return errors.New("incompatible fleet schema")
			}
		}
	} else if count != 0 {
		return errors.New("refusing non-fleet database")
	}
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("fleet requires WAL, got %s", mode)
	}
	if migrations != 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(fleetV1); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO schema_migrations VALUES(1,?)", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *FleetStore) VerifyIntegrity(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	ok := false
	for rows.Next() {
		var msg string
		if err = rows.Scan(&msg); err != nil {
			return err
		}
		if msg != "ok" {
			return fmt.Errorf("fleet integrity: %s", msg)
		}
		ok = true
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if !ok {
		return errors.New("no integrity result")
	}
	return nil
}
