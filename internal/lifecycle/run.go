package lifecycle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"gelt/internal/alerts"
	"gelt/internal/audit"
)

type Snapshot struct {
	// Private replay evidence. Only the verified checkpoint supplies it.
	coreExits  map[string]coreRetryExit
	coreResets map[string]coreRetryReset

	Capital     *CapitalProfile    `json:"capital_profile,omitempty"`
	Schema      string             `json:"schema"`
	Generated   time.Time          `json:"generated_at"`
	Mode        string             `json:"mode"`
	Policy      string             `json:"policy_version"`
	Locked      bool               `json:"tier3_locked"`
	Stages      map[string]string  `json:"stages"`
	Allocations map[string]decimal `json:"allocations"`
	Cash        decimal            `json:"cash_reserve"`
	Recent      []Receipt          `json:"recent_receipts"`
}

type history struct {
	rows   []Receipt
	latest map[string]Receipt
	keys   map[string]bool
	events []audit.Event
}

func (r Receipt) safetyChange(prior Receipt) bool {
	if r.From == demoted && r.To == paused && r.Reason == "HALTED" {
		return prior.Metrics["halted"] != "1"
	}
	return (r.From == paper || r.From == live) && r.To == demoted || r.Reason == "SAFETY_REQUEST" && (r.From == demoted && r.To == paused || r.From == paused && r.To == retired)
}

// ReplayHistory belongs to one Forward reconstruction. Only strict decodes
// of complete on-disk receipts are retained, never speculative evaluations,
// checkpoint state or generated batches. The zero value is ready for use.
type ReplayHistory struct {
	mu           sync.RWMutex
	dir, binding string
	data         []byte
	verified     history
}

