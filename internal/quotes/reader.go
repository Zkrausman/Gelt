// Package quotes exposes only read operations to macro and shadow consumers.
package quotes

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"gelt/internal/money"
)

// MCPConfig holds Robinhood MCP server connection details.
type MCPConfig struct {
	ServerURL string `json:"server_url"`
	AuthToken string `json:"auth_token,omitempty"`
	AccountID string `json:"account_id,omitempty"`
	IsSandbox bool   `json:"is_sandbox,omitempty"`
}

// LiveQuote holds real-time price data for a symbol retrieved from the Robinhood MCP.
type LiveQuote struct {
	Symbol    string
	LastPrice money.Decimal
	AskPrice  money.Decimal
	BidPrice  money.Decimal
}

// IndicatorBar holds a single bar of output from get_equity_technical_indicators.
// Single-output indicators (ema, sma, rsi, vwap, atr, …) populate Value.
// MACD populates MACDLine, Signal, Histogram. Bollinger Bands populate Upper/Middle/Lower.
type IndicatorBar struct {
	BeginsAt  string  `json:"begins_at"`
	Value     float64 `json:"value"`     // single-output indicators
	MACDLine  float64 `json:"macd"`      // macd
	Signal    float64 `json:"signal"`    // macd
	Histogram float64 `json:"histogram"` // macd
	Upper     float64 `json:"upper"`     // bollinger_bands / keltner_channels
	Middle    float64 `json:"middle"`    // bollinger_bands / keltner_channels
	Lower     float64 `json:"lower"`     // bollinger_bands / keltner_channels
}

// TechnicalIndicatorResult is the parsed response from get_equity_technical_indicators.
type TechnicalIndicatorResult struct {
	Symbol   string
	Type     string
	Interval string
	Latest   IndicatorBar // most recent bar (when output=latest)
}

type Reader interface {
	FetchLiveQuote(*MCPConfig, string) (*LiveQuote, error)
	FetchTechnicalIndicator(*MCPConfig, string, string, string, int) (*TechnicalIndicatorResult, error)
}

var reader Reader
var errMissing = errors.New("market data reader unavailable")

// Bind installs the read adapter once during package initialization.
func Bind(r Reader) {
	if r == nil || reader != nil {
		panic("invalid market reader binding")
	}
	reader = r
}

// LoadConfig reads the Robinhood MCP configuration from local user settings.
func LoadConfig(configPath string) (*MCPConfig, error) {
	data, err := os.ReadFile(configPath) // #nosec G304 -- explicit local settings path supplied by the caller, never a provider field.
	if err != nil {
		return nil, fmt.Errorf("failed to read mcp config: %w", err)
	}

	var cfg MCPConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse mcp config: %w", err)
	}

	return &cfg, nil
}

func FetchLiveQuote(c *MCPConfig, symbol string) (*LiveQuote, error) {
	if reader == nil {
		return nil, errMissing
	}
	return reader.FetchLiveQuote(c, symbol)
}

func FetchTechnicalIndicator(c *MCPConfig, symbol, kind, interval string, period int) (*TechnicalIndicatorResult, error) {
	if reader == nil {
		return nil, errMissing
	}
	return reader.FetchTechnicalIndicator(c, symbol, kind, interval, period)
}
