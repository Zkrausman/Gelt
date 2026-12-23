package telemetry

import (
	"fmt"
	"strings"
	"time"
)

// TradeThesis captures the complete decision context, technical signals, risk guardrails, and execution evidence for a trade.
type TradeThesis struct {
	ID              string    `json:"id"`
	Symbol          string    `json:"symbol"`
	Side            string    `json:"side"` // "buy" or "sell"
	AmountUSD       float64   `json:"amount_usd"`
	ConfluenceScore float64   `json:"confluence_score"`
	Bias            string    `json:"bias"`
	Signals         []string  `json:"signals"`
	Catalyst        string    `json:"catalyst"`
	ModelUsed       string    `json:"model_used,omitempty"`
	StopLossPct     float64   `json:"stop_loss_pct"`
	TargetProfitPct float64   `json:"target_profit_pct"`
	OrderID         string    `json:"order_id,omitempty"`
	FillPrice       float64   `json:"fill_price,omitempty"`
	Quantity        float64   `json:"quantity,omitempty"`
	Status          string    `json:"status"` // "SUBMITTED", "FILLED", "CANCELLED", "REJECTED"
	Timestamp       time.Time `json:"timestamp"`
}

// FormatSelfDoc returns Thneed-compliant Rationale and Evidence string blocks for a trade thesis.
func (t TradeThesis) FormatSelfDoc() (rationale string, evidence string) {
	signalsStr := strings.Join(t.Signals, ", ")
	if signalsStr == "" {
		signalsStr = "None specified"
	}
	modelStr := t.ModelUsed
	if modelStr == "" {
		modelStr = "n/a"
	}

	rationale = fmt.Sprintf(`[bd-3qwe self-doc] RATIONALE
- Problem Context: Execute %s trade for %s ($%.2f notional).
- Catalyst & Confluence: Confluence Score %.1f/100 (%s Bias). Active signals: %s. Model Used: %s. Catalyst: %s.
- Scope & Risk: Mandatory Stop-Loss set at %.1f%% below entry. Target profit set at +%.1f%%.`,
		strings.ToUpper(t.Side), t.Symbol, t.AmountUSD,
		t.ConfluenceScore, t.Bias, signalsStr, modelStr, t.Catalyst,
		t.StopLossPct, t.TargetProfitPct,
	)

	evidence = fmt.Sprintf(`[bd-3qwe self-doc] EVIDENCE
- Order ID: %s
- Fill Details: Price $%.2f | Quantity %.6f shares | Status: %s
- Timestamp: %s`,
		t.OrderID, t.FillPrice, t.Quantity, t.Status,
		t.Timestamp.Format(time.RFC3339),
	)

	return rationale, evidence
}
