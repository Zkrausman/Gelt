package shadow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gelt/internal/money"
)

const RecordedReplayMaxEntries = 4096
const RecordedStatusReportMaxBytes = 16 << 20

var ErrRecordedReplayLimit = errors.New("recorded replay entry limit exceeded")
var ErrRecordedStatusReportByteLimit = errors.New("recorded status report byte limit exceeded")

var recordedStatusJournalFields = map[string]struct{}{
	"id": {}, "plan_name": {}, "symbol": {}, "asset_class": {}, "side": {},
	"entry_price": {}, "peak_price": {}, "exit_price": {}, "market_price": {},
	"fill_price": {}, "quantity": {}, "amount_usd": {}, "pnl_usd": {},
	"pnl_pct": {}, "stop_loss_pct": {}, "target_pct": {}, "slippage_pct": {},
	"slippage_usd": {}, "status": {}, "intraday_only": {}, "signal_time": {},
	"entry_time": {}, "exit_time": {},
}

// RecordedStatusEntry preserves field presence for journal P&L and slippage,
// which ShadowTrade money.Decimal fields cannot distinguish from absent or null.
// An OPEN zero may be an unmarked entry, so it is conservatively unknown.
type RecordedStatusEntry struct {
	ShadowTrade
	RecordedPnLUSD      *money.Decimal `json:"pnl_usd"`
	RecordedSlippageUSD *money.Decimal `json:"slippage_usd"`
}

// Only historical fill details may be null. Decode through pointers so
// missing observations stay unknown without relaxing mandatory risk inputs.
func (e *RecordedStatusEntry) UnmarshalJSON(data []byte) error {
	type recorded RecordedStatusEntry
	var row recorded
	wire := struct {
		*recorded
		Entry  *money.Decimal `json:"entry_price"`
		Peak   *money.Decimal `json:"peak_price"`
		Exit   *money.Decimal `json:"exit_price"`
		Market *money.Decimal `json:"market_price"`
		Fill   *money.Decimal `json:"fill_price"`
		Qty    *money.Decimal `json:"quantity"`
	}{&row, &row.EntryPrice, &row.PeakPrice, &row.ExitPrice, &row.MarketPrice, &row.FillPrice, &row.Quantity}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*e = RecordedStatusEntry(row)
	return nil
}

// LoadRecordedStatus uses the same atomic journal JSON replay reader as Load
// and GetPerformance, without acquiring a writer lock, migration or latching.
// This is a view of recorded rows, not a capital-integrity or promotion check.
func (s *Store) LoadRecordedStatus() ([]RecordedStatusEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := readJSON[RecordedStatusEntry](s.filePath, "shadow store")
	if err != nil {
		return nil, err
	}
	return validateRecordedStatus(entries)
}

// LoadRecordedStatusForReport bounds the journal read and stops after the
// report entry limit before decoding or validating an oversized row set.
func (s *Store) LoadRecordedStatusForReport() ([]RecordedStatusEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	file, err := openRecordedStatusJournal(s.filePath)
	if os.IsNotExist(err) {
		return []RecordedStatusEntry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read shadow store: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
		return nil, fmt.Errorf("read shadow store: journal is not a regular file")
	}
	if info.Size() > RecordedStatusReportMaxBytes {
		return nil, ErrRecordedStatusReportByteLimit
	}

	data, err := io.ReadAll(io.LimitReader(file, RecordedStatusReportMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read shadow store: %w", err)
	}
	if len(data) > RecordedStatusReportMaxBytes {
		return nil, ErrRecordedStatusReportByteLimit
	}
	return replayRecordedStatusForReport(data)
}

func replayRecordedStatusForReport(data []byte) ([]RecordedStatusEntry, error) {
	if err := rejectDuplicateJournalJSONKeys(data); err != nil {
		return nil, fmt.Errorf("parse shadow store: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('[') {
		return nil, fmt.Errorf("parse shadow store: journal must be a JSON array")
	}
	entries := make([]RecordedStatusEntry, 0, 64)
	for decoder.More() {
		if len(entries) >= RecordedReplayMaxEntries {
			return nil, ErrRecordedReplayLimit
		}
		var entry RecordedStatusEntry
		if err := decoder.Decode(&entry); err != nil {
			return nil, fmt.Errorf("parse shadow store: %w", err)
		}
		entries = append(entries, entry)
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim(']') {
		return nil, fmt.Errorf("parse shadow store: journal array is incomplete")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("parse shadow store: trailing JSON value")
		}
		return nil, fmt.Errorf("parse shadow store: %w", err)
	}
	return validateRecordedStatus(entries)
}

// rejectDuplicateJournalJSONKeys prevents encoding/json's usual last-value
// behavior from turning ambiguous journal objects into apparently valid rows.
func rejectDuplicateJournalJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var consume func(int) error
	consume = func(depth int) error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := make(map[string]struct{})
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return fmt.Errorf("invalid JSON object key")
				}
				if _, allowed := recordedStatusJournalFields[key]; depth == 1 && !allowed {
					// Ignore extensions, but never let case aliases shadow known fields.
					for field := range recordedStatusJournalFields {
						if strings.EqualFold(key, field) {
							return fmt.Errorf("noncanonical shadow journal field")
						}
					}
				}
				if _, exists := seen[key]; exists {
					return fmt.Errorf("duplicate JSON object key")
				}
				seen[key] = struct{}{}
				if err := consume(depth + 1); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim('}') {
				return fmt.Errorf("invalid JSON object")
			}
		case '[':
			for decoder.More() {
				if err := consume(depth + 1); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim(']') {
				return fmt.Errorf("invalid JSON array")
			}
		default:
			return fmt.Errorf("invalid JSON delimiter")
		}
		return nil
	}
	if err := consume(0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON value")
		}
		return err
	}
	return nil
}

