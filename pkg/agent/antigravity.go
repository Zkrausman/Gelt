//go:build legacy_parked

package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gelt/pkg/macro"
)

type client struct {
	config       Config
	httpClient   *http.Client
	deduplicates bool
}

// NewAntigravityAgentClient creates a new AntigravityAgentClient.
func NewAntigravityAgentClient(cfg Config) AntigravityAgentClient {
	return newClient(cfg, false)
}

// NewIdempotentAntigravityAgentClient requires a receiver verified to
// deduplicate Idempotency-Key across the entire retry window, including
// downstream effects. Use NewAntigravityAgentClient if that is unknown.
func NewIdempotentAntigravityAgentClient(cfg Config) AntigravityAgentClient {
	return newClient(cfg, true)
}

func newClient(cfg Config, deduplicates bool) *client {
	return &client{
		config: cfg, deduplicates: deduplicates,
		httpClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

const turnTimeout = 30 * time.Second

func backoff(attempt int, header string, now time.Time) time.Duration {
	base := 250 * time.Millisecond << attempt
	jitter, err := rand.Int(rand.Reader, big.NewInt(int64(base)))
	if err == nil {
		base += time.Duration(jitter.Int64())
	}
	header = strings.TrimSpace(header)
	if header == "" {
		return base
	}
	if seconds, err := strconv.ParseUint(header, 10, 64); err == nil {
		return max(base, time.Duration(min(seconds, 30))*time.Second)
	}
	if date, err := http.ParseTime(header); err == nil {
		return max(base, date.Sub(now))
	}
	return turnTimeout // Invalid or overflowing advice cannot justify an early retry.
}

// Preserve errors.Is for body failures without displaying transport details.
type bodyError struct{ cause error }

func (bodyError) Error() string   { return "response body failure" }
func (e bodyError) Unwrap() error { return e.cause }

const errorExcerptLimit = 512

// Only emit fixed labels. Even structured upstream messages may echo secrets.
func errorExcerpt(body io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(body, errorExcerptLimit))
	switch {
	case err != nil:
		return "unreadable", err
	case len(data) == 0:
		return "empty", nil
	case len(data) == errorExcerptLimit:
		return "redacted_at_limit", nil
	default:
		return "redacted", nil
	}
}

// postTurn owns one immutable payload and key. Only the caller processes tools.
func (c *client) postTurn(parent context.Context, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, turnTimeout)
	defer cancel()
	var key [16]byte
	_, _ = rand.Read(key[:])
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.Endpoint, bytes.NewReader(data))
		if err != nil {
			return nil, errors.New("invalid agent request")
		}
		// The header alone can enable implicit net/http replays on reused connections.
		req.GetBody = nil
		req.Header.Set("Idempotency-Key", hex.EncodeToString(key[:]))
		req.Header.Set("Content-Type", "application/json")
		if c.config.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.config.APIKey)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("agent transport failure")
		}
		if resp.StatusCode == http.StatusOK {
			body, readErr := io.ReadAll(resp.Body)
			closeErr := resp.Body.Close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err := errors.Join(readErr, closeErr); err != nil {
				return nil, bodyError{err}
			}
			return body, nil
		}
		statusErr := fmt.Errorf("agent HTTP %d on attempt %d", resp.StatusCode, attempt+1)
		if !c.deduplicates || (resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable) {
			if err := resp.Body.Close(); err != nil {
				return nil, fmt.Errorf("%w: %w", statusErr, bodyError{err})
			}
			return nil, statusErr
		}
		class := "rate_limited"
		if resp.StatusCode == http.StatusServiceUnavailable {
			class = "unavailable"
		}
		excerpt, readErr := errorExcerpt(resp.Body)
		closeErr := resp.Body.Close()
		logFailure := func(action string) {
			slog.WarnContext(ctx, "agent POST failed", "class", class, "status", resp.StatusCode, "attempt", attempt+1, "action", action, "excerpt", excerpt)
		}
		if ctx.Err() != nil {
			logFailure("cancelled")
			return nil, ctx.Err()
		}
		if err := errors.Join(readErr, closeErr); err != nil {
			logFailure("exhausted")
			return nil, fmt.Errorf("%w: %w", statusErr, bodyError{err})
		}
		retryAfter := resp.Header.Get("Retry-After")
		delay := backoff(attempt, retryAfter, time.Now())
		deadline, _ := ctx.Deadline()
		if attempt == 2 || len(resp.Header.Values("Retry-After")) > 1 || delay >= time.Until(deadline) {
			logFailure("exhausted")
			return nil, statusErr
		}
		logFailure("retry")
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, errors.New("agent attempts exhausted")
}

