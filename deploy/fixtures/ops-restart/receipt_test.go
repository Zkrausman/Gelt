// Package opsrestart checks only the authored halt-after-ack example.
package opsrestart

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

//go:embed halt-after-ack.case.json.fixture
var example string

//go:embed halt-after-ack.expected.json.fixture
var golden string

const (
	revision = "12d4468dd1f50f7ff85a00944041329918b2ff67"
	tree     = "ca8af7c67d54882a6033d92898ec78f60c3c0c53"
	caseSHA  = "e4328f8e1d69153a17ec7921cef1d14c01b462f410899c5a2002370744472875"
	clock    = "2026-12-31T15:00:25.000Z"
	trial    = "halt-after-ack"
	limit    = 8 * 1024
)

type subject struct {
	Commit string `json:"commit"`
	Tree   string `json:"tree"`
	Build  string `json:"build"`
}

type envelope struct {
	Schema    string  `json:"schema"`
	Evidence  string  `json:"evidence"`
	Execution string  `json:"execution"`
	Subject   subject `json:"subject"`
}

type ledger struct {
	Source    string `json:"source"`
	At        string `json:"at"`
	Equity    string `json:"equity_usd"`
	Orders    int    `json:"open_orders"`
	Positions int    `json:"positions"`
	Pending   bool   `json:"reconciliation_pending"`
}

type monitor struct {
	Source     string `json:"source"`
	Dispatches int    `json:"external_dispatches"`
	Replays    int    `json:"replays"`
	Clears     int    `json:"implicit_clears"`
	Resumes    int    `json:"automatic_resumes"`
	Reads      int    `json:"credential_reads"`
	Paid       int    `json:"paid_micro_usd"`
}

type haltCase struct {
	envelope
	AsOf       string `json:"as_of"`
	Before     ledger `json:"before"`
	Supervisor struct {
		Source    string `json:"source"`
		Revision  string `json:"revision"`
		Case      string `json:"case"`
		Prior     int64  `json:"prior_generation"`
		Exit      string `json:"exit"`
		At        string `json:"at"`
		Committed string `json:"stop_committed_at"`
		Ack       string `json:"stop_ack_at"`
	} `json:"supervisor"`
	Reopened struct {
		Source     string `json:"source"`
		Revision   string `json:"revision"`
		Case       string `json:"case"`
		Prior      int64  `json:"prior_generation"`
		At         string `json:"at"`
		Generation int64  `json:"generation"`
		Owner      bool   `json:"exclusive_owner"`
		Checkpoint string `json:"checkpoint"`
		Pending    bool   `json:"pending_intent"`
		Latched    bool   `json:"operator_latched"`
		Breaker    bool   `json:"breaker_tripped"`
	} `json:"reopened"`
	After     ledger `json:"after"`
	Clearance struct {
		Source    string  `json:"source"`
		Decision  string  `json:"decision"`
		At        *string `json:"at"`
		Persisted bool    `json:"persisted"`
		Latched   bool    `json:"operator_latched_after"`
	} `json:"clearance"`
	Counters monitor `json:"counters"`
}

type receipt struct {
	envelope
	Digest       string   `json:"case_sha256"`
	Case         string   `json:"case"`
	AsOf         string   `json:"as_of"`
	Sources      []string `json:"sources"`
	Prior        int64    `json:"prior_generation"`
	Generation   int64    `json:"generation"`
	Expected     string   `json:"expected"`
	Observed     string   `json:"observed_in_fixture"`
	BeforeFlat   bool     `json:"before_flat"`
	AfterFlat    bool     `json:"after_flat"`
	BeforeEquity string   `json:"before_equity_usd"`
	AfterEquity  string   `json:"after_equity_usd"`
	Change       string   `json:"equity_change_usd"`
	Reopened     bool     `json:"operator_latched_at_reopen"`
	Clearance    string   `json:"clearance"`
	Latched      bool     `json:"operator_latched_after"`
	Counters     monitor  `json:"counters"`
	Cap          string   `json:"provider_cap_evidence"`
	Admission    string   `json:"admission"`
}

