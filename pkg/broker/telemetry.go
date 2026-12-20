package broker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"gelt/internal/money"
	"gelt/pkg/robinhood"
)

type AccountTelemetry struct {
	TotalEquity     money.Decimal `json:"total_equity"`
	CashBuyingPower money.Decimal `json:"cash_buying_power"`
	Positions       []Position    `json:"positions"`
}

type Position struct {
	Symbol        string        `json:"symbol"`
	Quantity      money.Decimal `json:"quantity"`
	UnrealizedPnL money.Decimal `json:"unrealized_pnl"`
}

// GetAccountTelemetry queries the live Robinhood MCP wrapper methods for actual account data.
func GetAccountTelemetry(cfg *robinhood.MCPConfig) (*AccountTelemetry, error) {
	if cfg == nil || cfg.ServerURL == "" {
		return nil, fmt.Errorf("robinhood MCP server URL is not configured")
	}

	accountNumber := cfg.AccountID
	if accountNumber == "" {
		accountNumber = "DEMO_ACCOUNT_123456"
	}

	reqBody := robinhood.MCPRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params: robinhood.MCPParams{
			Name: "get_account",
			Arguments: map[string]interface{}{
				"account_number": accountNumber,
			},
		},
	}

	data, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %v", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest("POST", cfg.ServerURL, bytes.NewBuffer(data))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if cfg.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("network error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var mcpResp robinhood.MCPResponse
	if err := json.NewDecoder(resp.Body).Decode(&mcpResp); err != nil {
		return nil, fmt.Errorf("failed to decode response")
	}

	if mcpResp.Error != nil {
		return nil, fmt.Errorf("MCP Error: %s", mcpResp.Error.Message)
	}

	var result struct {
		AccountTelemetry
		BuyingPower    *money.Decimal `json:"buying_power"`
		PortfolioValue money.Decimal  `json:"portfolio_value"`
		Total          *money.Decimal `json:"total_equity"`
	}
	if json.Unmarshal(mcpResp.Result, &result) != nil {
		return nil, fmt.Errorf("failed to unmarshal result")
	}
	if result.BuyingPower != nil {
		result.CashBuyingPower = *result.BuyingPower
	}
	result.TotalEquity = result.PortfolioValue
	if result.Total != nil {
		result.TotalEquity = *result.Total
	}
	if result.Positions == nil {
		result.Positions = []Position{}
	}
	return &result.AccountTelemetry, nil
}
