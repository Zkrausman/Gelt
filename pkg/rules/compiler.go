// Package rules compiles offline research into the crypto-rules/v1 profile.
package rules

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gelt/pkg/strategies"
)

const (
	Accepted     = "ACCEPTED"
	ResearchOnly = "RESEARCH_ONLY"
	Rejected     = "REJECTED"
)

type Evidence struct {
	SourceURL    string    `json:"source_url"`
	Pinpoint     string    `json:"pinpoint"`
	Hypothesis   string    `json:"hypothesis"`
	Invalidation string    `json:"invalidation"`
	ExpiresAt    time.Time `json:"expires_at"`
	Rights       string    `json:"rights"`
	CompletedBar *bool     `json:"completed_bar"`
	KnownAt      string    `json:"known_at"`
}

type Profile struct {
	StrategyID string  `json:"strategy_id"`
	Revision   uint32  `json:"revision"`
	Venue      string  `json:"venue"`
	Symbol     string  `json:"symbol"`
	Cadence    string  `json:"cadence"`
	Session    string  `json:"session"`
	Feature    Feature `json:"feature"`
}

// Definition preserves the dynamic JSON shape without legacy unmarshal defaults.
type Definition strategies.DynamicStrategyDefinition

type Config struct {
	Schema string `json:"schema"`
	Profile
	Evidence
	Entry Definition `json:"entry"`
	Exit  Definition `json:"exit"`
}

type Receipt struct {
	Status string  `json:"status"`
	Reason string  `json:"reason,omitempty"`
	Digest string  `json:"sha256,omitempty"`
	Config *Config `json:"config,omitempty"`
}

// Input uses pointers where omission would otherwise become a valid zero.
// Avoid DynamicStrategyDefinition.UnmarshalJSON's legacy trading defaults.
type group struct {
	AssetClass strategies.AssetClass      `json:"asset_class"`
	Intraday   *bool                      `json:"intraday_only"`
	Signal     strategies.SignalType      `json:"signal"`
	Logical    strategies.LogicalOperator `json:"logical_op"`
	Conditions []struct {
		Key       string              `json:"feature_key"`
		Operator  strategies.Operator `json:"operator"`
		Threshold *float64            `json:"threshold"`
	} `json:"conditions"`
}

func (g group) definition(p Profile, signal strategies.SignalType) (strategies.DynamicStrategyDefinition, bool) {
	d := strategies.DynamicStrategyDefinition{Name: p.StrategyID, AssetClass: g.AssetClass, Signal: g.Signal, LogicalOp: g.Logical}
	if g.AssetClass != strategies.AssetCrypto || g.Intraday == nil || *g.Intraday || g.Signal != signal ||
		(g.Logical != strategies.LogOpAnd && g.Logical != strategies.LogOpOr) {
		return d, false
	}
	for _, c := range g.Conditions {
		if c.Key != p.Feature.Name || c.Threshold == nil {
			return d, false
		}
		d.Conditions = append(d.Conditions, strategies.Condition{FeatureKey: c.Key, Operator: c.Operator, Threshold: *c.Threshold})
	}
	return d, d.Validate() == nil
}

type packet struct {
	Profile
	Evidence
	Entry group `json:"entry"`
	Exit  group `json:"exit"`
}

var fieldName = regexp.MustCompile("^[a-z_]+$")
var machineID = regexp.MustCompile("^[a-z][a-z0-9._-]{0,63}$")

// Registry pins accepted revisions for its lifetime. It stores no caller-owned slices.
type Registry struct {
	mu   sync.RWMutex
	pins map[string]pin
}

type pin struct{ digest, economics string }