// Both callers have already read and verified the journal under flock. Match
// every byte, including newlines, before extending the verified chain. A
// replacement, truncation or different binding takes the full validation path.
func (c *ReplayHistory) restore(dir, binding string, data []byte, mode string, p policy) (history, error) {
	h := history{latest: map[string]Receipt{}, keys: map[string]bool{}}
	if c == nil || mode != "replay" || dir == "" {
		return h.extend(data, mode, p)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	suffix := data
	if c.dir == dir && c.binding == binding && bytes.HasPrefix(data, c.data) {
		h = c.verified
		suffix = data[len(c.data):]
	}
	h, err := h.extend(suffix, mode, p)
	if err != nil {
		// Even a rejected suffix may have updated the working indexes.
		c.dir, c.binding, c.data, c.verified = "", "", nil, history{}
		return history{}, err
	}
	c.dir, c.binding, c.data, c.verified = dir, binding, data, h

	// evaluate mutates its indexes and Preview exposes even historical
	// metrics to its caller. Neither may alias the verified prefix.
	out := history{rows: make([]Receipt, len(h.rows)), latest: make(map[string]Receipt, len(h.latest)), keys: maps.Clone(h.keys)}
	for i, r := range h.rows {
		r.Metrics = maps.Clone(r.Metrics)
		out.rows[i] = r
		out.latest[r.ID] = r
	}
	return out, nil
}

func (h history) extend(data []byte, mode string, p policy) (history, error) {
	for len(data) > 0 {
		line, rest, found := bytes.Cut(data, []byte("\n"))
		if !found {
			return h, errors.New("torn receipt")
		}
		data = rest
		var r Receipt
		if err := decode(line, &r, true); err != nil {
			return h, err
		}
		bar, err := r.bar()
		prior := h.latest[r.ID]
		last, _ := prior.bar()
		if err != nil || r.Schema != receiptSchema || r.Mode != mode || r.Policy != p.Schema || r.Seq != len(h.rows)+1 || r.ID == "" || !digestPattern.MatchString(r.Digest) || r.At.IsZero() || r.Reason == "" || r.Key != r.key(bar) || h.keys[r.Key] {
			return h, errors.New("invalid receipt identity")
		}
		if prior.ID == "" {
			if r.From == live && (mode != "replay" || r.To != demoted) {
				return h, ErrTier3
			}
			if r.From != live && r.From != "proposed" && r.From != "compiled" && r.From != "qualified" && r.From != shadow {
				return h, errors.New("invalid origin")
			}
		} else if prior.Digest != r.Digest || prior.To != r.From || bar.Before(last) || r.At.Before(prior.At) || bar.Equal(last) && !r.safetyChange(prior) {
			return h, errors.New("broken receipt chain")
		}
		if r.To == "" || r.To != r.From && r.To != next[r.From] && (r.From != demoted || r.To != shadow || p.Cooldown <= 0) {
			return h, errors.New("illegal transition")
		}
		for _, v := range r.Metrics {
			var d decimal
			if json.Unmarshal([]byte(strconv.Quote(v)), &d) != nil || d.String() != v {
				return h, errors.New("invalid journal metric")
			}
		}
		h.rows = append(h.rows, r)
		h.latest[r.ID] = r
		h.keys[r.Key] = true
	}
	return h, nil
}

func (h *history) evaluate(f export, rows map[string]evidence, p policy, now time.Time, pin *checkpoint) (Snapshot, error) {
	snap := Snapshot{Capital: p.Capital, Schema: "gelt.lifecycle.snapshot.v1", Generated: now, Mode: f.Source.Mode, Policy: p.Schema, Locked: true, Stages: map[string]string{}}
	if err := pin.validateCoreRetries(h.rows, snap.Mode, p); err != nil {
		return snap, err
	}
	for _, s := range f.Fleet {
		prior := h.latest[s.ID]
		last, _ := prior.bar()
		if prior.ID != "" && s.Last.IsZero() {
			// No newer bar is claimed. Keep safety checks tied to the last known bar.
			s.Last = last
			if s.Freshness != "halted" {
				s.Freshness = "gap"
			}
		}
		same := prior.ID != "" && last.Equal(s.Last)
		if prior.ID != "" && (prior.Digest != s.Config || s.Last.Before(last) || now.Before(prior.At)) {
			return snap, errors.New("strategy revision or time regression")
		}
		e := rows[s.ID]
		if same && e.Target == prior.To {
			e.Target = ""
		}
		// A suppressed first enrollment belongs to this receipt only. A
		// synced suffix after an interrupted checkpoint carries its own pin.
		pending, enrolled := pin.PendingDecay[s.ID]
		reset := prior.Key != "" && pin.CooldownResets[s.ID] == prior.Key
		resetAge := prior.Key != "" && pin.PaperAgeResets[s.ID] == prior.Key
		resetExecution := prior.Key != "" && pin.ExecutionResets[s.ID] == prior.Key
		if reset || resetAge || resetExecution || enrolled {
			prior.Metrics = maps.Clone(prior.Metrics)
		}
		if enrolled && prior.Metrics["decay_prefix"] == "" {
			if prior.Key == "" || pending.Receipt != prior.Key || pending.Prefix == "" || pending.Days == "" {
				return snap, errors.New("invalid pending decay enrollment")
			}
			prior.Metrics["decay_prefix"], prior.Metrics["decay_days"] = pending.Prefix, pending.Days
		}
		if reset {
			delete(prior.Metrics, "clean_bars")
		}
		if resetAge {
			delete(prior.Metrics, "paper_days")
			delete(prior.Metrics, "paper_age_met")
		}
		if resetExecution {
			// Keep the strategy enrolled without carrying over revoked credit.
			prior.Metrics["execution_streak"] = "0"
		}
		r, err := decide(s, e, prior, now, f.Expected, p)
		if err != nil {
			return snap, err
		}
		// A stalled bar may change health without a new receipt. Recover
		// the last known state from the receipt for older replay checkpoints.
		stale := r.Metrics["stale"] == "1"
		wasStale, known := pin.Gaps[s.ID]
		if !known {
			wasStale = prior.Metrics["stale"] == "1"
		}
		if stale && !wasStale {
			h.events = append(h.events, audit.Event{Type: audit.FeedGap, Severity: alerts.SeverityWarning, StrategyID: s.ID, Message: "offline feed gap"})
		}
		pin.Gaps[s.ID] = stale
		// A different destination creates a different key. Suppress same-bar
		// ladder climbing as well, but never suppress a new safety demotion.
		if same && !r.safetyChange(prior) {
			if err := pin.recordCoreRetry(prior, r, p); err != nil {
				return snap, err
			}
			if prior.Metrics["decay_prefix"] == "" && r.Metrics["decay_prefix"] != "" {
				if pin.PendingDecay == nil {
					pin.PendingDecay = make(map[string]decayEnrollment)
				}
				pin.PendingDecay[s.ID] = decayEnrollment{
					Receipt: prior.Key, Prefix: r.Metrics["decay_prefix"], Days: r.Metrics["decay_days"],
				}
			}
			// Once interrupted, this receipt's streak stays broken even if a
			// later retry of the same bar supplies valid execution evidence.
			if streak := prior.Metrics["execution_streak"]; streak != "" && streak != "0" && (stale || e.Execution == nil) {
				if pin.ExecutionResets == nil {
					pin.ExecutionResets = make(map[string]string)
				}
				pin.ExecutionResets[s.ID] = prior.Key
			}
			// A dirty re-observation cannot append a second demoted receipt
			// with the same key. Revoke its credit in the durable checkpoint.
			if prior.To == demoted && prior.Metrics["clean_bars"] != "" && r.Metrics["clean_bars"] == "" {
				pin.CooldownResets[s.ID] = prior.Key
			}
			// A later clean retry of this bar cannot undo a gap. Bind the
			// invalidation to the receipt until a new observation replaces it.
			if prior.To == paper && prior.Metrics["paper_days"] != "" && (stale || r.Reason == "INSUFFICIENT_EVIDENCE") {
				if pin.PaperAgeResets == nil {
					pin.PaperAgeResets = make(map[string]string)
				}
				pin.PaperAgeResets[s.ID] = prior.Key
			}
			continue
		}
		delete(pin.CooldownResets, s.ID)
		delete(pin.ExecutionResets, s.ID)
		delete(pin.PaperAgeResets, s.ID)
		delete(pin.PendingDecay, s.ID)
		if h.keys[r.Key] {
			return snap, errors.New("ambiguous idempotency key")
		}
		h.events = append(h.events, r.events()...)
		r.Seq = len(h.rows) + 1
		h.rows = append(h.rows, r)
		h.latest[r.ID] = r
		h.keys[r.Key] = true
	}
	for id, r := range h.latest {
		snap.Stages[id] = r.To
	}
	if len(snap.Stages) != len(f.Fleet) {
		return snap, errors.New("missing previously journaled strategy")
	}
	snap.coreExits = pin.CoreExits
	snap.coreResets = pin.CoreResets
	snap.Recent = append([]Receipt{}, h.rows[max(0, len(h.rows)-20):]...)
	var err error
	snap.Allocations, snap.Cash, err = allocate(p, h.latest)
	return snap, err
}

func replace(dir, name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(append(raw, '\n'))
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

type decayEnrollment struct {
	Receipt, Prefix, Days string
}

// A checkpoint protects the committed prefix against truncation or edits.
// A complete suffix may already have been synced before an interrupted rename.
type checkpoint struct {
	Source         string
	Size           int
	Hash           string
	CooldownResets map[string]string
	CoreExits      map[string]coreRetryExit   `json:",omitempty"`
	CoreResets     map[string]coreRetryReset  `json:",omitempty"`
	PaperAgeResets map[string]string          `json:",omitempty"`
	PendingDecay   map[string]decayEnrollment `json:",omitempty"`
	Enrolled       map[string]time.Time
	Gaps           map[string]bool

	ExecutionResets map[string]string `json:",omitempty"`
}

func verify(dir, binding string, data []byte, missing bool, pin *checkpoint) error {
	raw, err := os.ReadFile(filepath.Join(dir, "binding.json")) // #nosec G304 -- fixed checkpoint in private state directory
	if os.IsNotExist(err) && missing {
		*pin = checkpoint{Source: binding, Hash: fmt.Sprintf("%x", sha256.Sum256(nil)), CooldownResets: map[string]string{}}
		return nil
	}
	if err != nil || decode(raw, pin, true) != nil || pin.CooldownResets == nil || pin.Source != binding || pin.Size < 0 || pin.Size > len(data) || pin.Hash != fmt.Sprintf("%x", sha256.Sum256(data[:pin.Size])) {
		return errors.New("journal or source/policy mismatch")
	}
	return nil
}

// Run commits one observation per strategy and returns the number of new
// receipts. Use a private, trusted directory per policy and fleet source.
func Run(dir string, policyJSON, fleetJSON, extra []byte, at time.Time) (int, error) {
	return (*ReplayHistory)(nil).Run(dir, policyJSON, fleetJSON, extra, at)
}

// Run preserves Run's exclusive lock and independent checkpoint verification.
func (c *ReplayHistory) Run(dir string, policyJSON, fleetJSON, extra []byte, at time.Time) (int, error) {
	p, err := parsePolicy(policyJSON)
	if err != nil {
		return 0, err
	}
	f, rows, err := parseInputs(fleetJSON, extra)
	if err != nil {
		return 0, err
	}
	if p.Capital != nil && f.Source.Mode != "replay" {
		return 0, errors.New("capital profile requires synthetic replay")
	}
	if at.IsZero() || dir == "" {
		return 0, errors.New("state directory and as-of time required")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return 0, err
	}
	lock, err := os.Open(dir) // #nosec G304 -- operator-selected private state directory
	if err != nil {
		return 0, err
	}
	defer func() { _ = lock.Close() }()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return 0, err
	}
	path := filepath.Join(dir, "receipts.jsonl")
	data, err := os.ReadFile(path) // #nosec G304 -- fixed journal in private state directory
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return 0, err
	}
	binding := fmt.Sprintf("%s:%s:%x", f.Source.Mode, f.Source.SHA256, sha256.Sum256(policyJSON))
	if f.Source.Mode == "live-forward" {
		binding += ":" + f.Source.Start.Format(time.RFC3339)
	}
	var pin checkpoint
	if err = verify(dir, binding, data, missing, &pin); err != nil {
		return 0, err
	}
	h, err := c.restore(dir, binding, data, f.Source.Mode, p)
	if err != nil {
		return 0, err
	}
	// Pin each enrollment before appending receipts, including new IDs.
	expanded := false
	if f.Source.Mode == "live-forward" {
		if !missing && pin.Enrolled == nil {
			return 0, errors.New("missing forward enrollment pin")
		}
		for id := range h.latest {
			if pin.Enrolled[id].IsZero() {
				return 0, errors.New("missing prior strategy enrollment")
			}
		}
		for id, first := range pin.Enrolled {
			if !first.Equal(f.Source.Enrolled[id]) {
				return 0, errors.New("forward enrollment changed or missing")
			}
		}
		expanded = len(f.Source.Enrolled) > len(pin.Enrolled)
		pin.Enrolled = f.Source.Enrolled
	}
	if pin.Gaps == nil {
		pin.Gaps = map[string]bool{}
	}
	before := pin
	before.Gaps = maps.Clone(pin.Gaps)
	before.CooldownResets = maps.Clone(pin.CooldownResets)
	before.ExecutionResets = maps.Clone(pin.ExecutionResets)
	before.CoreExits = maps.Clone(pin.CoreExits)
	before.CoreResets = maps.Clone(pin.CoreResets)
	before.PaperAgeResets = maps.Clone(pin.PaperAgeResets)
	before.PendingDecay = maps.Clone(pin.PendingDecay)
	count := len(h.rows)
	snap, err := h.evaluate(f, rows, p, at.UTC(), &pin)
	if err != nil {
		return 0, err
	}
	router, err := audit.NewRouter(audit.RouterConfig{AuditPath: filepath.Join(dir, "alerts.jsonl")})
	if err != nil {
		return 0, err
	}
	defer router.Close()
	if missing || expanded {
		if err = replace(dir, "binding.json", before); err != nil {
			return 0, err
		}
		if err = lock.Sync(); err != nil {
			return 0, err
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600) // #nosec G304 -- fixed journal in private state directory
	if err != nil {
		return 0, err
	}
	defer func() { _ = file.Close() }()
	var batch bytes.Buffer
	for _, r := range h.rows[count:] {
		if err = json.NewEncoder(&batch).Encode(r); err != nil {
			return 0, err
		}
	}
	if _, err = file.Write(batch.Bytes()); err != nil {
		return 0, err
	}
	if err = file.Sync(); err != nil {
		return 0, err
	}
	data = append(data, batch.Bytes()...)
	pin.Size, pin.Hash = len(data), fmt.Sprintf("%x", sha256.Sum256(data))
	if err = replace(dir, "binding.json", pin); err != nil {
		return 0, err
	}
	for _, event := range h.events {
		if !router.Publish(event) {
			return 0, errors.New("local alert queue full")
		}
	}
	if err = replace(dir, "snapshot.json", snap); err != nil {
		return 0, err
	}
	return len(h.rows) - count, lock.Sync()
}
