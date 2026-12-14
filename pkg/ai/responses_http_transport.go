package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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

var errResponsesHTTPRejected = errors.New("Responses HTTP exchange was rejected")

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
		return nil, latency, 0, errors.New("Responses HTTP transport failed")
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
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxEvaluationFixtureBytes {
		return nil, latency, 0, errResponsesHTTPRejected
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != responsesContentType {
		return nil, latency, 0, errResponsesHTTPRejected
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxEvaluationFixtureBytes+1))
	closeErr := resp.Body.Close()
	bodyClosed = true
	if err != nil || closeErr != nil || len(raw) == 0 || len(raw) > maxEvaluationFixtureBytes || validateResponseEnvelope(raw) != nil {
		return nil, latency, 0, errResponsesHTTPRejected
	}
	var envelope responseEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.ID == "" || envelope.Model != request.Model || envelope.Status != "completed" || envelope.Usage.InputTokens > maxResponsesInputTokens || envelope.Usage.OutputTokens > request.MaxOutputTokens {
		return nil, latency, 0, errResponsesHTTPRejected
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
	Store bool              `json:"store"`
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
	if _, err := NewSession(request.Model, request.Reasoning.Effort); err != nil || request.MaxOutputTokens <= 0 || request.MaxOutputTokens > maxResponsesOutputTokens || request.Input == "" || len(request.Input) > maxEvaluationFixtureBytes || len(request.Tools) != 0 || request.Tools == nil || request.Store || request.Text.Format.Type != "json_schema" || request.Text.Format.Name != "gelt_advisory_proposal" || !request.Text.Format.Strict {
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
	if err != nil {
		return nil, latency, 0, err
	}
	decoded, err := DecodeMockResponse(raw, t.session, t.snapshotVersion, latency, 0)
	if err != nil {
		return nil, latency, 0, err
	}
	actualEstimate, err := EstimateUsageCost(t.rateCard, decoded.Usage)
	if err != nil {
		return nil, latency, 0, err
	}
	return raw, latency, actualEstimate, nil
}

func (*responsesHTTPMockTransport) mockTransport() {}