func (c *client) Dispatch(ctx context.Context, payload InteractionPayload) (*InteractionResponse, error) {
	if c.config.Endpoint == "" {
		return nil, fmt.Errorf("agent endpoint not configured")
	}

	// We'll perform up to 5 turns to prevent infinite loops in the multi-turn session
	maxTurns := 5
	currentPayload := payload
	var finalResponse *InteractionResponse

	for turn := 0; turn < maxTurns; turn++ {
		data, err := json.Marshal(currentPayload)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal payload on turn %d: %w", turn, err)
		}

		body, err := c.postTurn(ctx, data)
		if err != nil {
			return nil, fmt.Errorf("agent turn %d: %w", turn, err)
		}

		var interactionResp InteractionResponse
		if err := json.Unmarshal(body, &interactionResp); err != nil {
			return nil, fmt.Errorf("invalid agent response on turn %d", turn)
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}
		finalResponse = &interactionResp

		// Execution loop for tool calls
		if len(interactionResp.ToolCalls) > 0 {
			var toolResults []string
			for _, tc := range interactionResp.ToolCalls {
				if tc.Name == "ReadShadowJournal" {
					data, err := ReadShadowJournal()
					if err != nil {
						toolResults = append(toolResults, fmt.Sprintf("ReadShadowJournal failed: %v", err))
					} else {
						toolResults = append(toolResults, fmt.Sprintf("ReadShadowJournal success: %s", string(data)))
					}
				} else if tc.Name == "WriteRegimeMatrix" {
					var m macro.RegimeMatrix
					b, err := json.Marshal(tc.Arguments)
					if err != nil {
						toolResults = append(toolResults, fmt.Sprintf("WriteRegimeMatrix arguments invalid: %v", err))
						continue
					}
					if err := json.Unmarshal(b, &m); err != nil {
						toolResults = append(toolResults, fmt.Sprintf("WriteRegimeMatrix unmarshal failed: %v", err))
						continue
					}
					if err := WriteRegimeMatrix(m); err != nil {
						toolResults = append(toolResults, fmt.Sprintf("WriteRegimeMatrix execution failed: %v", err))
					} else {
						toolResults = append(toolResults, "WriteRegimeMatrix success")
					}
				} else {
					toolResults = append(toolResults, fmt.Sprintf("Unknown tool: %s", tc.Name))
				}
			}

			// Re-dispatch the results back to the agent for the next turn
			currentPayload = InteractionPayload{
				SessionID: interactionResp.SessionID,
				Prompt:    fmt.Sprintf("Tool results: %v", toolResults),
			}
			continue
		}

		// If there are no tool calls, the session is complete
		break
	}

	return finalResponse, nil
}

// ReadShadowJournal is a tool binding that allows the remote agent to read the local shadow journal.
// It strictly limits reads to the default shadow journal path to prevent path traversal vulnerabilities.
func ReadShadowJournal() ([]byte, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, ".gelt", "journals", "shadow_journal.json")
	return os.ReadFile(path)
}

// WriteRegimeMatrix is a tool binding that dumps structured output to ~/.gelt/regime_matrix.json.
func WriteRegimeMatrix(matrix macro.RegimeMatrix) error {
	macro.MatrixMutex.Lock()
	defer macro.MatrixMutex.Unlock()

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get user home dir: %w", err)
	}
	geltDir := filepath.Join(home, ".gelt")
	if err := os.MkdirAll(geltDir, 0755); err != nil {
		return fmt.Errorf("failed to create .gelt directory: %w", err)
	}
	path := filepath.Join(geltDir, "regime_matrix.json")

	data, err := json.MarshalIndent(matrix, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal regime matrix: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write regime matrix to file: %w", err)
	}

	return nil
}
