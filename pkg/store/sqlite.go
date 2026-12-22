package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gelt/internal/money"

	_ "modernc.org/sqlite"
)

// TradeRecord represents a single trade execution to be stored in the journal.
type TradeRecord struct {
	Timestamp      time.Time
	Symbol         string
	Side           string
	Quantity       money.Decimal
	ExecutionPrice money.Decimal
	RealizedPnL    money.Decimal
	ActivePlan     string
	MacroRegime    string
}

// Store manages database connections and asynchronous writes.
type Store struct {
	db *sql.DB
	wg sync.WaitGroup
}

// NewStore initializes the SQLite database, provisions the file, and runs migrations.
// It uses modernc.org/sqlite driver.
func NewStore(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// For SQLite, it's generally safe to limit open connections to avoid "database is locked"
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping sqlite database: %w", err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to configure sqlite busy timeout: %w", err)
	}

	store := &Store{db: db}

	if err := store.migrate(); err != nil {
		if closeErr := store.Close(); closeErr != nil {
			return nil, fmt.Errorf("failed to run migrations: %w", errors.Join(err, fmt.Errorf("failed to close database: %w", closeErr)))
		}
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	return store, nil
}

const tradeColumns = `(
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp DATETIME NOT NULL,
		symbol TEXT NOT NULL,
		side TEXT NOT NULL,
		quantity TEXT NOT NULL,
		execution_price TEXT NOT NULL,
		realized_pnl TEXT NOT NULL,
		active_plan TEXT NOT NULL,
		macro_regime TEXT NOT NULL
	)`

