// Package alerts defines producer-side alert contracts. The notification
// adapter binds the process dispatcher during package initialization.
package alerts

// AlertSeverity represents the severity level of the notification.
type AlertSeverity string

// SeverityInfo indicates an informational notification
const SeverityInfo AlertSeverity = "info"

// SeverityWarning indicates a warning notification
const SeverityWarning AlertSeverity = "warning"

// SeverityCritical indicates a critical notification
const SeverityCritical AlertSeverity = "critical"

// PromotionMetrics holds the empirical evaluation data for shadow-to-live promotion.
type PromotionMetrics struct {
	StrategyName string
	WinRate      float64
	ProfitFactor float64
	VaR          float64
	TradeCount   int
}

type Sink interface {
	Dispatch(AlertSeverity, string, string)
	SendPromotionAlert(PromotionMetrics)
	SendTradeAlert(string, string, string, string, float64, float64, float64, float64)
}

var sink Sink

// Bind is for the delivery adapter during initialization only.
func Bind(s Sink) {
	if sink != nil || s == nil {
		panic("invalid alert binding")
	}
	sink = s
}

func Dispatch(severity AlertSeverity, kind, message string) {
	if sink != nil {
		sink.Dispatch(severity, kind, message)
	}
}

func SendPromotionAlert(m PromotionMetrics) {
	if sink != nil {
		sink.SendPromotionAlert(m)
	}
}

func SendTradeAlert(plan, symbol, side, event string, entry, exit, pnl, pct float64) {
	if sink != nil {
		sink.SendTradeAlert(plan, symbol, side, event, entry, exit, pnl, pct)
	}
}