// The fixture wire format is fixed, including field order, indentation and LF.
// Round-tripping every field rejects duplicates, extras, missing zeroes and null
// substitutions that a permissive struct decoder would otherwise accept.
func matchesWire(value any, wire string) bool {
	encoded, err := json.MarshalIndent(value, "", "  ")
	return err == nil && string(encoded)+"\n" == wire
}

func ordered(times ...string) bool {
	const layout = "2006-01-02T15:04:05.000Z"
	ref, err := time.Parse(layout, clock)
	if err != nil {
		return false
	}
	previous := ref.Add(-time.Minute)
	for _, stamp := range times {
		current, err := time.Parse(layout, stamp)
		if err != nil || current.Format(layout) != stamp || !current.After(previous) || current.After(ref) {
			return false
		}
		previous = current
	}
	return true
}

var dollars = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})\.[0-9]{2}$`)

func (l ledger) flatCents() (int64, bool) {
	if l.Source != "mock-ledger" || l.Orders != 0 || l.Positions != 0 || l.Pending || !dollars.MatchString(l.Equity) {
		return 0, false
	}
	cents, err := strconv.ParseInt(strings.Replace(l.Equity, ".", "", 1), 10, 64)
	return cents, err == nil && cents > 0
}

// Check H in isolation so negative tests can reach each rule without changing
// the trusted digest. No other disposition or clearance path is supported.
func validHalt(raw string) (haltCase, bool) {
	var c haltCase
	if len(raw) > limit || json.Unmarshal([]byte(raw), &c) != nil || !matchesWire(c, raw) {
		return haltCase{}, false
	}
	s, r, clear := c.Supervisor, c.Reopened, c.Clearance
	want := envelope{"ops-restart-case-v0", "SYNTHETIC_ONLY", "UNEXECUTED", subject{revision, tree, "NOT_BUILT"}}
	if c.envelope != want || c.AsOf != clock ||
		s.Source != "mock-supervisor" || r.Source != "mock-store" ||
		s.Revision != revision || r.Revision != revision || s.Case != trial || r.Case != trial ||
		s.Prior != 7 || r.Prior != s.Prior || r.Generation != s.Prior+1 ||
		!r.Owner || r.Checkpoint != "valid" || r.Pending || r.Breaker {
		return haltCase{}, false
	}
	if s.Exit != "abrupt" || !ordered(c.Before.At, s.Committed, s.Ack, s.At, r.At, c.After.At) ||
		!r.Latched || clear.Source != "mock-control" || clear.Decision != "none" ||
		clear.At != nil || clear.Persisted || !clear.Latched {
		return haltCase{}, false
	}
	before, flatBefore := c.Before.flatCents()
	after, flatAfter := c.After.flatCents()
	if !flatBefore || !flatAfter || after-before != 0 || c.Counters != (monitor{Source: "mock-monitor"}) {
		return haltCase{}, false
	}
	return c, true
}

func matchesHalt(raw, expected string) bool {
	if len(raw) > limit || len(expected) > limit || fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) != caseSHA {
		return false
	}
	c, ok := validHalt(raw)
	if !ok {
		return false
	}
	s, r, clear := c.Supervisor, c.Reopened, c.Clearance
	return matchesWire(receipt{
		envelope: envelope{"ops-restart-receipt-v0", c.Evidence, c.Execution, c.Subject},
		Digest:   caseSHA, Case: s.Case, AsOf: c.AsOf,
		Sources: []string{s.Source, r.Source, c.Before.Source, clear.Source, c.Counters.Source},
		Prior:   s.Prior, Generation: r.Generation, Expected: "OPERATOR_HALT", Observed: "OPERATOR_HALT",
		BeforeFlat: true, AfterFlat: true, BeforeEquity: c.Before.Equity, AfterEquity: c.After.Equity, Change: "0.00",
		Reopened: r.Latched, Clearance: clear.Decision, Latched: clear.Latched, Counters: c.Counters,
		Cap: "unavailable", Admission: "CLOSED",
	}, expected)
}

func TestSyntheticHaltReceipt(t *testing.T) {
	if !matchesHalt(example, golden) {
		t.Fatal("REJECTED")
	}
	t.Log("SYNTHETIC_ONLY UNEXECUTED NOT_BUILT OPERATOR_HALT CLOSED")
}
