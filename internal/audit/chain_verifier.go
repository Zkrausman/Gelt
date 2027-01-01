package audit

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const (
	maxChainBytes = 8 << 20
	maxChainLine  = 64 << 10
	genesisHash   = "0000000000000000000000000000000000000000000000000000000000000000"
)

// The declaration order is the wire order. Only entry_hash is omitted
// when computing a link. Payload objects use encoding/json's sorted keys.
type chainEntry struct {
	Seq            int            `json:"seq"`
	EventType      string         `json:"event_type"`
	Timestamp      string         `json:"timestamp"`
	IdempotencyKey string         `json:"idempotency_key"`
	Tier3Locked    bool           `json:"tier3_locked"`
	PrevHash       string         `json:"prev_hash"`
	Payload        map[string]any `json:"payload"`
	EntryHash      string         `json:"entry_hash,omitempty"`
}

// ChainSummary describes only the submitted bytes. Without an independent
// anchor, a valid prefix or a fully rewritten chain can also pass.
type ChainSummary struct {
	Entries     int    `json:"entries"`
	HeadHash    string `json:"head_hash"`
	Tier3Locked bool   `json:"tier3_locked"`
}

// time.Parse alone permits single-digit hours, comma fractions and
// sub-nanosecond precision that would be silently truncated on comparison.
var chainUTC = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|\+00:00)$`)

func decodeChainEntry(line []byte) (chainEntry, error) {
	var e chainEntry
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber() // Bind exact payload number tokens, including large integers.
	if dec.Decode(&e) != nil || e.Payload == nil || e.EntryHash == "" {
		return e, errors.New("malformed entry")
	}
	// Require the complete canonical line. This also rejects duplicate names
	// at any depth, case aliases, unknown fields and trailing JSON.
	wire, err := json.Marshal(e)
	if err != nil || !bytes.Equal(line, wire) {
		return e, errors.New("noncanonical entry")
	}
	claimed := e.EntryHash
	e.EntryHash = ""
	unsigned, err := json.Marshal(e)
	if err != nil {
		return e, errors.New("invalid payload")
	}
	sum := sha256.Sum256(unsigned)
	e.EntryHash = hex.EncodeToString(sum[:])
	if e.EntryHash != claimed {
		return e, errors.New("entry hash mismatch")
	}
	return e, nil
}

// VerifyChain checks the internal consistency of a bounded synthetic JSONL
// stream. On any refusal it returns a zero summary and no input contents.
func VerifyChain(r io.Reader) (ChainSummary, error) {
	input := &io.LimitedReader{R: r, N: maxChainBytes + 1}
	lines := bufio.NewReaderSize(input, maxChainLine+2) // Include room for CRLF.
	seen := make(map[string]bool)
	var last time.Time
	prev := genesisHash
	count := 0
	for {
		n := count + 1
		line, readErr := lines.ReadSlice('\n')
		if readErr == io.EOF && len(line) == 0 {
			break
		}
		if readErr == nil {
			// Only strip CR as part of CRLF, never a bare CR at EOF.
			line = bytes.TrimSuffix(line[:len(line)-1], []byte{'\r'})
		} else if readErr != io.EOF {
			return ChainSummary{}, fmt.Errorf("audit chain line %d: unreadable or oversized", n)
		}
		if len(line) > maxChainLine || input.N == 0 {
			return ChainSummary{}, fmt.Errorf("audit chain exceeds limit at line %d", n)
		}
		e, err := decodeChainEntry(line)
		if err != nil {
			return ChainSummary{}, fmt.Errorf("audit chain line %d: %w", n, err)
		}
		switch {
		case e.Seq != n:
			return ChainSummary{}, fmt.Errorf("audit chain line %d: sequence gap or replay", n)
		case e.PrevHash != prev:
			return ChainSummary{}, fmt.Errorf("audit chain line %d: broken link", n)
		case e.EventType != "decision" && e.EventType != "fill" && e.EventType != "settlement":
			return ChainSummary{}, fmt.Errorf("audit chain line %d: invalid event type", n)
		case !e.Tier3Locked:
			return ChainSummary{}, fmt.Errorf("audit chain line %d: tier 3 unlocked", n)
		case strings.TrimSpace(e.IdempotencyKey) == "" || seen[e.IdempotencyKey]:
			return ChainSummary{}, fmt.Errorf("audit chain line %d: empty or replayed key", n)
		}
		at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
		if err != nil || !chainUTC.MatchString(e.Timestamp) || (count > 0 && at.Before(last)) {
			return ChainSummary{}, fmt.Errorf("audit chain line %d: invalid or decreasing UTC time", n)
		}
		seen[e.IdempotencyKey] = true
		last, prev, count = at, e.EntryHash, n
		if readErr == io.EOF {
			break
		}
	}
	if count == 0 {
		return ChainSummary{}, errors.New("empty audit chain")
	}
	return ChainSummary{Entries: count, HeadHash: prev, Tier3Locked: true}, nil
}
