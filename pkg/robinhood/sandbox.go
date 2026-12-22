package robinhood

import (
	"fmt"
	"math/rand"
	"time"

	"gelt/internal/money"
	"gelt/pkg/store"
)

// ExecuteSandboxOrder simulates the execution of an order in a sandbox environment.
// It bypasses the live MCP tool invocation and logs the simulated trade execution to the local journal.
func ExecuteSandboxOrder(cfg *MCPConfig, symbol string, quantity, amountUSD money.Decimal, side string, journal *store.Store) (*OrderResult, error) {
	if cfg == nil {
		return nil, fmt.Errorf("sandbox order requires MCPConfig")
	}

	if !quantity.Valid() || !amountUSD.Valid() {
		return nil, fmt.Errorf("invalid sandbox quantity or amount")
	}
	fillPrice := money.Int(0)
	if quantity.Sign() > 0 {
		fillPrice = amountUSD.Quo(quantity)
		if !fillPrice.Valid() {
			return nil, fmt.Errorf("sandbox fill price out of range")
		}
	}

	// Generate a simulated order ID
	orderID := fmt.Sprintf("rh-sandbox-%04x-%04x-%d", rand.Intn(0xffff), rand.Intn(0xffff), time.Now().UnixNano())

	result := &OrderResult{
		OrderID:   orderID,
		Symbol:    symbol,
		Quantity:  quantity.Float64(),
		Side:      side,
		Status:    "FILLED",
		FillPrice: fillPrice.Float64(),
	}

	// Write dry-run payload to gelt_journal.db (or the provided store)
	if journal != nil {
		trade := store.TradeRecord{
			Timestamp:      time.Now().UTC(),
			Symbol:         symbol,
			Side:           side,
			Quantity:       quantity,
			ExecutionPrice: fillPrice,
			RealizedPnL:    money.Int(0),
			ActivePlan:     "sandbox-dry-run",
			MacroRegime:    "sandbox-regime",
		}
		journal.InsertTrade(trade)
	} else {
		return nil, fmt.Errorf("journal store is required for sandbox dry-run logging")
	}

	return result, nil
}
