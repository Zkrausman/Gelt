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
	ctx    context.Context
	read   dailyRead
	target time.Time
	seed   *dailyEvidence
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
func (d *dailyRun) collect(ctx context.Context, g broker.CryptoShadowGuard, slot, previous time.Time) (*dailyEvidence, string) {
	end, count := d.target.Add(-day), brk150.Count
	switch {
	case slot.Equal(d.target):
		if d.seed == nil {
			return nil, "daily seed missing"
		}
		end, count = d.target, 1
	case d.seed != nil || slot.After(d.target):
		return nil, ""
	}
	w, err := d.read(g, ctx, end, count)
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

func (d *dailyRun) accept(e *dailyEvidence, slot, now time.Time) bool {
	if e.KnownAt.After(now) || !now.Before(slot.Add(ageLimit)) {
		return false
	}
	e.KnownAt = now
	if e.Decision == "SEED" {
		if !now.Before(d.target) || d.seed != nil {
			return false
		}
		d.seed = e
	}
	return true
}

func headlessBars(ctx context.Context, g broker.CryptoShadowGuard, symbol string) (broker.CryptoWindow, error) {
	return g.ReadHeadlessBars(ctx, symbol)
}
