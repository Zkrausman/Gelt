//go:build legacy_parked

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"mime"
	"net/http"
	"strings"
	"time"
)

const (
	responsesEndpoint      = "https://api.openai.com/v1/responses"
	responsesHTTPTimeout   = 30 * time.Second
	responsesContentType   = "application/json"
	responsesAuthorization = "Bearer "
)

var (
	errResponsesHTTPRejected = errors.New("responses HTTP exchange was rejected")
)

// responsesHTTPTransport is package-private and can only use an explicitly
// injected RoundTripper. It never creates a default client, follows redirects,
// retries, reads process environment, or chooses an endpoint from input.
type responsesHTTPTransport struct {
	bearerToken  string
	roundTripper http.RoundTripper
}

func newResponsesHTTPTransport(bearerToken string, roundTripper http.RoundTripper) (*responsesHTTPTransport, error) {
	if strings.TrimSpace(bearerToken) == "" || strings.ContainsAny(bearerToken, "\r\n") || roundTripper == nil {
		return nil, errResponsesHTTPRejected
	}
	return &responsesHTTPTransport{bearerToken: bearerToken, roundTripper: roundTripper}, nil
}

func (t *responsesHTTPTransport) RoundTrip(ctx context.Context, body []byte) ([]byte, time.Duration, int64, error) {
	if t == nil || t.roundTripper == nil || ctx == nil {
		return nil, 0, 0, errResponsesHTTPRejected
	}
	request, err := validateResponsesHTTPRequest(body)
	if err != nil {
		return nil, 0, 0, errResponsesHTTPRejected
	}
	requestContext, cancel := context.WithTimeout(ctx, responsesHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestContext, http.MethodPost, responsesEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, 0, errResponsesHTTPRejected
	}
	req.Header.Set("Authorization", responsesAuthorization+t.bearerToken)
	req.Header.Set("Content-Type", responsesContentType)
	req.Header.Set("Accept", responsesContentType)
	defer func() { _ = req.Body.Close() }()

	started := time.Now()
	resp, err := t.roundTripper.RoundTrip(req)
	latency := time.Since(started)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, latency, 0, errors.New("responses HTTP transport failed")
	}
	if resp == nil || resp.Body == nil {
		return nil, latency, 0, errResponsesHTTPRejected
	}
	bodyClosed := false
	defer func() {
		if !bodyClosed {
			_ = resp.Body.Close()
		}
	}()
	if resp.ContentLength > maxEvaluationFixtureBytes {
		return nil, latency, 0, errResponsesHTTPRejected
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxEvaluationFixtureBytes+1))
	closeErr := resp.Body.Close()
	bodyClosed = true
	if err != nil || len(raw) == 0 || len(raw) > maxEvaluationFixtureBytes {
		return nil, latency, 0, errResponsesHTTPRejected
	}
	if closeErr != nil {
		// Reject the exchange but preserve a complete bounded body for usage accounting.
		return raw, latency, 0, errResponsesHTTPRejected
	}
	mediaType, _, mediaTypeErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || mediaTypeErr != nil || mediaType != responsesContentType {
		// The HTTP exchange is rejected, but retain the bounded body so the mock
		// adapter can account for any independently parseable usage liability.
		return raw, latency, 0, errResponsesHTTPRejected
	}
	// Keep a bounded body on semantic rejection so the adapter can preserve any
	// independently computable usage liability without accepting its proposal.
	if validateResponseEnvelope(raw) != nil {
		return raw, latency, 0, errResponsesHTTPRejected
	}
	var envelope responseEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.ID == "" || envelope.Model != request.Model || envelope.Status != "completed" || envelope.Usage.InputTokens > maxResponsesInputTokens || envelope.Usage.OutputTokens > request.MaxOutputTokens {
		return raw, latency, 0, errResponsesHTTPRejected
	}
	return raw, latency, 0, nil
}

