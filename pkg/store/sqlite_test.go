package store

import (
	"database/sql"
	"sync"
	"testing"
	"time"

	"gelt/internal/money"
)

func TestNewStore(t *testing.T) {
	s, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store after TestNewStore: %v", err)
		}
	})

	// Verify table exists by attempting a query
	var count int
	err = s.db.QueryRow("SELECT COUNT(*) FROM trades").Scan(&count)
	if err != nil {
		t.Fatalf("failed to query trades table: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 rows in new table, got %d", count)
	}
}

func TestInsertTrade(t *testing.T) {
	s, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store after TestInsertTrade: %v", err)
		}
	})

	record := TradeRecord{
		Timestamp:      time.Now(),
		Symbol:         "AAPL",
		Side:           "BUY",
		Quantity:       money.MustParse("10.5"),
		ExecutionPrice: money.MustParse("150.25"),
		RealizedPnL:    money.Int(0),
		ActivePlan:     "TestPlan",
		MacroRegime:    "BULL",
	}

	s.InsertTrade(record)

	// Wait for goroutines to finish
	s.wg.Wait()

	var count int
	err = s.db.QueryRow("SELECT COUNT(*) FROM trades").Scan(&count)
	if err != nil {
		t.Fatalf("failed to query trades table: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 row in table, got %d", count)
	}

	var symbol, side string
	var quantity string
	err = s.db.QueryRow("SELECT symbol, side, quantity FROM trades LIMIT 1").Scan(&symbol, &side, &quantity)
	if err != nil {
		t.Fatalf("failed to query trade details: %v", err)
	}

	if symbol != "AAPL" || side != "BUY" || quantity != "10.5" {
		t.Errorf("inserted data mismatch: got %s, %s, %s", symbol, side, quantity)
	}
}

func TestInsertTradeConcurrency(t *testing.T) {
	s, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store after TestInsertTradeConcurrency: %v", err)
		}
	})

	numTrades := 100
	var wg sync.WaitGroup

	for i := 0; i < numTrades; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			record := TradeRecord{
				Timestamp:      time.Now(),
				Symbol:         "TSLA",
				Side:           "SELL",
				Quantity:       money.Int(int64(idx)),
				ExecutionPrice: money.Int(200),
				RealizedPnL:    money.Int(10),
				ActivePlan:     "TestPlan",
				MacroRegime:    "BEAR",
			}
			s.InsertTrade(record)
		}(i)
	}

	wg.Wait()
	s.wg.Wait()

	var count int
	err = s.db.QueryRow("SELECT COUNT(*) FROM trades").Scan(&count)
	if err != nil {
		t.Fatalf("failed to query trades table: %v", err)
	}
	if count != numTrades {
		t.Errorf("expected %d rows in table, got %d", numTrades, count)
	}
}

func TestInsertDynamicStrategy(t *testing.T) {
	s, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store after TestInsertDynamicStrategy: %v", err)
		}
	})

	id := "test-strat-1"
	definition := []byte(`{"name":"My Strat", "signal":"BUY"}`)

	err = s.InsertDynamicStrategy(id, definition)
	if err != nil {
		t.Fatalf("failed to insert dynamic strategy: %v", err)
	}

	var count int
	err = s.db.QueryRow("SELECT COUNT(*) FROM dynamic_strategies").Scan(&count)
	if err != nil {
		t.Fatalf("failed to query count: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 strategy, got %d", count)
	}
}

func TestGetDynamicStrategies(t *testing.T) {
	s, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store after TestGetDynamicStrategies: %v", err)
		}
	})

	if err := s.InsertDynamicStrategy("id1", []byte(`{"name":"Strat1"}`)); err != nil {
		t.Fatalf("insert first dynamic strategy: %v", err)
	}
	if err := s.InsertDynamicStrategy("id2", []byte(`{"name":"Strat2"}`)); err != nil {
		t.Fatalf("insert second dynamic strategy: %v", err)
	}

	strats, err := s.GetDynamicStrategies()
	if err != nil {
		t.Fatalf("failed to get dynamic strategies: %v", err)
	}

	if len(strats) != 2 {
		t.Fatalf("expected 2 strategies, got %d", len(strats))
	}

	if string(strats["id1"]) != `{"name":"Strat1"}` {
		t.Errorf("unexpected strategy 1: %s", strats["id1"])
	}
}

func TestDeleteDynamicStrategy(t *testing.T) {
	s, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store after TestDeleteDynamicStrategy: %v", err)
		}
	})

	if err := s.InsertDynamicStrategy("id1", []byte(`{"name":"Strat1"}`)); err != nil {
		t.Fatalf("insert first dynamic strategy: %v", err)
	}
	if err := s.InsertDynamicStrategy("id2", []byte(`{"name":"Strat2"}`)); err != nil {
		t.Fatalf("insert second dynamic strategy: %v", err)
	}

	err = s.DeleteDynamicStrategy("id1")
	if err != nil {
		t.Fatalf("failed to delete strategy: %v", err)
	}

	strats, err := s.GetDynamicStrategies()
	if err != nil {
		t.Fatalf("get dynamic strategies after deletion: %v", err)
	}
	if len(strats) != 1 {
		t.Fatalf("expected 1 strategy after deletion, got %d", len(strats))
	}
	if _, exists := strats["id1"]; exists {
		t.Errorf("expected id1 to be deleted")
	}
}

