package robinhood

import (
	"database/sql"
	"path/filepath"
	"testing"

	"gelt/internal/money"
	"gelt/pkg/store"
)

func TestExecuteSandboxOrder(t *testing.T) {
	for _, tc := range []struct {
		name, quantity, amount, price string
	}{
		{"whole", "10", "1500", "150"},
		{"fractional", "0.100000000000000001", "0.300000000000000003", "3"},
		{"recurring", "3", "1", "1/3"},
		{"nonpositive", "-3", "1", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sandbox.db")
			journal, err := store.NewStore(path)
			if err != nil {
				t.Fatal(err)
			}
			cfg := &MCPConfig{IsSandbox: true}
			quantity, amount := money.MustParse(tc.quantity), money.MustParse(tc.amount)
			result, orderErr := ExecuteSandboxOrder(cfg, "AAPL", quantity, amount, "BUY", journal)
			// Close drains the asynchronous writer before opening the independent reader.
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			if orderErr != nil {
				t.Fatal(orderErr)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			defer func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			}()
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM trades").Scan(&count); err != nil || count != 1 {
				t.Fatalf("trade count %d: %v", count, err)
			}
			var symbol, side, qty, price, pnl string
			if err := db.QueryRow("SELECT symbol, side, quantity, execution_price, realized_pnl FROM trades").Scan(&symbol, &side, &qty, &price, &pnl); err != nil {
				t.Fatal(err)
			}
			if symbol != "AAPL" || side != "BUY" || qty != tc.quantity || price != tc.price || pnl != "0" {
				t.Fatalf("unexpected trade: %s %s %s %s %s", symbol, side, qty, price, pnl)
			}
			var fill money.Decimal
			if err := fill.UnmarshalJSON([]byte(`"` + price + `"`)); err != nil {
				t.Fatal(err)
			}
			if quantity.Sign() > 0 && fill.Mul(money.MustParse(qty)) != amount {
				t.Fatal("journal did not conserve notional")
			}
			if result == nil || result.Status != "FILLED" || result.Quantity != quantity.Float64() || result.FillPrice != fill.Float64() {
				t.Fatalf("unexpected display: %+v", result)
			}
		})
	}
}