// ReplayRecordedStatus applies the same JSON decoder and identity checks as
// LoadRecordedStatus to already-supplied bytes, without filesystem operations.
func ReplayRecordedStatus(data []byte) ([]RecordedStatusEntry, error) {
	entries, err := decodeJournalJSON[RecordedStatusEntry](data, "shadow store")
	if err != nil {
		return nil, err
	}
	if len(entries) > RecordedReplayMaxEntries {
		return nil, ErrRecordedReplayLimit
	}
	return validateRecordedStatus(entries)
}

func validateRecordedStatus(entries []RecordedStatusEntry) ([]RecordedStatusEntry, error) {
	for i := range entries {
		e := &entries[i]
		if !isCanonicalIdentity(e.ID) || (e.Status != "OPEN" && e.Status != "CLOSED") {
			return nil, fmt.Errorf("untrusted shadow record identity or status")
		}
		if e.Status == "OPEN" && (!isCanonicalIdentity(e.PlanName) || !isCanonicalIdentity(e.Symbol)) {
			return nil, fmt.Errorf("untrusted open shadow record identity")
		}
		for _, prior := range entries[:i] {
			if sameIdentity(prior.ID, e.ID) || (prior.Status == "OPEN" && e.Status == "OPEN" && sameIdentity(prior.PlanName, e.PlanName) && sameIdentity(prior.Symbol, e.Symbol)) {
				return nil, fmt.Errorf("ambiguous shadow record identity")
			}
		}
		// Keep the embedded legacy field populated for callers while preserving
		// field presence separately. A placeholder or incomplete simulated fill
		// cannot establish even a zero slippage observation.
		if e.RecordedSlippageUSD != nil {
			e.SlippageUSD = *e.RecordedSlippageUSD
			if !finiteNonnegative(*e.RecordedSlippageUSD) || !hasRecordedSimulatedFill(*e) {
				e.RecordedSlippageUSD = nil
			}
		}
		if e.RecordedPnLUSD != nil {
			e.PnLUSD = *e.RecordedPnLUSD
		}
		if e.RecordedPnLUSD != nil && e.RecordedPnLUSD.IsZero() && (e.Status == "OPEN" || e.ExitPrice.Sign() <= 0) {
			e.RecordedPnLUSD = nil
		}
	}
	return entries, nil
}

func finiteNonnegative(value money.Decimal) bool {
	return value.Valid() && value.Sign() >= 0
}

func hasRecordedSimulatedFill(e RecordedStatusEntry) bool {
	for _, value := range []money.Decimal{e.Quantity, e.EntryPrice, e.MarketPrice, e.FillPrice} {
		if !finiteNonnegative(value) || value.IsZero() {
			return false
		}
	}
	if e.EntryTime.IsZero() {
		return false
	}
	if e.Status == "CLOSED" && (!finiteNonnegative(e.ExitPrice) || e.ExitPrice.Sign() == 0 || e.ExitTime.IsZero() || e.ExitTime.Before(e.EntryTime)) {
		return false
	}
	return true
}
