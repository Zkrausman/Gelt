// Package wiring composes the offline daily fleet. It has no broker, network
// listener or grant adapter. Cancellation and deadlines stop the replay.
package wiring

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/shadowfleet"
	"gelt/pkg/notify"
	"gelt/pkg/server"
	"gelt/pkg/store"
)

const policy = `{"schema":"lifecycle.policy.v1","min_oos_days":90,"min_closed_trades":30,
"min_net_expectancy_bps_2x":0,"max_drawdown_bps":1500,"max_pairwise_corr":0.8,
"max_feed_age_seconds":86400,"max_slippage_drift_bps":10,"allocator_mode":"equal_weight",
"max_strategy_weight":0.5,"min_cash_reserve":1,"tier3_locked":true}`

type Result struct {
	States  []shadowfleet.State
	Console http.Handler
	Summary json.RawMessage
}

type replay struct {
	dir       string
	db        *store.FleetStore
	router    *notify.Router
	reports   *json.Encoder
	risk      portfolio
	source    string
	manifests map[string][]byte
	journal   map[string][]byte
	history   map[string]fillHistory
	final     []store.BarStep
}

// Replay accepts a bounded paired JSON tape and two independent single-leg
// strategies. A fresh subdirectory prevents mixing runs or reusing partial data.
func Replay(ctx context.Context, o shadowfleet.Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if o.Mode != "replay" || o.Dir == "" {
		return Result{}, errors.New("spine requires replay and private state")
	}
	bars, digest, err := readTape(o.Tape)
	if err != nil {
		return Result{}, err
	}
	if o.SHA256 != "" && o.SHA256 != digest {
		return Result{}, errors.New("tape SHA-256 mismatch")
	}
	o.SHA256 = digest
	if err = os.MkdirAll(o.Dir, 0700); err != nil {
		return Result{}, err
	}
	// Resolve only the caller's state root. The spine child must still be
	// created exclusively, and reportdir must see a link-free absolute path.
	root, err := filepath.Abs(o.Dir)
	if err != nil {
		return Result{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Result{}, err
	}
	r := replay{dir: filepath.Join(root, "spine"), source: digest, journal: map[string][]byte{}, history: map[string]fillHistory{}}
	if err = os.Mkdir(r.dir, 0700); err != nil {
		return Result{}, fmt.Errorf("need a fresh spine directory: %w", err)
	}
	if err = r.loadManifests(o.Manifests); err != nil {
		return Result{}, err
	}
	if err = r.risk.init(); err != nil {
		return Result{}, err
	}
	audit := filepath.Join(r.dir, "alerts.jsonl")
	r.router, err = notify.NewRouter(notify.RouterConfig{AuditPath: audit})
	if err != nil {
		return Result{}, err
	}
	defer r.router.Close()
	for i := 0; i < len(bars); i += 2 {
		b, e := bars[i], bars[i+1]
		if b.Symbol != "BTC/USD" || e.Symbol != "ETH/USD" || !b.T.Equal(e.T) || i > 0 && !b.T.Equal(bars[i-2].T.AddDate(0, 0, 1)) {
			return Result{}, r.stop(notify.FeedGap, "", "daily BTC/ETH feed gap or duplicate")
		}
	}
	o.Dir = filepath.Join(r.dir, "fleet")
	states, err := r.run(ctx, o, bars)
	if err != nil {
		return Result{}, err
	}
	summary, err := r.export(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("export synthetic replay: %w", err)
	}
	return Result{States: states, Summary: summary, Console: server.NewCobaltConsole(server.CobaltFiles{
		Fleet: filepath.Join(o.Dir, "fleet.export.json"), Lifecycle: filepath.Join(r.dir, "lifecycle", "snapshot.json"), Audit: audit,
	})}, nil
}

func readTape(path string) ([]shadowfleet.Bar, string, error) {
	f, err := os.Open(path) // #nosec G304 -- explicit offline replay input
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil {
		return nil, "", err
	}
	var bars []shadowfleet.Bar
	if len(data) > 1<<20 || json.Unmarshal(data, &bars) != nil || len(bars) == 0 || len(bars) > 40 || len(bars)%2 != 0 {
		return nil, "", errors.New("expected 1-20 paired daily JSON bars")
	}
	sort.Slice(bars, func(i, j int) bool {
		if bars[i].T.Equal(bars[j].T) {
			return bars[i].Symbol < bars[j].Symbol
		}
		return bars[i].T.Before(bars[j].T)
	})
	return bars, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (r *replay) loadManifests(path string) error {
	files, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	r.manifests = map[string][]byte{}
	count := 0
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" || !f.Type().IsRegular() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(path, f.Name())) // #nosec G304 -- explicit manifest directory
		if err != nil {
			return err
		}
		r.manifests[fmt.Sprintf("%x", sha256.Sum256(raw))] = raw
		count++
	}
	if count != 2 || len(r.manifests) != 2 {
		return errors.New("store v1 requires two independent BTC/ETH single-leg manifests for this replay")
	}
	return nil
}

func (r *replay) run(ctx context.Context, o shadowfleet.Options, bars []shadowfleet.Bar) (states []shadowfleet.State, err error) {
	path, err := filepath.Abs(filepath.Join(r.dir, "fleet.db"))
	if err != nil {
		return nil, err
	}
	r.db, err = store.OpenFleetStore((&url.URL{Scheme: "file", Path: path}).String())
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, r.db.Close()) }()
	file, err := os.OpenFile(filepath.Join(r.dir, "diagnostics.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600) // #nosec G304 -- fixed private output
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	r.reports = json.NewEncoder(file)
	for end := 2; end <= len(bars); end += 2 {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		states, err = r.tick(ctx, o, bars[:end], end == len(bars))
		if err != nil {
			return nil, fmt.Errorf("tick %d: %w", end/2, err)
		}
	}
	if err = r.db.VerifyIntegrity(ctx); err != nil {
		return nil, err
	}
	return states, ctx.Err()
}

// Run exposes only the terminal state. Replay short prefixes instead of
// implementing a second trading engine. Verify each previous journal byte
// against the next prefix, ending with the original digest-pinned input.
func (r *replay) tick(ctx context.Context, o shadowfleet.Options, bars []shadowfleet.Bar, last bool) ([]shadowfleet.State, error) {
	if !last {
		scratch, err := os.MkdirTemp(r.dir, "prefix-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(scratch) }()
		o.Dir = filepath.Join(scratch, "fleet")
		o.Tape = filepath.Join(scratch, "bars.json")
		o.SHA256 = ""
		raw, err := json.Marshal(bars)
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(o.Tape, raw, 0600); err != nil {
			return nil, err
		}
	}
	states, err := shadowfleet.Run(ctx, o)
	if err != nil {
		return nil, err
	}
	if len(states) != 2 {
		return nil, errors.New("expected two compiled strategies")
	}
	sort.Slice(states, func(i, j int) bool { return states[i].ID < states[j].ID })
	var steps []store.BarStep
	seen := map[string]bool{}
	for _, s := range states {
		if len(s.Legs) != 1 || seen[s.Legs[0].Symbol] || r.manifests[s.Config] == nil {
			return nil, errors.New("store v1 requires one stable strategy per symbol")
		}
		seen[s.Legs[0].Symbol] = true
		if s.Freshness != "current" || s.Bars != len(bars)/2 || !s.Last.Equal(bars[len(bars)-1].T) {
			return nil, r.stop(notify.FeedGap, s.ID, "incomplete replay")
		}
		data, err := os.ReadFile(filepath.Join(o.Dir, s.ID+".jsonl")) // #nosec G304 -- validated shadowfleet ID
		if err != nil {
			return nil, err
		}
		line, ok := bytes.CutPrefix(data, r.journal[s.ID])
		if !ok || bytes.Count(line, []byte("\n")) != 1 {
			return nil, errors.New("noncausal or inconsistent journal prefix")
		}
		r.journal[s.ID] = data
		step, err := r.step(s, line)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	if err = r.evaluate(steps); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = storageDrawdowns(states, steps); err != nil {
		return nil, err
	}
	at := states[0].Last.Add(24 * time.Hour)
	// Bind all lifecycle observations to the full replay tape. Intermediate
	// states are from strictly shorter prefixes of this same input.
	fleet, err := json.Marshal(map[string]any{"Schema": "gelt.synthetic.replay.v1", "Source": map[string]string{"Mode": "replay", "SHA256": r.source}, "Fleet": states})
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(r.dir, "lifecycle")
	n, err := lifecycle.Run(dir, []byte(policy), fleet, nil, at)
	if err != nil {
		return nil, err
	}
	if n != len(states) {
		return nil, errors.New("missing lifecycle receipt")
	}
	if err = r.persist(ctx, states, steps, dir); err != nil {
		return nil, err
	}
	if last {
		r.final = steps
	}
	if !r.router.Publish(notify.Event{Type: notify.DailyDigest, Severity: notify.SeverityInfo, Message: "synthetic daily close " + at.Format(time.RFC3339)}) {
		return nil, errors.New("local digest dropped")
	}
	return states, nil
}

func (r *replay) stop(kind notify.EventType, id, reason string) error {
	if !r.router.Publish(notify.Event{Type: kind, StrategyID: id, Severity: notify.SeverityWarning, Message: reason}) {
		return fmt.Errorf("%s: local alert dropped", reason)
	}
	return errors.New(reason)
}
