package audit

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func syntheticEntry(seq int, prev string) chainEntry {
	return chainEntry{
		Seq: seq, EventType: []string{"decision", "fill", "settlement"}[seq-1],
		Timestamp: fmt.Sprintf("2024-01-02T03:04:0%dZ", seq), IdempotencyKey: fmt.Sprintf("k%d", seq),
		Tier3Locked: true, PrevHash: prev, Payload: map[string]any{"units": seq},
	}
}

func hashFixture(t *testing.T, e chainEntry) (string, string) {
	t.Helper()
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	return string(raw[:len(raw)-1]) + `,"entry_hash":"` + hash + `"}` + "\n", hash
}

func refuseChain(t *testing.T, r io.Reader) {
	t.Helper()
	got, err := VerifyChain(r)
	if err == nil || got != (ChainSummary{}) {
		t.Fatalf("expected refusal without partial results, got %+v, %v", got, err)
	}
}

func TestVerifyChain(t *testing.T) {
	one, h1 := hashFixture(t, syntheticEntry(1, genesisHash))
	two, h2 := hashFixture(t, syntheticEntry(2, h1))
	three, h3 := hashFixture(t, syntheticEntry(3, h2))
	valid := one + two + three
	for _, data := range []string{valid, strings.TrimSuffix(valid, "\n"), strings.ReplaceAll(valid, "\n", "\r\n")} {
		got, err := VerifyChain(strings.NewReader(data))
		if err != nil || got != (ChainSummary{3, h3, true}) {
			t.Fatal(got, err)
		}
	}
	// Removal of the middle record leaves a gap. A valid prefix alone
	// cannot reveal removal of the tail without an independent checkpoint.
	refuseChain(t, strings.NewReader(one+three))
	got, err := VerifyChain(strings.NewReader(one + two))
	if err != nil || got != (ChainSummary{2, h2, true}) {
		t.Fatal(got, err)
	}
	refuseChain(t, io.MultiReader(strings.NewReader(valid), iotest.ErrReader(io.ErrUnexpectedEOF)))
}

func TestVerifyChainRehashedViolations(t *testing.T) {
	one, h1 := hashFixture(t, syntheticEntry(1, genesisHash))
	badFirst, _ := hashFixture(t, syntheticEntry(1, h1))
	refuseChain(t, strings.NewReader(badFirst))
	for name, change := range map[string]func(*chainEntry){
		"gap":        func(e *chainEntry) { e.Seq++ },
		"replay":     func(e *chainEntry) { e.Seq-- },
		"wrong link": func(e *chainEntry) { e.PrevHash = genesisHash },
		"duplicate":  func(e *chainEntry) { e.IdempotencyKey = "k1" },
		"blank":      func(e *chainEntry) { e.IdempotencyKey = "  " },
		"unknown":    func(e *chainEntry) { e.EventType = "order" },
		"unlocked":   func(e *chainEntry) { e.Tier3Locked = false },
		"backwards":  func(e *chainEntry) { e.Timestamp = "2024-01-02T03:04:00.999999999Z" },
		"offset":     func(e *chainEntry) { e.Timestamp = "2024-01-02T05:04:02+01:00" },
		"date":       func(e *chainEntry) { e.Timestamp = "2024-02-31T03:04:02Z" },
		"precision":  func(e *chainEntry) { e.Timestamp = "2024-01-02T03:04:01.0000000001Z" },
		"comma":      func(e *chainEntry) { e.Timestamp = "2024-01-02T03:04:01,9Z" },
		"null":       func(e *chainEntry) { e.Payload = nil },
	} {
		t.Run(name, func(t *testing.T) {
			e := syntheticEntry(2, h1)
			change(&e)
			two, _ := hashFixture(t, e)
			refuseChain(t, strings.NewReader(one+two))
		})
	}
	e := syntheticEntry(2, h1)
	e.Timestamp = "2024-01-02T03:04:01.000+00:00"
	two, _ := hashFixture(t, e)
	if _, err := VerifyChain(strings.NewReader(one + two)); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyChainCanonicalBytes(t *testing.T) {
	e := syntheticEntry(1, genesisHash)
	e.Payload["meta"] = map[string]any{"n": json.Number("9007199254740993"), "a": "é"}
	line, hash := hashFixture(t, e)
	if _, err := VerifyChain(strings.NewReader(line)); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"", "\n", line + "\n", line + "{", line + "null", line + "[]", line + " " + line, strings.TrimSuffix(line, "\n") + "\r"} {
		refuseChain(t, strings.NewReader(data))
	}
	for _, edit := range [][2]string{
		{`"seq":1,`, ""}, {`"seq"`, `"Seq"`}, {`"seq":1`, `"seq":0,"seq":1`},
		{`"seq":1`, `"extra":1,"seq":1`}, {`"n":`, `"n":2,"n":`},
		{"9007199254740993", "9007199254740992"}, {"é", "\xff"}, {"k1", "k2"},
		{hash, strings.ToUpper(hash)}, {"}\n", "}{}\n"},
	} {
		changed := strings.Replace(line, edit[0], edit[1], 1)
		if changed == line {
			t.Fatal("ineffective mutation", edit)
		}
		refuseChain(t, strings.NewReader(changed))
	}
}

func TestVerifyChainBounds(t *testing.T) {
	e := syntheticEntry(1, genesisHash)
	e.Payload["pad"] = ""
	line, _ := hashFixture(t, e)
	padding := strings.Repeat("x", maxChainLine+1-len(line))
	e.Payload["pad"] = padding
	full, _ := hashFixture(t, e)
	if _, err := VerifyChain(strings.NewReader(strings.Replace(full, "\n", "\r\n", 1))); err != nil {
		t.Fatal(err)
	}
	e.Payload["pad"] = padding + "x"
	oversize, _ := hashFixture(t, e)
	refuseChain(t, strings.NewReader(oversize))
	var data strings.Builder
	prev := genesisHash
	for i := 1; data.Len() <= maxChainBytes; i++ {
		e.Seq, e.PrevHash, e.IdempotencyKey = i, prev, fmt.Sprint(i)
		e.Payload["pad"] = padding[:len(padding)-16]
		line, prev = hashFixture(t, e)
		data.WriteString(line)
	}
	prefix := data.String()[:data.Len()-len(line)]
	if _, err := VerifyChain(strings.NewReader(prefix)); err != nil {
		t.Fatal("valid prefix refused", err)
	}
	refuseChain(t, strings.NewReader(data.String()))
}
