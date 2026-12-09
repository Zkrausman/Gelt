package shadow

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ShadowObservationSchemaVersion = 1
	ShadowObservationMaxBytes      = 64 << 20
	ShadowObservationMaxReportSize = 16 << 20
	ShadowObservationMaxEntries    = 4096
)

var (
	ErrShadowObservationJournal  = errors.New("invalid shadow observation journal")
	ErrShadowObservationConflict = errors.New("shadow observation identity conflict")
)

// ShadowObservationID derives a stable ID from the source digest, observation
// time and explicitly supplied statuses.
func ShadowObservationID(sourceHash string, at time.Time, riskStatus, breakerStatus string) string {
	canonical := strings.Join([]string{
		"gelt-shadow-observation-v1", sourceHash, at.UTC().Format(time.RFC3339Nano), riskStatus, breakerStatus,
	}, "\x00")
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

// ShadowObservationRunID derives a stable retry identity from the source and
// canonical evaluation inputs. ObservedAt remains event metadata and does not
// change the identity when an identical evaluation is retried later.
func ShadowObservationRunID(sourceHash, idempotencyKey, riskStatus, breakerStatus string) string {
	canonical := strings.Join([]string{
		"gelt-shadow-observation-run-v1", sourceHash, idempotencyKey, riskStatus, breakerStatus,
	}, "\x00")
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

// ShadowObservation is an immutable caller-supplied analytical snapshot. The
// report and status values are provenance-bearing descriptions, not trade or
// account records.
type ShadowObservation struct {
	SchemaVersion        int             `json:"schema_version"`
	ID                   string          `json:"id"`
	ObservedAt           time.Time       `json:"observed_at"`
	SourceKind           string          `json:"source_kind"`
	SourceSHA256         string          `json:"source_sha256"`
	IdempotencyKey       string          `json:"idempotency_key,omitempty"`
	SourceReport         json.RawMessage `json:"source_report"`
	RiskStatus           string          `json:"risk_status"`
	CircuitBreakerStatus string          `json:"circuit_breaker_status"`
	DataBasis            string          `json:"data_basis"`
}

// ShadowObservationJournalPath derives the observation sidecar path associated
// with the supplied shadow trade journal path.
func ShadowObservationJournalPath(tradeJournalPath string) string {
	return strings.TrimSuffix(tradeJournalPath, ".json") + ".observations.json"
}

// LoadShadowObservations reads the bounded observation sidecar without writes.
// A missing sidecar means there are no observations; other failures are
// returned without creating or repairing the journal.
func (s *Store) LoadShadowObservations() ([]ShadowObservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	path := ShadowObservationJournalPath(s.filePath)
	data, err := readBoundedShadowObservationFile(path)
	if os.IsNotExist(err) {
		return []ShadowObservation{}, nil
	}
	if err != nil {
		return nil, err
	}
	return DecodeShadowObservationJournal(data)
}

// AppendShadowObservation appends an immutable observation using the same
// durable replacement and cross-process lock primitives as shadow journals.
// The method validates the record envelope and provenance shape, but it does
// not recompute analytical values. Callers must validate M29/M30 calculations
// before appending; the shadow-cycle CLI does so from each report's preserved
// source input. Replaying an identical deterministic observation is idempotent.
func (s *Store) AppendShadowObservation(observation ShadowObservation) (bool, error) {
	observation.SourceReport = append(json.RawMessage(nil), observation.SourceReport...)
	if err := validateShadowObservation(observation); err != nil {
		return false, err
	}
	path := ShadowObservationJournalPath(s.filePath)
	created := false
	err := s.withMutation(path, func() error {
		entries, err := loadShadowObservationFile(path)
		if err != nil {
			return err
		}
		for _, prior := range entries {
			if prior.ID != observation.ID {
				continue
			}
			if sameShadowObservation(prior, observation) || sameShadowObservationRetry(prior, observation) {
				return nil
			}
			return ErrShadowObservationConflict
		}
		if len(entries) >= ShadowObservationMaxEntries {
			return fmt.Errorf("%w: entry limit", ErrRecordedReplayLimit)
		}
		entries = append(entries, observation)
		data, err := json.MarshalIndent(entries, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal shadow observation journal: %w", err)
		}
		if len(data) > ShadowObservationMaxBytes {
			return fmt.Errorf("%w: byte limit", ErrShadowObservationJournal)
		}
		if _, err := DecodeShadowObservationJournal(data); err != nil {
			return fmt.Errorf("validate appended shadow observation journal: %w", err)
		}
		if err := s.replace(path, data); err != nil {
			return fmt.Errorf("durably replace shadow observation journal: %w", err)
		}
		created = true
		return nil
	})
	return created, err
}

// AppendShadowObservationRoundTrip appends or finds an immutable observation
// and verifies the persisted journal contains the same canonical record.
func (s *Store) AppendShadowObservationRoundTrip(observation ShadowObservation) (bool, error) {
	created, err := s.AppendShadowObservation(observation)
	if err != nil {
		return false, err
	}
	entries, err := s.LoadShadowObservations()
	if err != nil {
		return false, err
	}
	for _, persisted := range entries {
		if persisted.ID == observation.ID {
			if sameShadowObservation(persisted, observation) || sameShadowObservationRetry(persisted, observation) {
				return created, nil
			}
			return false, ErrShadowObservationConflict
		}
	}
	return false, ErrShadowObservationJournal
}

func loadShadowObservationFile(path string) ([]ShadowObservation, error) {
	data, err := readBoundedShadowObservationFile(path)
	if os.IsNotExist(err) {
		return []ShadowObservation{}, nil
	}
	if err != nil {
		return nil, err
	}
	return DecodeShadowObservationJournal(data)
}

func readBoundedShadowObservationFile(path string) ([]byte, error) {
	file, err := openRecordedStatusJournal(path)
	if os.IsNotExist(err) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("open shadow observation journal: %w", err)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > ShadowObservationMaxBytes {
		_ = file.Close()
		return nil, fmt.Errorf("%w: byte limit or file type", ErrShadowObservationJournal)
	}
	data, err := io.ReadAll(io.LimitReader(file, ShadowObservationMaxBytes+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || len(data) > ShadowObservationMaxBytes {
		return nil, fmt.Errorf("%w: read limit", ErrShadowObservationJournal)
	}
	return data, nil
}

// DecodeShadowObservationJournal strictly validates an already-supplied
// observation journal and retains no mutable caller-owned byte slices.
func DecodeShadowObservationJournal(data []byte) ([]ShadowObservation, error) {
	invalid := func() ([]ShadowObservation, error) { return nil, ErrShadowObservationJournal }
	if len(data) == 0 || len(data) > ShadowObservationMaxBytes || !utf8.Valid(data) || !validUniqueJSONKeys(data) {
		return invalid()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('[') {
		return invalid()
	}
	entries := make([]ShadowObservation, 0, 32)
	seen := make(map[string]struct{})
	for decoder.More() {
		if len(entries) >= ShadowObservationMaxEntries {
			return invalid()
		}
		var entry ShadowObservation
		if err := decoder.Decode(&entry); err != nil || validateShadowObservation(entry) != nil {
			return invalid()
		}
		if _, duplicate := seen[entry.ID]; duplicate {
			return invalid()
		}
		seen[entry.ID] = struct{}{}
		entry.SourceReport = append(json.RawMessage(nil), entry.SourceReport...)
		entries = append(entries, entry)
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim(']') {
		return invalid()
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return invalid()
	}
	return entries, nil
}

func validateShadowObservation(entry ShadowObservation) error {
	if entry.SchemaVersion != ShadowObservationSchemaVersion || !isSHA256(entry.ID) || !isSHA256(entry.SourceSHA256) ||
		entry.ObservedAt.IsZero() || entry.ObservedAt.Location() != time.UTC || len(entry.SourceReport) == 0 || len(entry.SourceReport) > ShadowObservationMaxReportSize ||
		!json.Valid(entry.SourceReport) || !validUniqueJSONKeys(entry.SourceReport) || entry.DataBasis != "caller_supplied_unverified" {
		return ErrShadowObservationJournal
	}
	if entry.SourceKind != "m29_options_chain" && entry.SourceKind != "m30_scan_spreads" {
		return ErrShadowObservationJournal
	}
	if !validShadowObservationSourceReport(entry.SourceKind, entry.SourceReport) {
		return ErrShadowObservationJournal
	}
	if entry.RiskStatus != "within_limits" && entry.RiskStatus != "limit_exceeded" && entry.RiskStatus != "unavailable" {
		return ErrShadowObservationJournal
	}
	if entry.CircuitBreakerStatus != "clear" && entry.CircuitBreakerStatus != "halted" && entry.CircuitBreakerStatus != "unavailable" {
		return ErrShadowObservationJournal
	}
	wantID := ShadowObservationID(entry.SourceSHA256, entry.ObservedAt, entry.RiskStatus, entry.CircuitBreakerStatus)
	if entry.IdempotencyKey != "" {
		if !isSHA256(entry.IdempotencyKey) {
			return ErrShadowObservationJournal
		}
		wantID = ShadowObservationRunID(entry.SourceSHA256, entry.IdempotencyKey, entry.RiskStatus, entry.CircuitBreakerStatus)
	}
	if wantID != entry.ID {
		return ErrShadowObservationJournal
	}
	hash := sha256.Sum256(canonicalJSON(entry.SourceReport))
	if hex.EncodeToString(hash[:]) != entry.SourceSHA256 {
		return ErrShadowObservationJournal
	}
	return nil
}

func canonicalJSON(raw json.RawMessage) []byte {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return canonical
}

func isSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

func sameShadowObservation(left, right ShadowObservation) bool {
	leftReport, rightReport := canonicalJSON(left.SourceReport), canonicalJSON(right.SourceReport)
	left.SourceReport, right.SourceReport = nil, nil
	return reflect.DeepEqual(left, right) && bytes.Equal(leftReport, rightReport)
}

func sameShadowObservationRetry(left, right ShadowObservation) bool {
	if left.IdempotencyKey == "" || left.IdempotencyKey != right.IdempotencyKey {
		return false
	}
	left.ObservedAt, right.ObservedAt = time.Time{}, time.Time{}
	return sameShadowObservation(left, right)
}

func validUniqueJSONKeys(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var walk func() error
	walk = func() error {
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
					return ErrShadowObservationJournal
				}
				if _, exists := seen[key]; exists {
					return ErrShadowObservationJournal
				}
				seen[key] = struct{}{}
				if err := walk(); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim('}') {
				return ErrShadowObservationJournal
			}
		case '[':
			for decoder.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim(']') {
				return ErrShadowObservationJournal
			}
		default:
			return ErrShadowObservationJournal
		}
		return nil
	}
	if err := walk(); err != nil {
		return false
	}
	return decoder.Decode(new(any)) == io.EOF
}

type ShadowObservationSummary struct {
	Count                          int
	RiskWithinLimitsCount          int
	RiskLimitExceededCount         int
	RiskUnavailableCount           int
	CircuitBreakerClearCount       int
	CircuitBreakerHaltedCount      int
	CircuitBreakerUnavailableCount int
}

// SummarizeShadowObservations counts only supplied state labels; it computes
// no performance, trade, risk decision, or account telemetry.
func SummarizeShadowObservations(entries []ShadowObservation) ShadowObservationSummary {
	summary := ShadowObservationSummary{Count: len(entries)}
	for _, entry := range entries {
		switch entry.RiskStatus {
		case "within_limits":
			summary.RiskWithinLimitsCount++
		case "limit_exceeded":
			summary.RiskLimitExceededCount++
		case "unavailable":
			summary.RiskUnavailableCount++
		}
		switch entry.CircuitBreakerStatus {
		case "clear":
			summary.CircuitBreakerClearCount++
		case "halted":
			summary.CircuitBreakerHaltedCount++
		case "unavailable":
			summary.CircuitBreakerUnavailableCount++
		}
	}
	return summary
}
