// Command gelt-brk-fixture exercises synthetic inputs only. There is no
// network, order, credential, production configuration or observer adapter.
package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"time"
)

const (
	day        = 24 * time.Hour
	priorCount = 150
	missing    = "NO_DECISION"
	cash       = "CASH"
	breakout   = "LONG"
)

var errRefused = errors.New("synthetic evidence refused")

type source struct{ Venue, Location, Feed, Pair, Interval string }

// Only the venue and instrument have a replay pin. Never substitute a
// guessed operational feed/location or infer native data entitlement.
func fixtureSource() source {
	return source{"kraken-native-spot", "synthetic-location", "synthetic-feed", "BTC/USD", "1Day"}
}

type stamp struct {
	Suspended bool
	UTC       time.Time
	Boot      time.Duration
	Epoch     string
}

func (s stamp) valid() bool {
	return !s.Suspended && !s.UTC.IsZero() && s.UTC.Location() == time.UTC && s.Boot > 0 && s.Epoch != ""
}
func (s stamp) follows(prev stamp) bool {
	return s.valid() && prev.valid() && s.Epoch == prev.Epoch && s.Boot >= prev.Boot && !s.UTC.Before(prev.UTC) &&
		(s.UTC.Sub(prev.UTC)-(s.Boot-prev.Boot)).Abs() <= time.Second
}

