//go:build legacy_parked

package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

// The synthetic fixture is a fresh recreation and makes no claim of equivalence
// to any historical grader packet.
const decisionInputTimestampRecreationSchema = "gelt.ai-decision-input-timestamp-recreation.v1"

type decisionInputTimestampRecreation struct {
	Schema     string     `json:"schema"`
	DecisionAt *time.Time `json:"decision_at"`
	Snapshot   Snapshot   `json:"snapshot"`
}

func decodeDecisionInputTimestampRecreation(raw []byte) (decisionInputTimestampRecreation, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var fixture decisionInputTimestampRecreation
	if err := decoder.Decode(&fixture); err != nil {
		return decisionInputTimestampRecreation{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return decisionInputTimestampRecreation{}, errors.New("fixture contains trailing JSON")
		}
		return decisionInputTimestampRecreation{}, err
	}
	return fixture, nil
}

func TestDecisionInputTimestampRecreationFailsClosedWithoutCorrectClock(t *testing.T) {
	raw, err := os.ReadFile("testdata/decision-input-timestamp-recreated.v1.json.fixture")
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := decodeDecisionInputTimestampRecreation(raw)
	if err != nil {
		t.Fatalf("decode fixed timestamp recreation: %v", err)
	}
	if fixture.Schema != decisionInputTimestampRecreationSchema || fixture.DecisionAt == nil {
		t.Fatal("timestamp recreation must include its versioned fixed decision clock")
	}

	correctedAt := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)
	if !fixture.DecisionAt.Equal(correctedAt) {
		t.Fatalf("decision_at = %s, want fixed UTC timestamp %s", fixture.DecisionAt, correctedAt)
	}
	if got := CheckInputEligibility(fixture.Snapshot, *fixture.DecisionAt); !got.Eligible {
		t.Fatalf("corrected fixed timestamp should pass at the exact age boundary: %v", got.ReasonCodes)
	}

	wrong := *fixture.DecisionAt
	wrong = wrong.Add(time.Second)
	wrongEligibility := CheckInputEligibility(fixture.Snapshot, wrong)
	if wrongEligibility.Eligible {
		t.Fatal("one-second-late decision timestamp must fail closed when required evidence is stale")
	}
	requiredEvidenceStale := false
	for _, reason := range wrongEligibility.ReasonCodes {
		if reason == "required_evidence_stale_or_future" {
			requiredEvidenceStale = true
			break
		}
	}
	if !requiredEvidenceStale {
		t.Fatalf("one-second-late decision timestamp should specifically reject stale required evidence: %v", wrongEligibility.ReasonCodes)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("read recreation fields: %v", err)
	}
	delete(fields, "decision_at")
	missingRaw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("encode missing-clock case: %v", err)
	}
	missing, err := decodeDecisionInputTimestampRecreation(missingRaw)
	if err != nil {
		t.Fatalf("decode missing-clock case: %v", err)
	}
	if missing.DecisionAt != nil {
		t.Fatal("missing decision_at unexpectedly acquired a timestamp")
	}
	missingEligibility := CheckInputEligibility(missing.Snapshot, time.Time{})
	if missingEligibility.Eligible {
		t.Fatal("missing decision timestamp must fail closed")
	}
	invalidTimestampRejected := false
	for _, reason := range missingEligibility.ReasonCodes {
		if reason == "invalid_input" {
			invalidTimestampRejected = true
			break
		}
	}
	if !invalidTimestampRejected {
		t.Fatalf("missing decision timestamp should be rejected as invalid input: %v", missingEligibility.ReasonCodes)
	}
}