type responsesHTTPWireRequest struct {
	Model           string `json:"model"`
	MaxOutputTokens int64  `json:"max_output_tokens"`
	Reasoning       struct {
		Effort string `json:"effort"`
	} `json:"reasoning"`
	Input string            `json:"input"`
	Tools []json.RawMessage `json:"tools"`
	Store *bool             `json:"store"`
	Text  struct {
		Format struct {
			Type   string          `json:"type"`
			Name   string          `json:"name"`
			Strict bool            `json:"strict"`
			Schema json.RawMessage `json:"schema"`
		} `json:"format"`
	} `json:"text"`
}

func validateResponsesHTTPRequest(body []byte) (responsesHTTPWireRequest, error) {
	var request responsesHTTPWireRequest
	if len(body) == 0 || len(body) > maxEvaluationFixtureBytes || validateNoDuplicateJSONKeys(body) != nil {
		return request, errResponsesHTTPRejected
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, errResponsesHTTPRejected
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return request, errResponsesHTTPRejected
	}
	if _, err := NewSession(request.Model, request.Reasoning.Effort); err != nil || request.MaxOutputTokens <= 0 || request.MaxOutputTokens > maxResponsesOutputTokens || request.Input == "" || len(request.Input) > maxEvaluationFixtureBytes || len(request.Tools) != 0 || request.Tools == nil || request.Store == nil || *request.Store || request.Text.Format.Type != "json_schema" || request.Text.Format.Name != "gelt_advisory_proposal" || !request.Text.Format.Strict {
		return request, errResponsesHTTPRejected
	}
	var schema any
	if err := json.Unmarshal(request.Text.Format.Schema, &schema); err != nil {
		return request, errResponsesHTTPRejected
	}
	canonicalSchema, err := json.Marshal(schema)
	if err != nil {
		return request, errResponsesHTTPRejected
	}
	expectedSchema, err := json.Marshal(proposalJSONSchema)
	if err != nil || !bytes.Equal(canonicalSchema, expectedSchema) {
		return request, errResponsesHTTPRejected
	}
	var snapshot Snapshot
	inputDecoder := json.NewDecoder(strings.NewReader(request.Input))
	inputDecoder.DisallowUnknownFields()
	if err := inputDecoder.Decode(&snapshot); err != nil || inputDecoder.Decode(new(any)) != io.EOF || snapshot.Version == "" || snapshot.PinnedModel != request.Model || snapshot.PinnedEffort != request.Reasoning.Effort || snapshot.AsOf.IsZero() || validateSnapshotShape(snapshot) != nil {
		return request, errResponsesHTTPRejected
	}
	return request, nil
}

// responsesHTTPMockTransport adapts a fake HTTP exchange to the sealed mock
// Adapter interface. The returned amount is only a synthetic rate-card estimate.
type responsesHTTPMockTransport struct {
	transport       *responsesHTTPTransport
	session         Session
	snapshotVersion string
	rateCard        RateCard
}

func (t *responsesHTTPMockTransport) RoundTrip(ctx context.Context, body []byte) ([]byte, time.Duration, int64, error) {
	if t == nil || t.transport == nil || t.snapshotVersion == "" {
		return nil, 0, 0, errResponsesHTTPRejected
	}
	raw, latency, _, err := t.transport.RoundTrip(ctx, body)
	if len(raw) == 0 {
		return nil, latency, 0, err
	}
	actualEstimate, usageErr := estimateReportedResponsesUsageCost(raw, t.session, t.rateCard)
	if usageErr != nil {
		return raw, latency, 0, errors.Join(err, usageErr)
	}
	if err != nil {
		return raw, latency, actualEstimate, err
	}
	return raw, latency, actualEstimate, nil
}

func (*responsesHTTPMockTransport) mockTransport() {}

