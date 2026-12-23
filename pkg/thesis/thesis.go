// Package thesis provides structured trade thesis generation, local journal storage, and Thneed/Beads brain synchronization for Gelt.
package thesis

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/pkg/telemetry"
)

type TradeThesis = telemetry.TradeThesis

// Journal holds a sequence of logged trade theses.
type Journal struct {
	Theses []TradeThesis `json:"theses"`
}

// SaveJournalEntry appends a TradeThesis record to the local JSON journal file.
func SaveJournalEntry(journalPath string, t TradeThesis) error {
	dir := filepath.Dir(journalPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create journal directory: %w", err)
	}

	var journal Journal
	if data, err := os.ReadFile(journalPath); err == nil {
		_ = json.Unmarshal(data, &journal)
	}

	journal.Theses = append(journal.Theses, t)

	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal journal: %w", err)
	}

	return os.WriteFile(journalPath, data, 0644)
}

// LoadJournal reads all logged TradeThesis records from the local JSON journal file.
func LoadJournal(journalPath string) ([]TradeThesis, error) {
	data, err := os.ReadFile(journalPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []TradeThesis{}, nil
		}
		return nil, fmt.Errorf("failed to read journal file: %w", err)
	}

	var journal Journal
	if err := json.Unmarshal(data, &journal); err != nil {
		return nil, fmt.Errorf("failed to unmarshal journal JSON: %w", err)
	}

	return journal.Theses, nil
}

// ShadowTelemetryRecord captures shadow trading performance stats for Thneed brain self-documentation.
type ShadowTelemetryRecord struct {
	PlanName     string    `json:"plan_name"`
	Mode         string    `json:"mode"` // "LIVE" or "SHADOW"
	TotalTrades  int       `json:"total_trades"`
	WinRate      float64   `json:"win_rate"`
	NetPnLUSD    float64   `json:"-"`
	ProfitFactor float64   `json:"profit_factor"`
	AvgWin       float64   `json:"-"`
	AvgLoss      float64   `json:"-"`
	MaxDrawdown  float64   `json:"-"`
	Timestamp    time.Time `json:"timestamp"`

	// Locally computed zeroes are real values. Only decoded records may
	// have missing or null amounts, which must stay unavailable on export.
	unavailable struct{ net, win, loss, drawdown bool }
}

type telemetryFields ShadowTelemetryRecord
type telemetryJSON[T any] struct {
	*telemetryFields
	NetPnLUSD   T `json:"net_pnl_usd"`
	AvgWin      T `json:"avg_win"`
	AvgLoss     T `json:"avg_loss"`
	MaxDrawdown T `json:"max_drawdown"`
}

// Convert legacy statistics only for display. Use their shortest decimal
// representation so half-cent ties agree with journal decimal rounding.
func (s ShadowTelemetryRecord) MarshalJSON() ([]byte, error) {
	v := telemetryJSON[*money.WireDecimal]{telemetryFields: (*telemetryFields)(&s)}
	for _, field := range []struct {
		amount  float64
		missing bool
		dest    **money.WireDecimal
	}{
		{s.NetPnLUSD, s.unavailable.net, &v.NetPnLUSD},
		{s.AvgWin, s.unavailable.win, &v.AvgWin},
		{s.AvgLoss, s.unavailable.loss, &v.AvgLoss},
		{s.MaxDrawdown, s.unavailable.drawdown, &v.MaxDrawdown},
	} {
		if field.missing && field.amount == 0 {
			continue
		}
		if !money.Ratio(field.amount).Valid() {
			return nil, fmt.Errorf("invalid shadow telemetry amount")
		}
		wire, err := money.ParseWireDecimal(money.Ratio(field.amount).Fixed(2))
		if err != nil {
			return nil, err
		}
		*field.dest = &wire
	}
	return json.Marshal(v)
}

// Accept legacy JSON numbers and decimal strings without changing the
// float statistics consumed by FormatShadowSelfDoc.
func (s *ShadowTelemetryRecord) UnmarshalJSON(raw []byte) error {
	v := telemetryJSON[json.Number]{telemetryFields: (*telemetryFields)(s)}
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	for _, field := range []struct {
		value   json.Number
		missing *bool
		dest    *float64
	}{
		{v.NetPnLUSD, &s.unavailable.net, &s.NetPnLUSD},
		{v.AvgWin, &s.unavailable.win, &s.AvgWin},
		{v.AvgLoss, &s.unavailable.loss, &s.AvgLoss},
		{v.MaxDrawdown, &s.unavailable.drawdown, &s.MaxDrawdown},
	} {
		*field.missing = field.value == ""
		if *field.missing {
			*field.dest = 0
			continue
		}
		n, err := field.value.Float64()
		if err != nil {
			return err
		}
		*field.dest = n
	}
	return nil
}

// FormatShadowSelfDoc returns Thneed-compliant Rationale and Evidence string blocks for shadow engine telemetry.
func (s ShadowTelemetryRecord) FormatShadowSelfDoc() (rationale string, evidence string) {
	pfStr := fmt.Sprintf("%.2f", s.ProfitFactor)
	if math.IsInf(s.ProfitFactor, 0) {
		pfStr = "INF"
	}

	rationale = fmt.Sprintf(`[bd-3qwe self-doc] RATIONALE
- Plan Context: Shadow engine forward-test telemetry for plan %q (%s mode).
- Scope Boundary: Statistical evaluation across %d paper trades with Win Rate %.1f%%.
- Performance Goals: Track virtual PnL delta ($%.2f), Profit Factor %s, and Risk Drawdown limit ($%.2f).`,
		s.PlanName, s.Mode, s.TotalTrades, s.WinRate, s.NetPnLUSD, pfStr, s.MaxDrawdown,
	)

	evidence = fmt.Sprintf(`[bd-3qwe self-doc] EVIDENCE
- Telemetry Metrics: Net PnL $%.2f | Profit Factor %s | Avg Win $%.2f | Avg Loss $%.2f | Max DD $%.2f
- Trade Counts: Total %d trades | Win Rate %.1f%%
- Target Sync: GELT_BEADS_BRAIN_PATH (local path value omitted)
- Timestamp: %s`,
		s.NetPnLUSD, pfStr, s.AvgWin, s.AvgLoss, s.MaxDrawdown,
		s.TotalTrades, s.WinRate,
		s.Timestamp.Format(time.RFC3339),
	)

	return rationale, evidence
}

// SyncShadowTelemetry writes Thneed-formatted shadow telemetry records to the central beads brain target directory.
func SyncShadowTelemetry(targetDir string, record ShadowTelemetryRecord) error {
	if targetDir == "" {
		targetDir = strings.TrimSpace(os.Getenv("GELT_BEADS_BRAIN_PATH"))
	}
	if targetDir == "" {
		return fmt.Errorf("cannot sync shadow telemetry: GELT_BEADS_BRAIN_PATH is not configured")
	}

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("failed to create target directory %s: %w", targetDir, err)
	}

	rationale, evidence := record.FormatShadowSelfDoc()
	content := fmt.Sprintf("# Shadow Telemetry: %s\n\n%s\n\n%s\n", record.PlanName, rationale, evidence)

	fileName := fmt.Sprintf("shadow_telemetry_%s.md", strings.ToLower(record.PlanName))
	filePath := filepath.Join(targetDir, fileName)

	return os.WriteFile(filePath, []byte(content), 0644)
}
