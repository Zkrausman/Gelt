// Package aiusage holds the module-internal evidence type used between the
// validated AI adapter and the SQLite budget store.
package aiusage

// CompletedResponse is constructed after the adapter validates a completed
// response. Its internal package location keeps it out of the public Store API.
type CompletedResponse struct {
	reservationID      string
	snapshotVersion    string
	model              string
	effort             string
	latencyMillis      int64
	inputTokens        int64
	outputTokens       int64
	cachedInputTokens  int64
	reasoningTokens    int64
	billedInputTokens  int64
	billedOutputTokens int64
	estimatedMicroUSD  int64
	actualMicroUSD     int64
}

// NewCompletedResponse is used by the in-module adapter after response
// validation; callers outside this module cannot import this internal package.
func NewCompletedResponse(reservationID, snapshotVersion, model, effort string, latencyMillis, inputTokens, outputTokens, cachedInputTokens, reasoningTokens, billedInputTokens, billedOutputTokens, estimatedMicroUSD, actualMicroUSD int64) CompletedResponse {
	return CompletedResponse{
		reservationID: reservationID, snapshotVersion: snapshotVersion,
		model: model, effort: effort, latencyMillis: latencyMillis,
		inputTokens: inputTokens, outputTokens: outputTokens,
		cachedInputTokens: cachedInputTokens, reasoningTokens: reasoningTokens,
		billedInputTokens: billedInputTokens, billedOutputTokens: billedOutputTokens,
		estimatedMicroUSD: estimatedMicroUSD, actualMicroUSD: actualMicroUSD,
	}
}

func (c CompletedResponse) ReservationID() string     { return c.reservationID }
func (c CompletedResponse) SnapshotVersion() string   { return c.snapshotVersion }
func (c CompletedResponse) Model() string             { return c.model }
func (c CompletedResponse) Effort() string            { return c.effort }
func (c CompletedResponse) LatencyMillis() int64      { return c.latencyMillis }
func (c CompletedResponse) InputTokens() int64        { return c.inputTokens }
func (c CompletedResponse) OutputTokens() int64       { return c.outputTokens }
func (c CompletedResponse) CachedInputTokens() int64  { return c.cachedInputTokens }
func (c CompletedResponse) ReasoningTokens() int64    { return c.reasoningTokens }
func (c CompletedResponse) BilledInputTokens() int64  { return c.billedInputTokens }
func (c CompletedResponse) BilledOutputTokens() int64 { return c.billedOutputTokens }
func (c CompletedResponse) EstimatedMicroUSD() int64  { return c.estimatedMicroUSD }
func (c CompletedResponse) ActualMicroUSD() int64     { return c.actualMicroUSD }
