//go:build legacy_parked

package aismoke

import (
	"errors"
	"testing"
)

func TestParseIncompleteKnownUsageRemainsEvidenceWithoutDecision(t *testing.T) {
	body := []byte(`{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":125,"output_tokens":25}}`)
	evidence, err := ParseResponsesResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if evidence.Status != "incomplete" || evidence.IncompleteReason != "max_output_tokens" ||
		!evidence.IncompleteDetailsPresent || !evidence.UsageKnown || evidence.ReportedCostMicroUSD != 150 {
		t.Fatalf("incomplete response evidence=%+v", evidence)
	}
}

func TestParseUsageRejectsMissingQuotedAndOverflowCounts(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "missing output", body: `{"status":"completed","usage":{"input_tokens":1}}`},
		{name: "quoted input", body: `{"status":"completed","usage":{"input_tokens":"1","output_tokens":0}}`},
		{name: "fractional output", body: `{"status":"completed","usage":{"input_tokens":1,"output_tokens":0.5}}`},
		{name: "exponent output", body: `{"status":"completed","usage":{"input_tokens":1,"output_tokens":1e0}}`},
		{name: "token sum overflow", body: `{"status":"completed","usage":{"input_tokens":9223372036854775807,"output_tokens":1}}`},
		{name: "conflicting total tokens", body: `{"status":"completed","usage":{"input_tokens":1,"output_tokens":0,"total_tokens":2000001}}`},
		{name: "top-level error", body: `{"status":"completed","error":{"message":"rejected"},"usage":{"input_tokens":1,"output_tokens":0}}`},
		{name: "unknown incomplete detail", body: `{"status":"completed","incomplete_details":{"reason":"other","unexpected":true},"usage":{"input_tokens":1,"output_tokens":0}}`},
		{name: "duplicate input count", body: `{"status":"completed","usage":{"input_tokens":2000001,"input_tokens":1,"output_tokens":0}}`},
		{name: "case-folded input count", body: `{"status":"completed","usage":{"input_tokens":2000001,"INPUT_TOKENS":1,"output_tokens":0}}`},
		{name: "case-folded output count", body: `{"status":"completed","usage":{"input_tokens":1,"output_tokens":2000001,"OUTPUT_TOKENS":0}}`},
		{name: "duplicate status", body: `{"status":"incomplete","status":"completed","usage":{"input_tokens":1,"output_tokens":0}}`},
		{name: "case-folded status", body: `{"STATUS":"completed","usage":{"input_tokens":1,"output_tokens":0}}`},
		{name: "duplicate usage", body: `{"status":"completed","usage":{"input_tokens":2000001,"output_tokens":0},"usage":{"input_tokens":1,"output_tokens":0}}`},
		{name: "case-folded usage", body: `{"status":"completed","usage":{"input_tokens":2000001,"output_tokens":0},"USAGE":{"input_tokens":1,"output_tokens":0}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseResponsesResponse([]byte(test.body)); !errors.Is(err, ErrUsageEvidenceUnavailable) {
				t.Fatalf("parse error=%v, want unavailable usage", err)
			}
		})
	}
}

func TestParseIncompleteWithoutUsageIsUnresolved(t *testing.T) {
	evidence, err := ParseResponsesResponse([]byte(`{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if evidence.Status != "incomplete" || !evidence.IncompleteDetailsPresent || evidence.UsageKnown {
		t.Fatalf("incomplete missing-usage evidence=%+v", evidence)
	}
}

func TestParseCompletedWithNullIncompleteDetailsHasNoIncompleteObject(t *testing.T) {
	evidence, err := ParseResponsesResponse([]byte(`{"status":"completed","incomplete_details":null,"usage":{"input_tokens":1,"output_tokens":0}}`))
	if err != nil {
		t.Fatal(err)
	}
	if evidence.Status != "completed" || evidence.IncompleteDetailsPresent || !evidence.UsageKnown || evidence.ReportedCostMicroUSD != 1 {
		t.Fatalf("completed null-details evidence=%+v", evidence)
	}
}
