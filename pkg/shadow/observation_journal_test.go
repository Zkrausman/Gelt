package shadow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testShadowObservation(report string) ShadowObservation {
	value := struct {
		Analysis struct {
			DataBasis      string                 `json:"data_basis"`
			Model          string                 `json:"model"`
			AsOf           time.Time              `json:"as_of"`
			Spot           float64                `json:"spot"`
			Rate           float64                `json:"risk_free_rate"`
			DividendYield  float64                `json:"dividend_yield"`
			MaxQuoteAge    string                 `json:"max_quote_age"`
			ExpirationRule string                 `json:"expiration_time_convention"`
			Options        []observationM29Option `json:"options"`
		} `json:"analysis"`
		Input struct {
			Source        string         `json:"source"`
			Snapshots     map[string]any `json:"snapshots"`
			NextPageToken any            `json:"next_page_token"`
		} `json:"input"`
	}{}
	at := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	value.Analysis.DataBasis = "caller_supplied_unverified"
	value.Analysis.Model = "European Black-Scholes; descriptive only"
	value.Analysis.AsOf = at
	value.Analysis.Spot = 100
	value.Analysis.Rate = .03
	value.Analysis.MaxQuoteAge = "15m0s"
	value.Analysis.ExpirationRule = "16:00 America/New_York on OCC expiration date"
	value.Analysis.Options = []observationM29Option{}
	value.Input.Source = report
	value.Input.Snapshots = map[string]any{}
	rawBytes, _ := json.Marshal(value)
	raw := json.RawMessage(rawBytes)
	compact := canonicalJSON(raw)
	digest := sha256.Sum256(compact)
	hash := hex.EncodeToString(digest[:])
	return ShadowObservation{
		SchemaVersion: ShadowObservationSchemaVersion,
		ID:            ShadowObservationID(hash, at, "within_limits", "clear"),
		ObservedAt:    at, SourceKind: "m29_options_chain", SourceSHA256: hash,
		SourceReport: raw, RiskStatus: "within_limits", CircuitBreakerStatus: "clear",
		DataBasis: "caller_supplied_unverified",
	}
}

func TestAppendShadowObservationRejectsUnrecognizedReportAndOwnsInputBytes(t *testing.T) {
	tradePath := filepath.Join(t.TempDir(), "shadow_journal.json")
	store := NewStore(tradePath, "")
	invalid := testShadowObservation("invalid")
	invalid.SourceReport = json.RawMessage(`{"report":1}`)
	digest := sha256.Sum256(canonicalJSON(invalid.SourceReport))
	invalid.SourceSHA256 = hex.EncodeToString(digest[:])
	invalid.ID = ShadowObservationID(invalid.SourceSHA256, invalid.ObservedAt, invalid.RiskStatus, invalid.CircuitBreakerStatus)
	if _, err := store.AppendShadowObservation(invalid); !errors.Is(err, ErrShadowObservationJournal) {
		t.Fatalf("accepted arbitrary JSON as an M29 report: %v", err)
	}

	observation := testShadowObservation("owned-by-store")
	original := append([]byte(nil), observation.SourceReport...)
	if created, err := store.AppendShadowObservation(observation); err != nil || !created {
		t.Fatalf("created=%t err=%v", created, err)
	}
	for i := range observation.SourceReport {
		observation.SourceReport[i] = ' '
	}
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || string(canonicalJSON(entries[0].SourceReport)) != string(canonicalJSON(original)) {
		t.Fatalf("caller mutation altered persisted source: count=%d err=%v", len(entries), err)
	}
}

func TestShadowObservationJournalAppendRoundTripAndIdempotency(t *testing.T) {
	tradePath := filepath.Join(t.TempDir(), "shadow_journal.json")
	store := NewStore(tradePath, "")
	observation := testShadowObservation(`{"data_basis":"caller_supplied_unverified","summary":1}`)
	created, err := store.AppendShadowObservation(observation)
	if err != nil || !created {
		t.Fatalf("created=%t err=%v", created, err)
	}
	entries, err := store.LoadShadowObservations()
	if err != nil || len(entries) != 1 || !sameShadowObservation(entries[0], observation) {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	created, err = store.AppendShadowObservation(observation)
	if err != nil || created {
		t.Fatalf("identical replay created=%t err=%v", created, err)
	}
	if entries, err = store.LoadShadowObservations(); err != nil || len(entries) != 1 {
		t.Fatalf("replay duplicated observation: count=%d err=%v", len(entries), err)
	}
	path := ShadowObservationJournalPath(tradePath)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private observation journal mode not retained: info=%v err=%v", info, err)
	}
}