// estimateReportedResponsesUsageCost intentionally does not enforce the
// reservation token maxima: an over-bound provider report is a known liability
// that must be preserved and durably pause later admission.
func estimateReportedResponsesUsageCost(raw []byte, session Session, card RateCard) (int64, error) {
	if len(raw) == 0 || len(raw) > maxEvaluationFixtureBytes || validateNoDuplicateJSONKeys(raw) != nil {
		return 0, errResponsesUsageUnavailable
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil || root == nil {
		return 0, errResponsesUsageUnavailable
	}
	var model string
	modelRaw, ok := root["model"]
	if !ok || json.Unmarshal(modelRaw, &model) != nil || model == "" || model != session.Model() || model != card.Model {
		return 0, errResponsesUsageUnavailable
	}
	usageRaw, ok := root["usage"]
	if !ok {
		return 0, errResponsesUsageUnavailable
	}
	usageFields, err := responseJSONObject(usageRaw, "input_tokens", "output_tokens", "input_tokens_details", "output_tokens_details")
	if err != nil {
		return 0, errResponsesUsageUnavailable
	}
	inputTokens, inputErr := parseReportedResponsesTokenCount(usageFields["input_tokens"])
	outputTokens, outputErr := parseReportedResponsesTokenCount(usageFields["output_tokens"])
	// Missing, malformed, quoted, fractional, or otherwise ambiguous usage
	// makes the outcome unknown even if the other count exceeds int64.
	if errors.Is(inputErr, errResponsesUsageUnavailable) || errors.Is(outputErr, errResponsesUsageUnavailable) {
		return 0, errResponsesUsageUnavailable
	}
	if errors.Is(inputErr, errResponsesUsageTokenUnrepresentable) || errors.Is(outputErr, errResponsesUsageTokenUnrepresentable) {
		return 0, errResponsesUsageTokenUnrepresentable
	}
	if inputErr != nil || outputErr != nil {
		return 0, errResponsesUsageUnavailable
	}
	if session.Effort() != card.Effort {
		return 0, errors.New("responses usage effort does not match the versioned rate card")
	}
	if _, err := EstimateMaxCost(card); err != nil {
		return 0, err
	}
	inputCost, ok := estimateReportedTokenCost(inputTokens, card.InputMicroUSDPerMillion)
	if !ok {
		return 0, errResponsesUsageCostUncomputable
	}
	outputCost, ok := estimateReportedTokenCost(outputTokens, card.OutputMicroUSDPerMillion)
	if !ok || outputCost > maxInt64-inputCost {
		return 0, errResponsesUsageCostUncomputable
	}
	return inputCost + outputCost, nil
}

func parseReportedResponsesTokenCount(raw []byte) (int64, error) {
	trimmed := bytes.TrimSpace(raw)
	// json.Unmarshal into json.Number also accepts quoted number strings.
	if len(trimmed) == 0 || (trimmed[0] != '-' && (trimmed[0] < '0' || trimmed[0] > '9')) {
		return 0, errResponsesUsageUnavailable
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, errResponsesUsageUnavailable
	}
	text := number.String()
	if strings.ContainsAny(text, ".eE") {
		return 0, errResponsesUsageUnavailable
	}
	tokens, ok := new(big.Int).SetString(text, 10)
	if !ok || tokens.Sign() < 0 {
		return 0, errResponsesUsageUnavailable
	}
	if !tokens.IsInt64() {
		return 0, errResponsesUsageTokenUnrepresentable
	}
	return tokens.Int64(), nil
}

func estimateReportedTokenCost(tokens, rateMicroUSDPerMillion int64) (int64, bool) {
	if tokens < 0 || rateMicroUSDPerMillion <= 0 {
		return 0, false
	}
	var tokenCount, rate, million, rounding big.Int
	tokenCount.SetInt64(tokens)
	rate.SetInt64(rateMicroUSDPerMillion)
	million.SetInt64(1_000_000)
	rounding.SetInt64(999_999)
	tokenCount.Mul(&tokenCount, &rate)
	tokenCount.Add(&tokenCount, &rounding)
	tokenCount.Div(&tokenCount, &million)
	if !tokenCount.IsInt64() {
		return 0, false
	}
	return tokenCount.Int64(), true
}
