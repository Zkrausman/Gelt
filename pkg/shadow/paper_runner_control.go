package shadow

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
)

const (
	PaperRunnerControlSchemaVersion = 1
	PaperRunnerControlMaxBytes      = 16 << 10
)

var (
	ErrPaperRunnerControl         = errors.New("invalid paper runner control state")
	ErrPaperRunnerControlMissing  = errors.New("paper runner control state is not initialized")
	ErrPaperRunnerControlConflict = errors.New("paper runner control state changed concurrently")
	paperRunnerClientID           = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
	paperRunnerAccountID          = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// ExactPaperRunnerControl is durable safety state for explicit paper runs.
// It contains no credentials or account balances.
type ExactPaperRunnerControl = runnerControl[money.Decimal]

// PaperRunnerControlState preserves the isolated crypto replay API. Options
// execution only uses ExactPaperRunnerControl.
type PaperRunnerControlState = runnerControl[float64]
type runnerControl[T any] struct {
	SchemaVersion      int       `json:"schema_version"`
	Initialized        bool      `json:"initialized"`
	AccountID          string    `json:"account_id,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
	SessionDate        string    `json:"session_date,omitempty"`
	DayStartEquityUSD  T         `json:"day_start_equity_usd,omitzero"`
	HighWaterEquityUSD T         `json:"high_water_equity_usd,omitzero"`
	BreakerTripped     bool      `json:"breaker_tripped"`
	// nil means the state predates independent operator-latch tracking.
	OperatorKillSwitchLatched *bool  `json:"operator_kill_switch_latched,omitempty"`
	LockoutLatched            bool   `json:"lockout_latched"`
	LockoutReason             string `json:"lockout_reason,omitempty"`
	ReconciliationPending     bool   `json:"reconciliation_pending"`
	PendingClientOrderID      string `json:"pending_client_order_id,omitempty"`
}

func paperRunnerControlPath(tradeJournalPath string) string {
	return tradeJournalPath + ".paper-runner-control.json"
}

func paperRunnerLockPath(tradeJournalPath string) string {
	return tradeJournalPath + ".paper-runner.lock"
}

// PaperOrderJournalPath returns the runner-owned per-order receipt location.
// The caller must create and verify the private directory before use.
func (s *Store) PaperOrderJournalPath(clientOrderID string) (string, error) {
	if s == nil || !filepath.IsAbs(s.filePath) || !paperRunnerClientID.MatchString(clientOrderID) {
		return "", ErrPaperRunnerControl
	}
	return filepath.Join(filepath.Dir(s.filePath), "paper_orders", clientOrderID+".json"), nil
}

// LoadExactPaperRunnerControl reads the bounded, strict, durable paper safety state.
func (s *Store) LoadExactPaperRunnerControl() (ExactPaperRunnerControl, error) {
	return s.loadPaperRunnerControl(false)
}

// LoadCryptoReplayControl accepts only the exact control encoding produced by
// SaveExactPaperRunnerControl for disposable replays. In particular JSON null and
// case aliases must never turn unknown flags into a clear boolean. Keep the
// existing options reader's compatibility rules independent.
func (s *Store) LoadCryptoReplayControl() (PaperRunnerControlState, error) {
	return s.legacyControl(true)
}

func (s *Store) LoadPaperRunnerControl() (PaperRunnerControlState, error) {
	return s.legacyControl(false)
}

func (s *Store) legacyControl(canonical bool) (PaperRunnerControlState, error) {
	exact, err := s.loadPaperRunnerControl(canonical)
	if err != nil {
		return PaperRunnerControlState{}, err
	}
	raw, err := json.Marshal(exact)
	var legacy PaperRunnerControlState
	if err != nil || json.Unmarshal(raw, &legacy) != nil || money.Ratio(legacy.DayStartEquityUSD) != exact.DayStartEquityUSD || money.Ratio(legacy.HighWaterEquityUSD) != exact.HighWaterEquityUSD {
		return PaperRunnerControlState{}, ErrPaperRunnerControl
	}
	return legacy, nil
}

func (s *Store) SavePaperRunnerControl(legacy PaperRunnerControlState) error {
	raw, err := json.Marshal(legacy)
	if err != nil {
		return ErrPaperRunnerControl
	}
	exact, err := decodePaperRunnerControl(raw)
	if err != nil {
		return err
	}
	return s.SaveExactPaperRunnerControl(exact)
}

func (s *Store) loadPaperRunnerControl(canonical bool) (ExactPaperRunnerControl, error) {
	var zero ExactPaperRunnerControl
	if s == nil || s.filePath == "" {
		return zero, ErrPaperRunnerControl
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := readPaperRunnerControl(paperRunnerControlPath(s.filePath))
	if os.IsNotExist(err) {
		return zero, ErrPaperRunnerControlMissing
	}
	if err != nil {
		return zero, err
	}
	state, err := decodePaperRunnerControl(data)
	if err != nil || !canonical {
		return state, err
	}
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err != nil || !bytes.Equal(data, encoded) {
		return zero, ErrPaperRunnerControl
	}
	return state, nil
}

// SaveExactPaperRunnerControl atomically replaces valid state. Corrupt history is
// never repaired or overwritten by an ordinary runner operation.
func (s *Store) SaveExactPaperRunnerControl(state ExactPaperRunnerControl) error {
	if s == nil || s.filePath == "" || !validPaperRunnerControl(state) {
		return ErrPaperRunnerControl
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil || len(data) > PaperRunnerControlMaxBytes {
		return ErrPaperRunnerControl
	}
	path := paperRunnerControlPath(s.filePath)
	return s.withMutation(path, func() error {
		if existing, err := readPaperRunnerControl(path); err == nil {
			if _, decodeErr := decodePaperRunnerControl(existing); decodeErr != nil {
				return decodeErr
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		return s.replace(path, data)
	})
}

// WithPaperRunnerLock serializes paper-run preflight, submit, cancellation, and
// control-state transitions across Store instances and OS processes.
func (s *Store) WithPaperRunnerLock(fn func() error) (err error) {
	if s == nil || s.filePath == "" || fn == nil {
		return ErrPaperRunnerControl
	}
	path := paperRunnerLockPath(s.filePath)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return ErrPaperRunnerControl
	}
	unlock, err := lockJournal(path)
	if err != nil {
		return err
	}
	defer func() {
		if unlockErr := unlock(); err == nil && unlockErr != nil {
			err = unlockErr
		}
	}()
	return fn()
}

func readPaperRunnerControl(path string) ([]byte, error) {
	file, err := openRecordedStatusJournal(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > PaperRunnerControlMaxBytes {
		_ = file.Close()
		return nil, ErrPaperRunnerControl
	}
	data, err := io.ReadAll(io.LimitReader(file, PaperRunnerControlMaxBytes+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || len(data) == 0 || len(data) > PaperRunnerControlMaxBytes {
		return nil, ErrPaperRunnerControl
	}
	return data, nil
}

func decodePaperRunnerControl(data []byte) (ExactPaperRunnerControl, error) {
	var state ExactPaperRunnerControl
	if len(data) == 0 || len(data) > PaperRunnerControlMaxBytes || !validUniqueJSONKeys(data) {
		return state, ErrPaperRunnerControl
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return state, ErrPaperRunnerControl
	}
	for _, name := range []string{"schema_version", "initialized", "updated_at"} {
		if _, ok := fields[name]; !ok {
			return state, ErrPaperRunnerControl
		}
	}
	// JSON null leaves a bool unchanged, and the struct decoder accepts
	// case-insensitive aliases. Reject both before decoding into zero values.
	// validUniqueJSONKeys already excludes repeated decoded keys.
	for _, flag := range []string{"breaker_tripped", "lockout_latched", "reconciliation_pending"} {
		raw := string(fields[flag])
		if raw != "false" && raw != "true" {
			return state, ErrPaperRunnerControl
		}
		for name := range fields {
			if name != flag && strings.EqualFold(name, flag) {
				return state, ErrPaperRunnerControl
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&state) != nil || decoder.Decode(new(any)) != io.EOF || !validPaperRunnerControl(state) {
		return ExactPaperRunnerControl{}, ErrPaperRunnerControl
	}
	return state, nil
}

func validPaperRunnerControl(state ExactPaperRunnerControl) bool {
	if state.SchemaVersion != PaperRunnerControlSchemaVersion || state.UpdatedAt.IsZero() || state.UpdatedAt.Location() != time.UTC {
		return false
	}
	if state.Initialized && state.AccountID == "" {
		return false
	}
	if !state.Initialized && state.AccountID != "" {
		return false
	}
	if state.Initialized {
		parsedDate, dateErr := time.Parse("2006-01-02", state.SessionDate)
		if !paperRunnerAccountID.MatchString(state.AccountID) || dateErr != nil || parsedDate.Format("2006-01-02") != state.SessionDate ||
			!state.DayStartEquityUSD.Valid() || state.DayStartEquityUSD.Sign() <= 0 ||
			!state.HighWaterEquityUSD.Valid() || state.HighWaterEquityUSD.Cmp(state.DayStartEquityUSD) < 0 ||
			strings.TrimSpace(state.AccountID) != state.AccountID {
			return false
		}
	} else if state.SessionDate != "" || state.DayStartEquityUSD.Sign() != 0 || state.HighWaterEquityUSD.Sign() != 0 {
		return false
	}
	if state.ReconciliationPending != (state.PendingClientOrderID != "") {
		return false
	}
	if state.ReconciliationPending && !state.Initialized {
		return false
	}
	if state.BreakerTripped && (!state.LockoutLatched || state.LockoutReason != "breaker_tripped") {
		return false
	}
	if state.PendingClientOrderID != "" && !paperRunnerClientID.MatchString(state.PendingClientOrderID) {
		return false
	}
	if state.LockoutLatched != (state.LockoutReason != "") {
		return false
	}
	if state.OperatorKillSwitchLatched != nil {
		if *state.OperatorKillSwitchLatched && (!state.LockoutLatched ||
			(!state.BreakerTripped && state.LockoutReason != "operator_kill_switch")) {
			return false
		}
		if !*state.OperatorKillSwitchLatched && !state.BreakerTripped && state.LockoutReason == "operator_kill_switch" {
			return false
		}
	}
	switch state.LockoutReason {
	case "", "operator_kill_switch", "breaker_tripped", "reconciliation_unhealthy", "risk_state_lockout":
		return true
	default:
		return false
	}
}
