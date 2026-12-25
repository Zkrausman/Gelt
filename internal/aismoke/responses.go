//go:build legacy_parked

package aismoke

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

const maxSyntheticResponseBytes = 64 * 1024

var ErrUsageEvidenceUnavailable = errors.New("synthetic response usage is unavailable")

// Synthetic responses use one micro-USD per token. This rate exists only to
// exercise integer accounting in offline fixtures and is not a provider price.
const syntheticMicroUSDPerToken int64 = 1

type ResponseEvidence struct {
	Status                   string
	IncompleteReason         string
	IncompleteDetailsPresent bool
	UsageKnown               bool
	ReportedCostMicroUSD     int64
}

func ParseResponsesResponse(body []byte) (ResponseEvidence, error) {
	if len(body) == 0 || len(body) > maxSyntheticResponseBytes {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	if err := rejectAmbiguousResponseKeys(body); err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	var envelope struct {
		Status            string          `json:"status"`
		IncompleteDetails json.RawMessage `json:"incomplete_details"`
		Usage             json.RawMessage `json:"usage"`
	}
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	incompletePresent, incompleteReason, err := parseIncompleteDetails(envelope.IncompleteDetails)
	if err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	evidence := ResponseEvidence{
		Status:                   envelope.Status,
		IncompleteReason:         incompleteReason,
		IncompleteDetailsPresent: incompletePresent,
	}
	if len(envelope.Usage) == 0 || bytes.Equal(bytes.TrimSpace(envelope.Usage), []byte("null")) {
		return evidence, nil
	}
	usageDecoder := json.NewDecoder(bytes.NewReader(envelope.Usage))
	usageDecoder.DisallowUnknownFields()
	var usage struct {
		InputTokens  json.RawMessage `json:"input_tokens"`
		OutputTokens json.RawMessage `json:"output_tokens"`
	}
	if err := usageDecoder.Decode(&usage); err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	input, err := parseTokenInteger(usage.InputTokens)
	if err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	output, err := parseTokenInteger(usage.OutputTokens)
	if err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	if input > math.MaxInt64/syntheticMicroUSDPerToken || output > math.MaxInt64/syntheticMicroUSDPerToken {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	inputCost := input * syntheticMicroUSDPerToken
	outputCost := output * syntheticMicroUSDPerToken
	if inputCost > math.MaxInt64-outputCost {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	evidence.UsageKnown = true
	evidence.ReportedCostMicroUSD = inputCost + outputCost
	return evidence, nil
}

func parseIncompleteDetails(raw json.RawMessage) (bool, string, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return false, "", nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var details struct {
		Reason string `json:"reason"`
	}
	if err := decoder.Decode(&details); err != nil {
		return false, "", err
	}
	return true, details.Reason, nil
}

func rejectAmbiguousResponseKeys(body []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := scanJSONValue(decoder, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return ErrUsageEvidenceUnavailable
	}
	return nil
}

func scanJSONValue(decoder *json.Decoder, depth int) error {
	if depth > 64 {
		return ErrUsageEvidenceUnavailable
	}
	token, err := decoder.Token()
	if err != nil {
		return ErrUsageEvidenceUnavailable
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delimiter {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return ErrUsageEvidenceUnavailable
			}
			key, ok := keyToken.(string)
			if !ok {
				return ErrUsageEvidenceUnavailable
			}
			folded := strings.ToLower(key)
			if canonical, known := canonicalResponseKey(key); known && key != canonical {
				return ErrUsageEvidenceUnavailable
			}
			if _, duplicate := seen[folded]; duplicate {
				return ErrUsageEvidenceUnavailable
			}
			seen[folded] = struct{}{}
			if err := scanJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim('}') {
			return ErrUsageEvidenceUnavailable
		}
	case '[':
		for decoder.More() {
			if err := scanJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim(']') {
			return ErrUsageEvidenceUnavailable
		}
	default:
		return ErrUsageEvidenceUnavailable
	}
	return nil
}

func canonicalResponseKey(key string) (string, bool) {
	for _, canonical := range []string{"status", "incomplete_details", "reason", "usage", "input_tokens", "output_tokens"} {
		if strings.EqualFold(key, canonical) {
			return canonical, true
		}
	}
	return "", false
}

func parseTokenInteger(raw json.RawMessage) (int64, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return 0, ErrUsageEvidenceUnavailable
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, ErrUsageEvidenceUnavailable
		}
	}
	return strconv.ParseInt(value, 10, 64)
}