func TestShadowObservationJournalConcurrentIdenticalAppendIsIdempotent(t *testing.T) {
	tradePath := filepath.Join(t.TempDir(), "shadow_journal.json")
	observation := testShadowObservation(`{"kind":"m29_options_chain"}`)
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	createdCount, errorsCount := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, err := NewStore(tradePath, "").AppendShadowObservation(observation)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errorsCount++
			} else if created {
				createdCount++
			}
		}()
	}
	wg.Wait()
	entries, err := NewStore(tradePath, "").LoadShadowObservations()
	if errorsCount != 0 || createdCount != 1 || err != nil || len(entries) != 1 {
		t.Fatalf("created=%d errors=%d entries=%d err=%v", createdCount, errorsCount, len(entries), err)
	}
}

func TestShadowObservationJournalRejectsConflictsAndPreservesCorruption(t *testing.T) {
	tradePath := filepath.Join(t.TempDir(), "shadow_journal.json")
	store := NewStore(tradePath, "")
	observation := testShadowObservation(`{"report":1}`)
	if created, err := store.AppendShadowObservation(observation); err != nil || !created {
		t.Fatalf("created=%t err=%v", created, err)
	}
	changed := observation
	changed.RiskStatus = "limit_exceeded"
	if _, err := store.AppendShadowObservation(changed); !errors.Is(err, ErrShadowObservationJournal) {
		t.Fatalf("mutated identity accepted: err=%v", err)
	}
	path := ShadowObservationJournalPath(tradePath)
	corrupt := []byte(`[{`)
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendShadowObservation(testShadowObservation(`{"report":2}`)); err == nil {
		t.Fatal("append silently replaced corrupt observation history")
	}
	// #nosec G304 -- path is derived from t.TempDir, not user input.
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(corrupt) {
		t.Fatalf("corrupt history changed: %v", err)
	}
}

func TestDecodeShadowObservationJournalRejectsAmbiguityAndTampering(t *testing.T) {
	good := testShadowObservation(`{"report":1}`)
	body, err := json.Marshal([]ShadowObservation{good})
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := DecodeShadowObservationJournal(body); err != nil || len(entries) != 1 {
		t.Fatalf("valid journal rejected: %v", err)
	}
	for _, raw := range []string{
		`[{"schema_version":1,"schema_version":1}]`,
		`[{}] {}`,
		`{"rows":[]}`,
		`[{"unknown":1}]`,
	} {
		if _, err := DecodeShadowObservationJournal([]byte(raw)); !errors.Is(err, ErrShadowObservationJournal) {
			t.Fatalf("accepted malformed journal %s: %v", raw, err)
		}
	}
	good.SourceReport = json.RawMessage(`{"report":2}`)
	tampered, err := json.Marshal([]ShadowObservation{good})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeShadowObservationJournal(tampered); !errors.Is(err, ErrShadowObservationJournal) {
		t.Fatal("accepted a report whose content no longer matches its digest")
	}
}

func TestSummarizeShadowObservationsCountsSuppliedStatesOnly(t *testing.T) {
	entries := []ShadowObservation{
		{RiskStatus: "within_limits", CircuitBreakerStatus: "clear"},
		{RiskStatus: "limit_exceeded", CircuitBreakerStatus: "halted"},
		{RiskStatus: "unavailable", CircuitBreakerStatus: "unavailable"},
	}
	got := SummarizeShadowObservations(entries)
	want := ShadowObservationSummary{Count: 3, RiskWithinLimitsCount: 1, RiskLimitExceededCount: 1, RiskUnavailableCount: 1, CircuitBreakerClearCount: 1, CircuitBreakerHaltedCount: 1, CircuitBreakerUnavailableCount: 1}
	if got != want {
		t.Fatalf("summary=%+v want=%+v", got, want)
	}
}