const legacyTrades = `CREATE TABLE trades (
	id INTEGER PRIMARY KEY AUTOINCREMENT, timestamp DATETIME NOT NULL,
	symbol TEXT NOT NULL, side TEXT NOT NULL, quantity REAL NOT NULL,
	execution_price REAL NOT NULL, realized_pnl REAL NOT NULL,
	active_plan TEXT NOT NULL, macro_regime TEXT NOT NULL);`

func TestTradeDecimalStorage(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "new"
		if legacy {
			name = "legacy"
		}
		t.Run(name, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			s := &Store{db: db}
			t.Cleanup(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
			if legacy {
				_, err = db.Exec(legacyTrades + `
					INSERT INTO trades VALUES(1, CURRENT_TIMESTAMP,'OLD','BUY',0.25,100.12345678901234,2.5,'plan','test');
					INSERT INTO trades SELECT 7,timestamp,symbol,side,quantity,execution_price,realized_pnl,active_plan,macro_regime FROM trades;
					DELETE FROM trades WHERE id=7;`)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := s.migrate(); err != nil {
				t.Fatal(err)
			}
			var columns int
			if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('trades')
					WHERE name IN ('quantity','execution_price','realized_pnl') AND type='TEXT' AND "notnull"=1`).Scan(&columns); err != nil || columns != 3 {
				t.Fatalf("TEXT NOT NULL columns: %d, %v", columns, err)
			}
			s.InsertTrade(TradeRecord{
				Timestamp: time.Now(), Symbol: "NEW", Side: "SELL",
				Quantity:       money.MustParse("9007199254740993.0100"),
				ExecutionPrice: money.MustParse("0.1234567890123456789"),
				RealizedPnL:    money.MustParse("-1.2500"),
				ActivePlan:     "plan", MacroRegime: "test",
			})
			s.wg.Wait()
			var q, p, r, storage string
			err = db.QueryRow(`SELECT quantity, execution_price, realized_pnl,
				typeof(quantity) || typeof(execution_price) || typeof(realized_pnl)
				FROM trades WHERE symbol='NEW'`).Scan(&q, &p, &r, &storage)
			if err != nil || q != "9007199254740993.01" || p != "0.1234567890123456789" || r != "-1.25" {
				t.Fatalf("trade: %q %q %q: %v", q, p, r, err)
			}
			if storage != "texttexttext" {
				t.Fatal(storage)
			}
			if legacy {
				var nextID int
				if err := db.QueryRow("SELECT id FROM trades WHERE symbol='NEW'").Scan(&nextID); err != nil || nextID != 8 {
					t.Fatalf("next trade ID %d: %v", nextID, err)
				}
				var oldQ, oldPrice, oldPnL, total float64
				if err := db.QueryRow("SELECT quantity,execution_price,realized_pnl FROM trades WHERE id=1 AND quantity=0.25 AND typeof(quantity)='text'").Scan(&oldQ, &oldPrice, &oldPnL); err != nil || oldQ != 0.25 || oldPrice != 100.12345678901234 || oldPnL != 2.5 {
					t.Fatalf("legacy row: %v %v %v: %v", oldQ, oldPrice, oldPnL, err)
				}
				if err := db.QueryRow("SELECT SUM(realized_pnl) FROM trades GROUP BY active_plan").Scan(&total); err != nil || total != 1.25 {
					t.Fatalf("mixed journal sum %v: %v", total, err)
				}
				s.InsertTrade(TradeRecord{Quantity: money.MustParse("0.25")})
				s.wg.Wait()
				if err := s.migrate(); err != nil {
					t.Fatal(err)
				}
				var matches int
				if err := db.QueryRow("SELECT COUNT(*) FROM trades WHERE quantity=0.25").Scan(&matches); err != nil || matches != 2 {
					t.Fatalf("old and new quantity matches %d: %v", matches, err)
				}
			}
		})
	}
}

func TestTradeMigrationRollsBack(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.Exec(legacyTrades + `
		INSERT INTO trades VALUES(1,CURRENT_TIMESTAMP,'OLD','BUY',0.25,100,0,'plan','test'),
		(2,CURRENT_TIMESTAMP,'BAD','BUY','invalid',100,0,'plan','test');`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err == nil {
		t.Fatal("malformed historical amount accepted")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM trades WHERE
		(id=1 AND typeof(quantity)='real' AND quantity=0.25) OR (id=2 AND quantity='invalid')`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("legacy rows after rollback: %d, %v", count, err)
	}
	if _, err := db.Exec("DELETE FROM trades WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE INDEX keep_trades ON trades(symbol)"); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err == nil {
		t.Fatal("migration would discard a custom index")
	}
	if _, err := db.Exec("DROP INDEX keep_trades"); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err != nil {
		t.Fatalf("retry migration: %v", err)
	}
}
