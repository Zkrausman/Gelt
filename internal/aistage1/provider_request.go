// Package aistage1 owns Gelt's one-shot, broker-free Responses smoke.
// Dispatch and offline provisioning require separate reviewed releases.
package aistage1

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"time"
)

const (
	campaignID          = "gelt-openai-stage1-v1"
	model               = "gpt-6.2-sol"
	effort              = "low"
	priceVersion        = "2026-12-14/sol-short/v1"
	campaignLimit int64 = 2_000_000
	monthlyLimit  int64 = 90_000_000
	totalLimit    int64 = 100_000_000

	// Inclusive of input, schema, metadata and provider framing. This
	// requires an independently verified bound for the exact serialized
	// request. A wire byte count alone does not prove billed token count.
	maxRequestBytes       = 1024
	maxInputTokens  int64 = 50_000
	maxOutputTokens int64 = 4096
	// Gross micro-USD/token, without a cache discount. The 2026-12-14
	// short-context card bounds a $5/M cache write and $10/M output at
	// 6x and 110%. Any unverified tier or surcharge blocks activation.
	inputPrice  int64 = 33
	outputPrice int64 = 66
)

var (
	ErrDisabled     = errors.New("stage 1 provider dispatch is disabled")
	errProof        = errors.New("stage 1 request or spending proof unavailable")
	errDenied       = errors.New("stage 1 admission denied")
	errPending      = errors.New("stage 1 reservation requires evidence")
	errOverrun      = errors.New("stage 1 liability exceeded the approved bound")
	errUnquantified = errors.New("stage 1 liability cannot be quantified")
)

// An activation needs a separately reviewed source change. No flag,
// environment variable or file can assert the backstop. The release binds
// an isolated project/key, a private persistent directory, a UTC preflight
// window, and an upper bound on ALL spend outside this ledger. Other writers
// must be excluded for the lifetime of the authorization.
type approval struct {
	ownerApproved, hardCapVerified                        bool
	project, stateDir                                     string
	keySHA256, requestSHA256, ledgerID                    [32]byte
	validFrom, expires                                    time.Time
	hardLimit, priorLocal, otherGross, verifiedInputBound int64
}

func reviewedApproval() approval { return approval{} }

// This is the entire request, including the strict schema. No CLI text,
// market data, environment data or grader input enters the wire payload.
func smokeRequest() []byte {
	return []byte(`{"model":"gpt-6.2-sol","reasoning":{"effort":"low"},"service_tier":"default","input":"Return only the JSON object {\"status\":\"ok\"}. This is a connectivity check.","max_output_tokens":4096,"store":false,"tools":[],"metadata":{"gelt_campaign":"gelt-openai-stage1-v1"},"text":{"format":{"type":"json_schema","name":"gelt_stage1_smoke","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["status"],"properties":{"status":{"type":"string","enum":["ok"]}}}}}}`)
}

func (a approval) verify(body []byte) error {
	if !a.ownerApproved || !a.hardCapVerified {
		return ErrDisabled
	}
	if !validIdentifier(a.project, "proj_") || a.keySHA256 == [32]byte{} || a.ledgerID == [32]byte{} ||
		!filepath.IsAbs(a.stateDir) || filepath.Clean(a.stateDir) != a.stateDir ||
		a.validFrom.IsZero() || !a.expires.After(a.validFrom) ||
		month(a.validFrom) != month(a.expires.Add(-time.Nanosecond)) ||
		a.hardLimit < campaignLimit || a.hardLimit > totalLimit ||
		a.priorLocal < 0 || a.priorLocal > monthlyLimit || a.otherGross < 0 || a.otherGross > totalLimit ||
		a.verifiedInputBound < int64(len(body)) || a.verifiedInputBound > maxInputTokens ||
		len(body) > maxRequestBytes || !bytes.Equal(body, smokeRequest()) || a.requestSHA256 != sha256.Sum256(body) {
		return errProof
	}
	// Guard drift between the serialized limits and the arithmetic pins.
	var request struct {
		Model     string                  `json:"model"`
		Reasoning struct{ Effort string } `json:"reasoning"`
		MaxOutput int64                   `json:"max_output_tokens"`
		Store     *bool                   `json:"store"`
		Tools     []json.RawMessage       `json:"tools"`
		Metadata  struct {
			Campaign string `json:"gelt_campaign"`
		} `json:"metadata"`
	}
	if json.Unmarshal(body, &request) != nil || request.Model != model ||
		request.Reasoning.Effort != effort || request.MaxOutput != maxOutputTokens ||
		request.Store == nil || *request.Store || request.Tools == nil || len(request.Tools) != 0 ||
		request.Metadata.Campaign != campaignID {
		return errProof
	}
	worst, ok := liability(maxInputTokens, maxOutputTokens)
	if !ok || worst > campaignLimit {
		return errProof
	}
	return nil
}

func (a approval) current(now time.Time) bool {
	return !now.Before(a.validFrom) && now.Add(exchangeTimeout).Before(a.expires)
}

func month(at time.Time) string { return at.UTC().Format("2006-01") }

// Check multiplication and addition even on reports beyond the wire limits.
func liability(input, output int64) (int64, bool) {
	if input < 0 || output < 0 || output > math.MaxInt64/outputPrice ||
		input > (math.MaxInt64-output*outputPrice)/inputPrice {
		return 0, false
	}
	return input*inputPrice + output*outputPrice, true
}
