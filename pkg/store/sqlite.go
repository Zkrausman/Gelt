package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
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
	db         *sql.DB
	wg         sync.WaitGroup
	legacyReal bool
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

// migrate creates the required tables if they do not exist.
func (s *Store) migrate() error {
	query := `
	CREATE TABLE IF NOT EXISTS trades (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp DATETIME NOT NULL,
		symbol TEXT NOT NULL,
		side TEXT NOT NULL,
		quantity TEXT NOT NULL,
		execution_price TEXT NOT NULL,
		realized_pnl TEXT NOT NULL,
		active_plan TEXT NOT NULL,
		macro_regime TEXT NOT NULL
	);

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
	if _, err := s.db.Exec(query); err != nil {
		return err
	}
	return s.db.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM pragma_table_info('trades')
		WHERE name IN ('quantity', 'execution_price', 'realized_pnl')
		  AND upper(type) = 'REAL'
	)`).Scan(&s.legacyReal)
}

// Legacy REAL affinity silently rounds numeric strings. Bind canonical UTF-8
// bytes there to avoid coercion without rewriting existing rows. Both forms
// scan into strings. The legacy SUM reads finite decimal PnL in either form.
func (s *Store) tradeValue(d money.Decimal) any {
	if s.legacyReal {
		return []byte(d.String())
	}
	return d.String()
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
			s.tradeValue(trade.Quantity),
			s.tradeValue(trade.ExecutionPrice),
			s.tradeValue(trade.RealizedPnL),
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