// Compile validates a JSON envelope and pins only a complete, accepted revision.
func (r *Registry) Compile(raw []byte) Receipt {
	var p packet
	if !decode(raw, &p) {
		return reject("invalid_packet")
	}
	if !machineID.MatchString(p.StrategyID) || p.Revision == 0 || p.Venue != "alpaca" || p.Symbol != "BTC/USD" || p.Cadence != "1h" || p.Session != "24x7" || !p.Feature.valid() {
		return reject("unsupported_profile")
	}
	entry, buy := p.Entry.definition(p.Profile, strategies.SignalBuy)
	exit, sell := p.Exit.definition(p.Profile, strategies.SignalSell)
	if !buy || !sell {
		return reject("invalid_rules")
	}
	// Blank evidence is absent. Keep nonblank values exact for policy checks.
	for _, field := range []*string{&p.Rights, &p.KnownAt, &p.SourceURL, &p.Pinpoint} {
		if strings.TrimSpace(*field) == "" {
			*field = ""
		}
	}
	if p.CompletedBar != nil && !*p.CompletedBar || p.KnownAt != "" && p.KnownAt != "observed_at_or_before_decision" {
		return reject("unsupported_evidence")
	}
	// Caller declarations only. Neither value establishes a license or trading authority.
	switch p.Rights {
	case "", "synthetic-only", "native-local-offline-only":
		// Missing rights are classified after checking for conflicting rules.
	default:
		return reject("unsupported_evidence")
	}
	if p.SourceURL != "" {
		u, err := url.Parse(p.SourceURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return reject("invalid_source")
		}
	}
	if strings.TrimSpace(p.Hypothesis) == "" || strings.TrimSpace(p.Invalidation) == "" || p.ExpiresAt.IsZero() {
		return reject("invalid_hypothesis")
	}
	p.ExpiresAt = p.ExpiresAt.UTC()
	cfg := Config{"crypto-rules/v1", p.Profile, p.Evidence, Definition(entry), Definition(exit)}
	canonical, err := json.Marshal(cfg)
	if err != nil {
		return reject("invalid_config")
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(canonical))
	rules := cfg
	rules.Evidence = Evidence{}
	economics, err := json.Marshal(rules)
	if err != nil {
		return reject("invalid_config")
	}
	candidate := pin{digest, string(economics)}
	key := fmt.Sprintf("%s@%d", p.StrategyID, p.Revision)
	r.mu.Lock()
	defer r.mu.Unlock()
	old, exists := r.pins[key]
	if exists && old.economics != candidate.economics {
		return reject("revision_conflict")
	}
	if p.SourceURL == "" || p.Pinpoint == "" || p.Rights == "" || p.CompletedBar == nil || p.KnownAt == "" {
		return Receipt{Status: ResearchOnly, Reason: "missing_evidence", Digest: digest}
	}
	if exists && old.digest != digest {
		return reject("revision_conflict")
	}
	if r.pins == nil {
		r.pins = make(map[string]pin)
	}
	r.pins[key] = candidate
	return Receipt{Status: Accepted, Digest: digest, Config: &cfg}
}

func reject(reason string) Receipt { return Receipt{Status: Rejected, Reason: reason} }

// decode ignores envelope annotations only. Check duplicate keys before Go's
// decoder can merge objects or silently replace a conflicting scalar.
func decode(raw []byte, p *packet) bool {
	if !UnambiguousJSON(raw) {
		return false
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(envelope["packet"]))
	d.DisallowUnknownFields()
	return d.Decode(p) == nil
}

// UnambiguousJSON rejects duplicate fields and unsupported agent directives in offline rule inputs.
func UnambiguousJSON(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !uniqueValue(d, false) {
		return false
	}
	if _, err := d.Token(); err != io.EOF {
		return false
	}
	return true
}

func uniqueValue(d *json.Decoder, strict bool) bool {
	t, err := d.Token()
	if err != nil {
		return false
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			lower := strings.ToLower(key)
			if err != nil || !ok || seen[lower] || lower == "agent_prompt" || (strict && !fieldName.MatchString(key)) {
				return false
			}
			seen[lower] = true
			if !uniqueValue(d, strict || lower == "packet") {
				return false
			}
		}
	case json.Delim('['):
		for d.More() {
			if !uniqueValue(d, strict) {
				return false
			}
		}
	default:
		return t != "AGENT_REVIEW"
	}
	_, err = d.Token()
	return err == nil
}
