// Package wiring composes the offline fleet. It has no broker, network
// listener or grant adapter. Cancellation and deadlines stop the replay.
package wiring

import (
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
	interval  time.Duration
	history   map[string]fillHistory
	final     []store.BarStep
}

// Replay accepts a bounded JSON tape and independent single-leg
// strategies. A fresh subdirectory prevents mixing runs or reusing partial data.
func Replay(ctx context.Context, o shadowfleet.Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if o.Mode != "replay" || o.Dir == "" {
		return Result{}, errors.New("spine requires replay and private state")
	}
	bars, frame, digest, err := readTape(o.Tape)
	if err != nil {
		return Result{}, err
	}
	if o.SHA256 != "" && o.SHA256 != digest {
		return Result{}, errors.New("tape SHA-256 mismatch")
	}
	spine, err := shadowfleet.NewSpine(o.Manifests)
	if err != nil {
		return Result{}, err
	}
	if len(bars)%len(spine.Symbols()) != 0 {
		return Result{}, errTape
	}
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
	r := replay{dir: filepath.Join(root, "spine"), source: digest, manifests: spine.Manifests, history: map[string]fillHistory{}}
	if err = os.Mkdir(r.dir, 0700); err != nil {
		return Result{}, fmt.Errorf("need a fresh spine directory: %w", err)
	}
	r.interval = spine.Interval()
	if err = r.risk.init(spine.Symbols()...); err != nil {
		return Result{}, err
	}
	audit := filepath.Join(r.dir, "alerts.jsonl")
	r.router, err = notify.NewRouter(notify.RouterConfig{AuditPath: audit})
	if err != nil {
		return Result{}, err
	}
	defer r.router.Close()
	if err = spine.Validate(bars, frame); err != nil {
		return Result{}, r.stop(notify.FeedGap, "", err.Error())
	}
	o.Dir = filepath.Join(r.dir, "fleet")
	states, err := r.run(ctx, o, bars, spine)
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

var errTape = errors.New("expected complete paired daily JSON bars or matching single/multi-asset frames")

func readTape(path string) ([]shadowfleet.Bar, time.Duration, string, error) {
	f, err := os.Open(path) // #nosec G304 -- explicit offline replay input
	if err != nil {
		return nil, 0, "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 16<<20+1))
	if err != nil {
		return nil, 0, "", err
	}
	if len(data) > 16<<20 {
		return nil, 0, "", errors.New("tape exceeds 16 MiB")
	}
	bars, frame, err := shadowfleet.DecodeBars(data)
	if err != nil || len(bars) > 6*3650 {
		return nil, 0, "", errTape
	}
	sort.Slice(bars, func(i, j int) bool {
		if bars[i].T.Equal(bars[j].T) {
			return bars[i].Symbol < bars[j].Symbol
		}
		return bars[i].T.Before(bars[j].T)
	})
	return bars, frame, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (r *replay) run(ctx context.Context, o shadowfleet.Options, bars []shadowfleet.Bar, spine *shadowfleet.Spine) (states []shadowfleet.State, err error) {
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
	states, err = spine.Walk(ctx, o.Dir, r.source, bars, func(states []shadowfleet.State, lines [][]byte) error {
		return r.tick(ctx, states, lines)
	})
	if err != nil {
		return nil, err
	}
	if err = r.db.VerifyIntegrity(ctx); err != nil {
		return nil, err
	}
	return states, ctx.Err()
}

func (r *replay) tick(ctx context.Context, states []shadowfleet.State, lines [][]byte) error {
	var steps []store.BarStep
	for i, s := range states {
		line := lines[i]
		step, err := r.step(s, line)
		if err != nil {
			return err
		}
		steps = append(steps, step)
	}
	if err := r.evaluate(steps); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := storageDrawdowns(states, steps); err != nil {
		return err
	}
	at := states[0].Last.Add(r.interval)
	// Bind all lifecycle observations to the full replay tape. Intermediate
	// states have processed only the frames through this close.
	fleet, err := json.Marshal(map[string]any{"Schema": "gelt.synthetic.replay.v1", "Source": map[string]string{"Mode": "replay", "SHA256": r.source}, "Fleet": states})
	if err != nil {
		return err
	}
	dir := filepath.Join(r.dir, "lifecycle")
	n, err := lifecycle.Run(dir, []byte(policy), fleet, nil, at)
	if err != nil {
		return err
	}
	if n != len(states) {
		return errors.New("missing lifecycle receipt")
	}
	if err = r.persist(ctx, states, steps, dir); err != nil {
		return err
	}
	r.final = steps
	label := "daily"
	if r.interval == time.Hour {
		label = "hourly"
	}
	if !r.router.Publish(notify.Event{Type: notify.DailyDigest, Severity: notify.SeverityInfo, Message: "synthetic " + label + " close " + at.Format(time.RFC3339)}) {
		return errors.New("local digest dropped")
	}
	return nil
}

func (r *replay) stop(kind notify.EventType, id, reason string) error {
	if !r.router.Publish(notify.Event{Type: kind, StrategyID: id, Severity: notify.SeverityWarning, Message: reason}) {
		return fmt.Errorf("%s: local alert dropped", reason)
	}
	return errors.New(reason)
}
