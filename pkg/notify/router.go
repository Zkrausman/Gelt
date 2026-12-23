package notify

import (
	"errors"
	"log/slog"
	"os"
	"time"

	"gelt/internal/audit"
)

type EventType = audit.EventType
type Event = audit.Event
type Router = audit.Router

const (
	DailyDigest           = audit.DailyDigest
	StrategyQualified     = audit.StrategyQualified
	StrategyRejected      = audit.StrategyRejected
	StrategyPromoted      = audit.StrategyPromoted
	StrategyDemoted       = audit.StrategyDemoted
	CircuitBreakerTripped = audit.CircuitBreakerTripped
	FeedGap               = audit.FeedGap
	DaemonHealth          = audit.DaemonHealth
)

func Redact(s string) string { return audit.Redact(s) }

type RouterConfig struct {
	AuditPath            string
	DedupWindow          time.Duration
	Limit                int // per event type per rolling minute
	QuietStart, QuietEnd int // UTC hours, equal disables batching
	Webhook              Webhook
}

var routerLog = slog.New(slog.NewJSONHandler(os.Stdout, nil))

func NewRouter(c RouterConfig) (*Router, error) {
	if !c.Webhook.valid() {
		return nil, errors.New("invalid router configuration")
	}
	cfg := audit.RouterConfig{AuditPath: c.AuditPath, DedupWindow: c.DedupWindow, Limit: c.Limit, QuietStart: c.QuietStart, QuietEnd: c.QuietEnd}
	if c.Webhook.URL != "" {
		cfg.Deliver = func(data []byte) { c.Webhook.send(webhookClient, data) }
	}
	return audit.NewRouter(cfg)
}
