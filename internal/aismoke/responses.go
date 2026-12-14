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
	Status               string
	IncompleteReason     string
	UsageKnown           bool
	ReportedCostMicroUSD int64
}

func ParseResponsesResponse(body []byte) (ResponseEvidence, error) {
	if len(body) == 0 || len(body) > maxSyntheticResponseBytes {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	var envelope struct {
		Status            string `json:"status"`
		IncompleteDetails struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := decoder.Decode(&envelope); err != nil {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return ResponseEvidence{}, ErrUsageEvidenceUnavailable
	}
	evidence := ResponseEvidence{Status: envelope.Status, IncompleteReason: envelope.IncompleteDetails.Reason}
	if len(envelope.Usage) == 0 || bytes.Equal(bytes.TrimSpace(envelope.Usage), []byte("null")) {
		return evidence, nil
	}
	var usage struct {
		InputTokens  json.RawMessage `json:"input_tokens"`
		OutputTokens json.RawMessage `json:"output_tokens"`
	}
	if err := json.Unmarshal(envelope.Usage, &usage); err != nil {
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
