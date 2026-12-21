package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"gelt/internal/brk150"
	"gelt/pkg/broker"
)

const headlessMarker = ".gelt-fleet-467-headless-1-used"

func headlessArgs(args []string) bool { return len(args) == 1 && args[0] == "--headless-brk150" }

type dailyRead func(broker.CryptoShadowGuard, context.Context, time.Time, int) (broker.BTCDaily, error)

type dailyRun struct {
	ctx       context.Context
	read      dailyRead
	target    time.Time
	seed      *dailyEvidence
	published bool
}

type dailyEvidence struct {
	End, KnownAt                                 time.Time
	Receipts                                     []time.Time
	Count                                        int
	Digest, Maximum, Close, Decision, SeedDigest string
}

// The one-use run can cross at most one future UTC midnight. No new
// attempt or historic signal can be inferred from a key or paper balance.
func headless(ctx context.Context, home string, now func() instant, pairs reader, daily dailyRead, logger *slog.Logger) error {
	issued := now()
	d := &dailyRun{ctx: ctx, read: daily, target: issued.wall.Truncate(day).Add(day)}
	app := &session{daily: d, now: now, logger: logger, claim: func() error { return burnSlot(home, headlessMarker) }, read: pairs, v: view{State: "ready"}}
	if ctx.Err() != nil || !app.start(issued) {
		return errClosed
	}
	return supervise(ctx, app, nil, nil, func() bool { return true })
}

// Only the single active worker reads seed. The scheduler cannot
// register a new worker until this one publishes under the session lock.
func (d *dailyRun) collect(ctx context.Context, g broker.CryptoShadowGuard, slot, previous time.Time, logger *slog.Logger) (*dailyEvidence, string) {
	end, count := d.target.Add(-day), brk150.Count
	switch {
	case slot.Equal(d.target):
		if !validSeed(d.seed, d.target) {
			return nil, "daily seed missing"
		}
		end, count = d.target, 1
	case d.seed != nil || slot.After(d.target):
		return nil, ""
	}
	stage := "daily seed"
	if count == 1 {
		stage = "daily close"
	}
	w, err := observe(ctx, logger, stage, count == brk150.Count, g, func(c context.Context, guard broker.CryptoShadowGuard) (broker.BTCDaily, error) {
		return d.read(guard, c, end, count)
	})
	if err != nil || !w.End.Equal(end) || len(w.Closes) != count || !w.ValidTiming() || w.Started.Before(previous) || w.Started.Before(end) || w.AsOf.After(g.Now()) {
		return nil, "daily gap"
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return nil, "daily invalid"
	}
	digest := sha256.Sum256(raw)
	e := &dailyEvidence{End: end, Count: count, Receipts: w.Receipts, Digest: hex.EncodeToString(digest[:]), KnownAt: w.AsOf}
	if count == brk150.Count {
		e.Maximum = brk150.Maximum(w.Closes)
		if e.Maximum == "" {
			return nil, "daily invalid"
		}
		e.Decision = "SEED"
	} else {
		e.SeedDigest = d.seed.Digest
		e.Maximum = d.seed.Maximum
		e.Close = w.Closes[0]
		e.Decision = brk150.Decision(e.Maximum, e.Close)
		if e.Decision == "NO_DECISION" {
			return nil, "daily invalid"
		}
	}
	return e, ""
}

func validSeed(e *dailyEvidence, target time.Time) bool {
	if e == nil || e.Decision != "SEED" || e.Count != brk150.Count || !e.End.Equal(target.Add(-day)) ||
		e.KnownAt.Before(e.End) || !e.KnownAt.Before(target) || len(e.Digest) != sha256.Size*2 ||
		brk150.Decision(e.Maximum, e.Maximum) != "CASH" {
		return false
	}
	_, err := hex.DecodeString(e.Digest)
	return err == nil
}

func (d *dailyRun) accept(e *dailyEvidence, slot, now time.Time) bool {
	if e == nil || e.KnownAt.Before(slot.Add(lag)) || e.KnownAt.After(now) || !now.Before(slot.Add(ageLimit)) {
		return false
	}
	if e.Decision == "SEED" {
		if d.seed != nil || !now.Before(d.target) || !validSeed(e, d.target) {
			return false
		}
		d.seed = e
	} else {
		if d.published || !slot.Equal(d.target) || !e.End.Equal(slot) || e.Count != 1 ||
			!validSeed(d.seed, slot) || e.SeedDigest != d.seed.Digest || e.Maximum != d.seed.Maximum ||
			e.Decision == "NO_DECISION" || e.Decision != brk150.Decision(e.Maximum, e.Close) {
			return false
		}
		d.published = true
	}
	e.KnownAt = now
	return true
}

func headlessBars(ctx context.Context, g broker.CryptoShadowGuard, symbol string) (broker.CryptoWindow, error) {
	return g.ReadObserverBars(ctx, symbol)
}

// Publish against the daily lane's own completion clock, before joining
// the pair. A failed pair cannot delay or suppress a timely close.
func (s *session) collectDaily(ctx context.Context, slot, started time.Time, now func() instant) {
	g := broker.CryptoShadowGuard{Now: func() time.Time { return now().wall }, Check: func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		t := s.updateLocked()
		if ctx.Err() != nil || !s.allowedLocked(t, slot) {
			return errClosed
		}
		s.v.GETs++
		return nil
	}}
	e, reason := s.daily.collect(ctx, g, slot, started, s.logger)
	if e == nil && reason == "" {
		return
	}
	s.mu.Lock()
	t := s.updateLocked()
	if s.v.State != "running" {
		s.mu.Unlock()
		return
	}
	if reason == "" && (ctx.Err() != nil || !s.daily.accept(e, slot, t.wall)) {
		reason = "daily cutoff"
	}
	s.mu.Unlock()
	if reason != "" {
		s.logger.Warn("sample gap", "slot", slot, "pair", "BTC/USD", "stage", "daily", "reason", reason)
		return
	}
	s.logger.Info("BRK150", "evidence", e, "orders_enabled", false, "model_enabled", false, "eth_observation_only", true)
}