type request struct {
	Source            source
	FirstEnd, LastEnd time.Time
}
type bar struct {
	Source                source
	End, Observed         time.Time
	Close, High, Revision string
	Final                 bool
}
type page struct {
	Scope                 request
	Token, Next, Previous string
	Received, Validated   stamp
	Rows                  []bar
}
type chain struct {
	Scope request
	Pages []page
}
type evidence struct {
	Session                time.Time
	Anchor, Freeze, Cutoff stamp
	Prior, Signal          chain
	ETHObserved            bool
}
type pageReceipt struct {
	Scope               request
	Token, Next, Digest string
	Received, Validated stamp
}
type receipt struct {
	DecisionClock                        stamp
	Requested                            [2]request
	FrozenAt                             time.Time
	Synthetic                            bool
	Verdict                              string
	Session                              time.Time
	Revision, Close, MaxPrior            string
	Observed, Validated, KnownAt, Cutoff time.Time
	Chain                                []pageReceipt
	InputDigest                          string
	ETHObservationOnly                   bool
	ETHObserved                          bool
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

var decimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func positive(s string) *big.Rat {
	if len(s) > 48 || !decimal.MatchString(s) {
		return nil
	}
	x, ok := new(big.Rat).SetString(s)
	if !ok || x.Sign() <= 0 {
		return nil
	}
	return x
}

// Each page echoes the entire requested scope. No sorting, deduplication,
// backfill, or substitution of a different session after collection.
func (in evidence) read(c chain, want request, start, limit stamp, r *receipt) ([]bar, bool) {
	if c.Scope != want || len(c.Pages) == 0 {
		return nil, false
	}
	expected := want.FirstEnd
	prev := start
	var rows []bar
	var token, link string
	seen := map[string]bool{}
	for i, p := range c.Pages {
		if p.Scope != want || p.Token != token || seen[token] || p.Previous != link || len(p.Rows) == 0 ||
			(p.Next == "") != (i == len(c.Pages)-1) || !p.Received.follows(prev) || !p.Validated.follows(p.Received) ||
			!p.Received.follows(in.Anchor) || !p.Validated.follows(in.Anchor) || !limit.follows(p.Validated) ||
			!p.Validated.UTC.Before(in.Cutoff.UTC) {
			return nil, false
		}
		seen[token] = true
		for _, b := range p.Rows {
			if expected.After(want.LastEnd) || b.Source != want.Source || b.End != expected || !b.Final || b.Revision == "" ||
				b.Observed.Location() != time.UTC || b.Observed.Before(b.End) || !b.Observed.Equal(p.Received.UTC) {
				return nil, false
			}
			price, high := positive(b.Close), positive(b.High)
			if price == nil || high == nil || price.Cmp(high) > 0 {
				return nil, false
			}
			rows = append(rows, b)
			expected = expected.Add(day)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return nil, false
		}
		token, link, prev = p.Next, digest(raw), p.Validated
		r.Chain = append(r.Chain, pageReceipt{want, p.Token, p.Next, link, p.Received, p.Validated})
	}
	return rows, expected.Equal(want.LastEnd.Add(day))
}

func qualify(in evidence) receipt {
	end := in.Session
	requests := [2]request{{fixtureSource(), end.Add(-priorCount * day), end.Add(-day)}, {fixtureSource(), end, end}}
	reject := receipt{Synthetic: true, Verdict: missing, ETHObservationOnly: true, Session: end, Requested: requests, FrozenAt: in.Freeze.UTC, Cutoff: in.Cutoff.UTC}
	age := in.Cutoff.UTC.Sub(end)
	if end.Location() != time.UTC || end.Year() < 2001 || end.Year() > 2099 || !end.Equal(end.Truncate(day)) ||
		age < 30*time.Second || age >= 120*time.Second || !in.Freeze.follows(in.Anchor) ||
		!in.Cutoff.follows(in.Freeze) || !in.Cutoff.follows(in.Anchor) {
		return reject
	}
	r := reject
	prior, ok := in.read(in.Prior, requests[0], in.Anchor, in.Freeze, &r)
	if !ok || len(prior) != priorCount {
		return reject
	}
	signal, ok := in.read(in.Signal, requests[1], in.Freeze, in.Cutoff, &r)
	if !ok || len(signal) != 1 || !in.Freeze.UTC.Before(signal[0].Observed) {
		return reject
	}
	high := prior[0].Close
	for _, b := range prior[1:] {
		if positive(b.Close).Cmp(positive(high)) > 0 {
			high = b.Close
		}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return reject
	}
	s := signal[0]
	r.DecisionClock = in.Cutoff
	r.InputDigest = digest(raw)
	r.Session, r.Revision, r.Close, r.MaxPrior = end, s.Revision, s.Close, high
	r.Observed, r.Validated = s.Observed, r.Chain[len(r.Chain)-1].Validated.UTC
	r.KnownAt, r.Cutoff = r.Validated, in.Cutoff.UTC
	r.ETHObserved = in.ETHObserved
	r.Verdict = cash
	if positive(s.Close).Cmp(positive(high)) > 0 {
		r.Verdict = breakout
	}
	return r
}

// Exactly one immutable receipt per designated session, including a
// no-decision. Reopening never refetches or replaces a corrected price.
const evidenceSchema = `
CREATE TABLE frozen(id TEXT PRIMARY KEY, session TEXT NOT NULL UNIQUE, body BLOB NOT NULL, verdict TEXT NOT NULL, hash TEXT NOT NULL) STRICT;
CREATE TRIGGER keep_frozen BEFORE UPDATE ON frozen BEGIN SELECT RAISE(ABORT,'frozen'); END;
CREATE TRIGGER no_delete BEFORE DELETE ON frozen BEGIN SELECT RAISE(ABORT,'frozen'); END;
CREATE TRIGGER single_freeze BEFORE INSERT ON frozen WHEN EXISTS(SELECT 1 FROM frozen WHERE id=NEW.id OR session=NEW.session) BEGIN SELECT RAISE(ABORT,'frozen'); END;`

func freeze(db *sql.DB, in evidence) (receipt, error) {
	return freezeSession(db, "", in)
}

func freezeSession(db *sql.DB, key string, in evidence) (receipt, error) {
	session := in.Session.UTC().Format(time.DateOnly)
	if key != "" && key != session {
		return receipt{}, errRefused
	}
	r := qualify(in)
	// A rejection must be durable even when JSON cannot represent a
	// timestamp. Never serialize or requalify the invalid input.
	body := []byte("null")
	if r.Verdict != missing {
		var err error
		body, err = json.Marshal(in)
		if err != nil {
			return receipt{}, errRefused
		}
	} else {
		r = rejection()
	}
	if _, err := db.Exec("INSERT INTO frozen VALUES(?,?,?,?,?)", key, session, body, r.Verdict, freezeHash(key, session, r.Verdict, body)); err != nil {
		return receipt{}, errRefused
	}
	return r, nil
}

func rejection() receipt { return receipt{Synthetic: true, Verdict: missing, ETHObservationOnly: true} }
func freezeHash(key, session, verdict string, body []byte) string {
	return digest(append([]byte(key+"/"+session+"/"+verdict+"/"), body...))
}

type queryer interface{ QueryRow(string, ...any) *sql.Row }

func frozen(q queryer) (receipt, error) {
	return frozenSession(q, "")
}
func frozenSession(q queryer, key string) (receipt, error) {
	var raw []byte
	var session, hash, verdict string
	if q.QueryRow("SELECT session,body,verdict,hash FROM frozen WHERE id=?", key).Scan(&session, &raw, &verdict, &hash) != nil ||
		freezeHash(key, session, verdict, raw) != hash || (key != "" && key != session) {
		return receipt{}, errRefused
	}
	if verdict == missing && string(raw) == "null" {
		return rejection(), nil
	}
	var in evidence
	if json.Unmarshal(raw, &in) != nil || in.Session.UTC().Format(time.DateOnly) != session {
		return receipt{}, errRefused
	}
	r := qualify(in)
	if r.Verdict != verdict || r.InputDigest != digest(raw) {
		return receipt{}, errRefused
	}
	return r, nil
}