func (s *Store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := "CREATE TABLE IF NOT EXISTS trades " + tradeColumns + `;
	CREATE TABLE IF NOT EXISTS feature_cache (
		feature_key TEXT NOT NULL,
		timestamp INTEGER NOT NULL,
		value REAL NOT NULL,
		meta TEXT,
		PRIMARY KEY(feature_key, timestamp)
	);

	CREATE INDEX IF NOT EXISTS idx_feature_cache_key_time
	ON feature_cache(feature_key, timestamp);

	CREATE TABLE IF NOT EXISTS feature_meta (
		feature_key TEXT PRIMARY KEY,
		last_updated DATETIME NOT NULL,
		cached_start INTEGER NOT NULL,
		cached_end INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS dynamic_strategies (
		id TEXT PRIMARY KEY,
		definition JSON,
		created_at DATETIME
	);
	`
	if _, err := tx.Exec(query); err != nil {
		return err
	}
	if err := migrateTradeAmounts(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateTradeAmounts rebuilds only the original journal schema. REAL
// affinity would round even bound strings on the next insert.
func migrateTradeAmounts(tx *sql.Tx) error {
	var legacy bool
	if err := tx.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM pragma_table_info('trades')
		WHERE name IN ('quantity', 'execution_price', 'realized_pnl')
		  AND upper(type) = 'REAL'
	)`).Scan(&legacy); err != nil || !legacy {
		return err
	}

	// Never drop custom columns, constraints, indexes or triggers, or
	// cascade into referencing tables when replacing the original table.
	var ddl string
	var dependent bool
	if err := tx.QueryRow(`SELECT sql,
		EXISTS (SELECT 1 FROM sqlite_schema WHERE tbl_name='trades' AND type IN ('index','trigger'))
		OR EXISTS (SELECT 1 FROM sqlite_schema AS s, pragma_foreign_key_list(s.name) AS fk
			WHERE s.type='table' AND fk."table"='trades' COLLATE NOCASE)
		FROM sqlite_schema WHERE type='table' AND name='trades'`).Scan(&ddl, &dependent); err != nil {
		return err
	}
	normalize := func(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }
	original := tradeColumns
	for _, name := range []string{"quantity", "execution_price", "realized_pnl"} {
		original = strings.Replace(original, name+" TEXT", name+" REAL", 1)
	}
	if dependent || normalize(ddl) != normalize("CREATE TABLE trades "+original) {
		return errors.New("unsupported legacy trades schema")
	}
	if _, err := tx.Exec("CREATE TABLE trades_decimal " + tradeColumns); err != nil {
		return err
	}
	if err := copyTradeAmounts(tx); err != nil {
		return err
	}
	// Retain the AUTOINCREMENT high-water mark even after deleted rows.
	_, err := tx.Exec(`
		DELETE FROM sqlite_sequence WHERE name='trades_decimal';
		INSERT INTO sqlite_sequence(name,seq)
			SELECT 'trades_decimal',seq FROM sqlite_sequence WHERE name='trades';
		DROP TABLE trades;
		ALTER TABLE trades_decimal RENAME TO trades;`)
	return err
}

func copyTradeAmounts(tx *sql.Tx) (retErr error) {
	// Scan to strings for database/sql's round-trip representation of
	// legacy REAL values. SQLite CAST AS TEXT can discard significant digits.
	rows, err := tx.Query("SELECT id, quantity, execution_price, realized_pnl FROM trades")
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, rows.Close()) }()
	for rows.Next() {
		var id int64
		var values [3]string
		if err := rows.Scan(&id, &values[0], &values[1], &values[2]); err != nil {
			return err
		}
		for i, raw := range values {
			d, err := money.Parse(raw)
			if err != nil {
				return fmt.Errorf("invalid amount in legacy trade %d: %w", id, err)
			}
			values[i] = d.String()
		}
		if _, err := tx.Exec(`INSERT INTO trades_decimal
			SELECT id, timestamp, symbol, side, ?, ?, ?, active_plan, macro_regime
			FROM trades WHERE id=?`, values[0], values[1], values[2], id); err != nil {
			return err
		}
	}
	return rows.Err()
}

// InsertTrade asynchronously logs a completed trade into the database.
// It is thread-safe.
func (s *Store) InsertTrade(trade TradeRecord) {
	if !trade.Quantity.Valid() || !trade.ExecutionPrice.Valid() || !trade.RealizedPnL.Valid() {
		log.Print("failed to insert trade: invalid decimal")
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		query := `
		INSERT INTO trades (
			timestamp, symbol, side, quantity, execution_price,
			realized_pnl, active_plan, macro_regime
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?);
		`
		_, err := s.db.Exec(
			query,
			trade.Timestamp,
			trade.Symbol,
			trade.Side,
			trade.Quantity.String(),
			trade.ExecutionPrice.String(),
			trade.RealizedPnL.String(),
			trade.ActivePlan,
			trade.MacroRegime,
		)
		if err != nil {
			log.Printf("failed to insert trade: %v", err)
		}
	}()
}

// Close waits for all pending asynchronous writes to complete and closes the database connection.
func (s *Store) Close() error {
	s.wg.Wait()
	return s.db.Close()
}

// InsertDynamicStrategy stores a new dynamic strategy definition.
func (s *Store) InsertDynamicStrategy(id string, definition []byte) error {
	query := `INSERT INTO dynamic_strategies (id, definition, created_at) VALUES (?, ?, ?)`
	_, err := s.db.Exec(query, id, string(definition), time.Now().UTC().Format(time.RFC3339))
	return err
}

// GetDynamicStrategies retrieves all dynamic strategies.
func (s *Store) GetDynamicStrategies() (results map[string][]byte, retErr error) {
	query := `SELECT id, definition FROM dynamic_strategies`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := rows.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("failed to close dynamic strategy rows: %w", err))
		}
	}()

	results = make(map[string][]byte)
	for rows.Next() {
		var id, definition string
		if err := rows.Scan(&id, &definition); err != nil {
			return nil, err
		}
		results[id] = []byte(definition)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return results, nil
}

// DeleteDynamicStrategy removes a dynamic strategy by ID.
func (s *Store) DeleteDynamicStrategy(id string) error {
	query := `DELETE FROM dynamic_strategies WHERE id = ?`
	_, err := s.db.Exec(query, id)
	return err
}
