//go:build linux

package wiring

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gelt/internal/execsim"
	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
	"gelt/pkg/risk"
	"gelt/pkg/rules"
	"gelt/pkg/server"
	"gelt/pkg/store"
)

// The offline policy from cmd/gelt-lifecycle/policy.simulated.json. A tape
// supplies observations only. It cannot choose a policy or a lifecycle stage.
const forwardPolicy = `{"schema":"lifecycle.policy.v2","min_oos_days":90,
"min_shadow_forward_days":7,"min_shadow_trades":15,"min_paper_days":90,
"min_closed_trades":12,"min_net_expectancy_bps_2x":"100","max_drawdown_bps":"2500",
"max_pairwise_corr":"0.60","max_feed_age_seconds":86400,"max_slippage_drift_bps":"10",
"allocator_mode":"equal_weight","max_strategy_weight":"0.45","min_cash_reserve":"0.10",
"tier3_locked":true,"cooldown_bars":2}`

type observation struct {
	At       time.Time                    `json:"as_of"`
	Bars     json.RawMessage              `json:"bars"`
	Evidence []map[string]json.RawMessage `json:"evidence,omitempty"`
}

// A durable input includes only the newly enrolled immutable manifests. Their
// original filenames, byte digests and enrollment boundaries survive deletion.
type checkpoint struct {
	Input observation
	Added map[string][]byte
	Paper *router.PaperClose `json:",omitempty"`
}

type forward struct {
	ctx               context.Context
	fixture           *PaperFixture
	paperBook         router.PaperBook
	dir, work, source string
	db                *store.FleetStore
	registry          shadowfleet.ManifestRegistry
	books             map[string]*forwardBook
	last              time.Time
	interval          time.Duration
	receipts          lifecycle.ReplayHistory
	snap              lifecycle.Snapshot
	plan              router.Plan
	fleet             []byte
	states            []shadowfleet.State
}

type forwardBook struct {
	numericErr         error
	handle             *shadowfleet.ManifestBook
	state              shadowfleet.State
	gov                *risk.Governor
	fee, slip          money.Decimal
	dayOpen, peak      money.Decimal
	shadowBars, trades int
	shadow             bool
	barIndex           uint64
	targets            []rules.AllocationV51
	halted             bool
}

func digest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

// Forward consumes a finite, explicitly clocked synthetic tape. It never
// selects shadowfleet.Run's network feed. Only the SQLite commit advances
// the durable cursor. The lifecycle scratch journal is rebuilt on each open.
func Forward(ctx context.Context, o shadowfleet.Options) (Result, error) {
	return runForward(ctx, o, nil)
}

func runForward(ctx context.Context, o shadowfleet.Options, fixture *PaperFixture) (result Result, err error) {
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	if o.Mode != "live-forward" || o.Dir == "" || o.Manifests == "" || o.Tape == "" {
		return Result{}, errors.New("forward spine requires private state, fixture tape and manifests")
	}
	raw, err := readFixture(o.Tape)
	if err != nil {
		return Result{}, err
	}
	var input []observation
	if o.SHA256 != "" && o.SHA256 != digest(raw) || lifecycle.DecodeSimulationInput(raw, &input) != nil || len(input) == 0 || len(input) > 3650 {
		return Result{}, errors.New("invalid simulated forward tape or digest")
	}
	root, err := filepath.Abs(o.Dir)
	if err != nil {
		return Result{}, err
	}
	f := forward{ctx: ctx, fixture: fixture, dir: filepath.Join(root, "forward"), books: map[string]*forwardBook{}}
	if err = os.MkdirAll(root, 0700); err != nil {
		return Result{}, err
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil || real != root {
		return Result{}, errors.New("forward state requires a link-free parent")
	}
	if err = os.Mkdir(f.dir, 0700); err != nil && !os.IsExist(err) {
		return Result{}, err
	}
	info, err := os.Lstat(f.dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return Result{}, errors.New("forward state requires a private link-free directory")
	}
	lock, err := os.Open(f.dir)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = lock.Close() }()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return Result{}, err
	}
	dbPath := filepath.Join(f.dir, "fleet.db")
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		info, e := os.Lstat(dbPath + suffix)
		if e != nil && !os.IsNotExist(e) || e == nil && !info.Mode().IsRegular() {
			return Result{}, errors.New("invalid forward database path")
		}
	}
	f.work, err = os.MkdirTemp(f.dir, ".session-")
	if err != nil {
		return Result{}, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(f.work)) }()
	f.db, err = store.OpenFleetStore((&url.URL{Scheme: "file", Path: dbPath}).String())
	if err != nil {
		return Result{}, err
	}
	defer func() { err = errors.Join(err, f.db.Close()) }()
	if err = f.run(ctx, input, o.Manifests); err != nil {
		return Result{}, err
	}
	current := filepath.Join(f.dir, "current")
	return Result{States: f.states, Console: server.NewCobaltConsole(server.CobaltFiles{
		Fleet: filepath.Join(current, "fleet.export.json"), Lifecycle: filepath.Join(current, "snapshot.json"),
	})}, nil
}

func readFixture(path string) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- explicit local synthetic tape
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, errTape
	}
	raw, err := io.ReadAll(io.LimitReader(file, 16<<20+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return nil, errTape
	}
	return raw, nil
}

func (o observation) frame() (map[string]shadowfleet.Bar, time.Duration, error) {
	bars, interval, err := shadowfleet.DecodeBars(o.Bars)
	var flags []struct {
		Closed    bool
		Timeframe string
	}
	if err != nil || len(bars) > 6 || interval == 0 || o.At.IsZero() || o.At.Location() != time.UTC || o.At.After(time.Now()) ||
		!o.At.Equal(o.At.Truncate(interval)) || json.Unmarshal(o.Bars, &flags) != nil {
		return nil, 0, errTape
	}
	frame := map[string]shadowfleet.Bar{}
	for i, b := range bars {
		if !flags[i].Closed || flags[i].Timeframe == "" || !b.T.Add(interval).Equal(o.At) || frame[b.Symbol].Symbol != "" {
			return nil, 0, errTape
		}
		frame[b.Symbol] = b
	}
	return frame, interval, nil
}

func (f *forward) scan(ctx context.Context, path string) (map[string][]byte, error) {
	res := <-f.registry.SyncManifestDir(ctx, path)
	if res.Err != nil {
		return nil, fmt.Errorf("manifest scan %v: %w", slices.Sorted(maps.Keys(res.Quarantined)), res.Err)
	}
	books := f.registry.Snapshot()
	if len(books) == 0 || len(books) > 16 {
		return nil, errors.New("need 1 to 16 simulated strategies")
	}
	if len(res.Added) == 0 {
		return nil, nil
	}
	// Bind the registry's validated bytes to the exact filename on disk.
	pending := map[string]*shadowfleet.ManifestBook{}
	for _, b := range books {
		if slices.Contains(res.Added, b.ID()) {
			pending[b.Digest()] = b
		}
	}
	files, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	added := map[string][]byte{}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		if !utf8.ValidString(file.Name()) {
			return nil, errors.New("invalid manifest filename")
		}
		raw, err := readFixture(filepath.Join(path, file.Name()))
		if err != nil {
			return nil, err
		}
		key := digest(raw)
		if b := pending[key]; b != nil && bytes.Equal(b.Manifest(), raw) {
			added[file.Name()] = raw
			delete(pending, key)
		}
	}
	if len(pending) != 0 {
		return nil, errors.New("manifest changed during enrollment")
	}
	return added, nil
}

type row = map[string]any
type batch struct {
	bytes.Buffer
	err error
}

func (b *batch) add(r row) {
	if b.err == nil {
		b.err = json.NewEncoder(&b.Buffer).Encode(r)
	}
}

// FleetStore v1 has a scalar quantity column. Keep the entire multi-symbol
// book, including recurring exact ratios, with its bar receipt. Market bars
// and fills use the native tables. No per-leg pseudo-strategy IDs are needed.
type closeRecord struct {
	Metrics    map[string]string
	State      shadowfleet.State
	Route      router.Sleeve
	Checkpoint *checkpoint `json:",omitempty"`
}

func (f *forward) run(ctx context.Context, input []observation, path string) error {
	durable, err := f.restore(ctx)
	if err != nil {
		return err
	}
	// A retry may repeat a contiguous suffix ending at the high-water mark.
	// A stale earlier prefix alone is not a successful duplicate tick.
	i := 0
	if !input[0].At.After(f.last) {
		for i < len(input) && !input[i].At.After(f.last) {
			raw, err := json.Marshal(input[i])
			if err != nil || durable[input[i].At] != digest(raw) || i > 0 && !input[i].At.Equal(input[i-1].At.Add(f.interval)) {
				return errors.New("conflicting forward retry")
			}
			i++
		}
		if i == 0 || !input[i-1].At.Equal(f.last) {
			return errors.New("stale forward tape")
		}
	}
	for _, o := range input[i:] {
		if err = ctx.Err(); err != nil {
			return err
		}
		added, err := f.scan(ctx, path)
		if err != nil {
			return err
		}
		rows, err := f.step(checkpoint{Input: o, Added: added})
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		// Once submission starts, finish this one transaction and its
		// projection even if a stop signal arrives. Never start another.
		if err = f.db.ImportJSONL(context.WithoutCancel(ctx), bytes.NewReader(rows)); err != nil {
			return err
		}
		if err = f.publish(); err != nil {
			return err
		}
	}
	return nil
}

// Recompute all private signal and governor latches from committed inputs.
// Compare the complete logical SQLite row set, including every simulated
// fill, before allowing any new tick. Recovery never imports replayed rows.
func (f *forward) restore(ctx context.Context) (map[time.Time]string, error) {
	if err := f.db.VerifyIntegrity(ctx); err != nil {
		return nil, err
	}
	var data bytes.Buffer
	if err := f.db.ExportJSONL(ctx, &data); err != nil {
		return nil, err
	}
	rows := map[string]bool{}
	var history []checkpoint
	for line := range bytes.Lines(data.Bytes()) {
		var record struct {
			Table   string
			Metrics string `json:"metrics_json"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			return nil, err
		}
		rows[digest(line)] = true
		if record.Table == "lifecycle_receipts" {
			var r struct{ Checkpoint *checkpoint }
			if err := json.Unmarshal([]byte(record.Metrics), &r); err != nil {
				return nil, err
			}
			if r.Checkpoint != nil {
				history = append(history, *r.Checkpoint)
			}
		}
	}
	slices.SortFunc(history, func(a, b checkpoint) int { return a.Input.At.Compare(b.Input.At) })
	durable := map[time.Time]string{}
	path := filepath.Join(f.work, "archive")
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, err
	}
	for _, c := range history {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(c.Added) > 0 {
			for name, raw := range c.Added {
				if !filepath.IsLocal(name) || filepath.Base(name) != name || !strings.HasSuffix(name, ".json") {
					return nil, errTape
				}
				if err := os.WriteFile(filepath.Join(path, name), raw, 0600); err != nil {
					return nil, err
				}
			}
			got, err := f.scan(ctx, path)
			if err != nil {
				return nil, err
			}
			if !maps.EqualFunc(got, c.Added, bytes.Equal) {
				return nil, errors.New("invalid stored enrollments")
			}
		}
		if (c.Paper != nil) != (f.fixture != nil) {
			return nil, errors.New("forward journal mode mismatch")
		}
		expected, err := f.step(c)
		if err != nil {
			return nil, err
		}
		for line := range bytes.Lines(expected) {
			k := digest(line)
			if !rows[k] {
				return nil, errors.New("forward checkpoint does not match journal")
			}
			delete(rows, k)
		}
		raw, err := json.Marshal(c.Input)
		if err != nil {
			return nil, err
		}
		durable[c.Input.At] = digest(raw)
	}
	if len(rows) != 0 {
		return nil, errors.New("unexpected forward journal rows")
	}
	link, err := os.Readlink(filepath.Join(f.dir, "current"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if link != "" {
		found := false
		for at := range durable {
			if link == snapshotName(at) {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("export ahead of or inconsistent with SQLite history")
		}
	}
	if len(durable) > 0 {
		if err := f.publish(); err != nil {
			return nil, err
		}
	}
	return durable, nil
}

func snapshotName(at time.Time) string { return fmt.Sprintf("close-%d", at.Unix()) }

// Publish the pair under one directory link. An interrupted publish can be
// retried from the DB. Never append to an export or trust one for recovery.
func (f *forward) publish() error {
	snap, err := json.Marshal(f.snap)
	if err != nil {
		return err
	}
	routes, err := json.Marshal(f.plan)
	if err != nil {
		return err
	}
	name := snapshotName(f.last)
	dir := filepath.Join(f.dir, name)
	info, err := os.Lstat(dir)
	if err == nil && !info.IsDir() {
		return errors.New("invalid snapshot directory")
	}
	create := os.IsNotExist(err)
	if create {
		dir, err = os.MkdirTemp(f.work, "snapshot-")
	}
	if err != nil {
		return err
	}
	for file, data := range map[string][]byte{"fleet.export.json": f.fleet, "snapshot.json": snap, "routes.json": routes} {
		path := filepath.Join(dir, file)
		if create {
			if err = os.WriteFile(path, data, 0600); err != nil {
				return err
			}
		} else if current, e := readFixture(path); e != nil || !bytes.Equal(current, data) {
			return errors.New("conflicting forward export")
		}
	}
	if create {
		if err = os.Rename(dir, filepath.Join(f.dir, name)); err != nil {
			return err
		}
	}
	next := filepath.Join(f.work, "current")
	current := filepath.Join(f.dir, "current")
	if prior, e := os.Readlink(current); e == nil && prior == name {
		return nil
	}
	if err = os.Symlink(name, next); err != nil {
		return err
	}
	return os.Rename(next, current)
}

func (f *forward) step(c checkpoint) ([]byte, error) {
	frame, interval, err := c.Input.frame()
	at := c.Input.At
	if err != nil || f.interval != 0 && (f.interval != interval || !f.last.Add(interval).Equal(at)) {
		return nil, errors.New("stale, incomplete or gapped forward frame")
	}
	if f.source == "" {
		anchor, err := json.Marshal(checkpoint{Input: c.Input, Added: c.Added})
		if err != nil {
			return nil, err
		}
		f.source = digest(append([]byte(forwardPolicy), anchor...))
	}
	f.interval = interval
	var rows batch
	tf := "1h"
	if interval == 24*time.Hour {
		tf = "1d"
	}
	for _, s := range slices.Sorted(maps.Keys(frame)) {
		b := frame[s]
		r := row{"table": "market_bars", "symbol": s, "timeframe": tf, "bar_ts": b.T, "source": "synthetic:" + f.source}
		for k, v := range map[string]string{"open": b.O, "high": b.H, "low": b.L, "close": b.C, "volume": b.V} {
			n, e := money.Parse(v)
			if e != nil {
				return nil, e
			}
			r[k] = n.String()
		}
		rows.add(r)
	}
	f.states = nil
	for _, h := range f.registry.Snapshot() {
		if h.Interval() != interval {
			return nil, errors.New("mixed manifest cadence")
		}
		b := f.books[h.ID()]
		if b == nil {
			b, err = newForwardBook(h, at.Add(-interval))
			if err != nil {
				return nil, err
			}
			f.books[h.ID()] = b
			rows.add(row{"table": "strategies", "strategy_id": h.ID(), "rule_digest": h.Digest(), "symbol": strings.Join(h.Symbols(), ","),
				"schema_name": "shadowfleet.manifest.v1", "stage": "shadow_active", "config_json": string(h.Manifest()), "created_utc": at})
		}
		stage := f.snap.Stages[h.ID()]
		b.shadow = stage == "" || stage == "shadow_active"
		if err = b.advance(frame, at, &rows); err != nil {
			return nil, fmt.Errorf("%s: %w", h.ID(), err)
		}
		f.states = append(f.states, b.state)
	}
	if len(f.states) == 0 {
		return nil, errors.New("missing forward books")
	}
	if err = f.route(c, &rows, frame); err != nil {
		return nil, err
	}
	f.last = at
	return rows.Bytes(), rows.err
}

func rat(d money.Decimal) *big.Rat {
	v, _ := new(big.Rat).SetString(d.String())
	return v
}

// Decimal range errors invalidate the entire staged tick. Never persist
// an out-of-range rational as zero.
func (b *forwardBook) decimal(v *big.Rat) money.Decimal {
	d, err := execsim.Parse(v.RatString())
	if err != nil {
		b.numericErr = err
	}
	return d
}

func newForwardBook(h *shadowfleet.ManifestBook, start time.Time) (*forwardBook, error) {
	var m struct {
		Cash string `json:"starting_cash"`
		Fee  int64  `json:"fee_bps"`
		Slip int64  `json:"slippage_bps"`
	}
	if err := json.Unmarshal(h.Manifest(), &m); err != nil {
		return nil, err
	}
	cash, err := money.Parse(m.Cash)
	if err != nil {
		return nil, err
	}
	var p portfolio
	if err = p.init(h.Symbols()...); err != nil {
		return nil, err
	}
	b := &forwardBook{handle: h, gov: p.governor, fee: money.Int(m.Fee), slip: money.Int(m.Slip), dayOpen: cash, peak: cash}
	b.state = shadowfleet.State{ID: h.ID(), Config: h.Digest(), Mode: "replay", TradeFrom: start, Initial: rat(cash), Equity: rat(cash), Peak: rat(cash), Drawdown: new(big.Rat), Freshness: "current"}
	// State's leg type is package-private. Use its exported JSON contract.
	var legs []map[string]string
	for _, symbol := range h.Symbols() {
		legs = append(legs, map[string]string{"Symbol": symbol, "Regime": "synthetic"})
	}
	raw, err := json.Marshal(legs)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &b.state.Legs); err != nil {
		return nil, err
	}
	share := cash.Quo(money.Int(int64(len(legs))))
	for i := range b.state.Legs {
		p := &b.state.Legs[i]
		p.Initial, p.Cash = rat(share), rat(share)
		p.Qty, p.Basis, p.Realized, p.Unrealized = new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat)
		p.Fees, p.Turnover, p.Mark = new(big.Rat), new(big.Rat), new(big.Rat)
	}
	return b, nil
}

func (b *forwardBook) marks(bars []shadowfleet.Bar, at time.Time, closing bool) (risk.GovernorSnapshot, bool) {
	s := risk.GovernorSnapshot{AsOf: at, Bar: b.barIndex, Positions: map[string]risk.SpotMark{}}
	for i, p := range b.state.Legs {
		price := bars[i].O
		if closing {
			price = bars[i].C
		}
		mark := money.MustParse(price)
		qty := b.decimal(p.Qty)
		s.Cash = s.Cash.Add(b.decimal(p.Cash))
		s.Equity = s.Equity.Add(qty.Mul(mark))
		if p.Symbol == "BTC/USD" {
			qty = qty.Add(ownerFloor)
		}
		s.Positions[p.Symbol] = risk.SpotMark{Qty: qty, Price: mark}
	}
	s.Equity = s.Equity.Add(s.Cash)
	if s.Equity.Cmp(b.peak) > 0 {
		b.peak = s.Equity
	}
	s.DayOpenEquity, s.RollingPeakEquity = b.dayOpen, b.peak
	// Measure loss against the strategy alone before including the owner's
	// lot for the governor's fully funded inventory and floor checks.
	loss := func(base money.Decimal, bps int64) bool {
		return base.Sub(s.Equity).Mul(money.Int(10000)).Cmp(base.Mul(money.Int(bps))) > 0
	}
	breached := loss(b.dayOpen, dailyLossBPS) || loss(b.peak, rollingDrawdownBPS)
	if btc, ok := s.Positions["BTC/USD"]; ok {
		lot := ownerFloor.Mul(btc.Price)
		s.Equity = s.Equity.Add(lot)
		s.RollingPeakEquity = s.RollingPeakEquity.Add(lot)
		s.DayOpenEquity = s.DayOpenEquity.Add(lot)
	}
	return s, breached
}

func (b *forwardBook) execute(bars []shadowfleet.Bar, i int, fill store.FleetFill, dust money.Decimal, pooled bool, rows *batch) error {
	p := &b.state.Legs[i]
	bar := bars[i]
	open := money.MustParse(bar.O)
	before, breached := b.marks(bars, bar.T, false)
	side := fill.Side
	if fill.Qty.Sign() <= 0 || fill.FeeUSD.Sign() < 0 || dust.Sign() < 0 || side == "sell" && fill.Qty.Cmp(b.decimal(p.Qty)) > 0 {
		return errors.New("invalid simulated quantity or cost")
	}
	decision := b.gov.PreTrade(bar.T, before, risk.SpotProposal{Symbol: p.Symbol, Side: strings.ToUpper(side), Qty: fill.Qty})
	if decision.Action == risk.TripBreaker || side == "buy" && breached {
		b.halted = true
		return nil
	}
	if decision.Action != risk.Allow || decision.ApprovedQty != fill.Qty {
		return fmt.Errorf("risk refused synthetic fill: %v", decision.ReasonCodes)
	}
	_, err := simulate(b.state.ID, b.handle.Manifest(), store.MarketBar{Timestamp: bar.T, Symbol: p.Symbol, Open: open}, fill)
	if err != nil {
		return err
	}
	gross := fill.Price.Mul(fill.Qty)
	cost := fill.FeeUSD.Add(dust)
	cash := b.decimal(p.Cash)
	if pooled {
		cash = before.Cash
	}
	if side == "buy" {
		cash = cash.Sub(gross).Sub(cost)
		p.Basis.Add(p.Basis, rat(gross.Add(cost)))
		p.Qty = rat(b.decimal(p.Qty).Add(fill.Qty))
	} else {
		net := gross.Sub(cost)
		basis := new(big.Rat).Mul(p.Basis, rat(fill.Qty))
		basis.Quo(basis, p.Qty)
		cash = cash.Add(net)
		p.Realized.Add(p.Realized, rat(net)).Sub(p.Realized, basis)
		p.Basis.Sub(p.Basis, basis)
		p.Qty = rat(b.decimal(p.Qty).Sub(fill.Qty))
	}
	if cash.Sign() < 0 {
		return errors.New("negative simulated cash")
	}
	if pooled {
		share := cash.Quo(money.Int(int64(len(bars))))
		for j := range b.state.Legs {
			b.state.Legs[j].Cash = rat(share)
		}
	} else {
		p.Cash = rat(cash)
	}
	p.Turnover.Add(p.Turnover, rat(gross))
	p.Fees.Add(p.Fees, rat(fill.FeeUSD))
	if _, err = execsim.Parse(p.Realized.RatString()); err != nil {
		return err
	}
	rows.add(row{"table": "fills", "strategy_id": b.state.ID, "fill_id": bar.T.Format(time.RFC3339) + ":" + p.Symbol,
		"bar_ts": bar.T, "symbol": p.Symbol, "side": side, "qty": fill.Qty.String(), "price": fill.Price.String(),
		"fee_usd": fill.FeeUSD.String(), "slippage_usd": fill.SlippageUSD.String()})
	if b.shadow {
		b.trades++
	}
	return nil
}

// Size only yesterday's (or the previous hour's) targets at this open.
// Sales precede purchases. Lots round down to 1e-9 and residuals stay cash.
func (b *forwardBook) rebalance(bars []shadowfleet.Bar, rows *batch) error {
	if b.targets == nil { // First open or a legacy event-driven book.
		return nil
	}
	weights, err := targetWeights(b.handle.Symbols(), b.targets)
	if err != nil {
		return err
	}
	scale := money.Int(10000)
	equity := money.Int(0)
	for i, p := range b.state.Legs {
		equity = equity.Add(b.decimal(p.Cash)).Add(b.decimal(p.Qty).Mul(money.MustParse(bars[i].O)))
	}
	for _, side := range []string{"sell", "buy"} {
		for i, weight := range weights {
			if b.halted && side == "buy" {
				return nil
			}
			p := b.state.Legs[i]
			open := money.MustParse(bars[i].O)
			spread := open.Mul(b.slip).Quo(scale)
			delta := equity.Mul(money.Int(int64(weight))).Quo(scale).Sub(b.decimal(p.Qty).Mul(open))
			price, qty := open.Sub(spread), delta.Abs().Quo(open)
			if side == "sell" && delta.Sign() >= 0 || side == "buy" && delta.Sign() <= 0 {
				continue
			}
			if side == "buy" {
				price = open.Add(spread)
				openMark, _ := b.marks(bars, bars[i].T, false)
				cash := openMark.Cash
				if delta.Cmp(cash) > 0 {
					delta = cash
				}
				qty = delta.Quo(price.Mul(scale.Add(b.fee)).Quo(scale))
			}
			units := rat(qty.Mul(money.Int(1_000_000_000)))
			qty = b.decimal(new(big.Rat).SetFrac(new(big.Int).Quo(units.Num(), units.Denom()), big.NewInt(1_000_000_000)))
			gross := qty.Mul(price)
			if gross.Cmp(money.Int(10)) < 0 {
				continue
			}
			fill := store.FleetFill{Side: side, Qty: qty, Price: price, FeeUSD: gross.Mul(b.fee).Quo(scale), SlippageUSD: qty.Mul(spread)}
			if err := b.execute(bars, i, fill, money.Int(0), true, rows); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *forwardBook) advance(frame map[string]shadowfleet.Bar, at time.Time, rows *batch) error {
	s := &b.state
	var bars []shadowfleet.Bar
	for _, symbol := range b.handle.Symbols() {
		bar, ok := frame[symbol]
		if !ok {
			return errors.New("missing active symbol")
		}
		bars = append(bars, bar)
	}
	if bars[0].T.Hour() == 0 {
		b.dayOpen = b.decimal(s.Equity)
	}
	b.barIndex++
	b.marks(bars, bars[0].T, false)
	if err := b.rebalance(bars, rows); err != nil {
		return err
	}
	next, err := b.handle.Observe(bars, at)
	if err != nil {
		return err
	}
	b.targets = next.Targets
	if next.Event != nil {
		var ev entry
		if err = json.Unmarshal(next.Event, &ev); err != nil {
			return err
		}
		for _, x := range ev.Fills {
			i := slices.Index(b.handle.Symbols(), x.Symbol)
			// The legacy observer maintains its own hypothetical book.
			// Ignore entries and later exits of those suppressed entries.
			if b.halted && (x.Side == "buy" || x.Side == "sell" && i >= 0 && s.Legs[i].Qty.Sign() == 0) {
				continue
			}
			var dust money.Decimal
			fill := store.FleetFill{Side: x.Side}
			if i < 0 || exact(map[*money.Decimal]*big.Rat{&fill.Qty: x.Qty, &fill.Price: x.Price, &fill.FeeUSD: x.FeeUSD, &fill.SlippageUSD: x.SlippageUSD, &dust: x.DustUSD}) != nil {
				return errors.New("invalid legacy simulated fill")
			}
			if err = b.execute(bars, i, fill, dust, false, rows); err != nil {
				return err
			}
		}
	}
	end := at.Add(-time.Nanosecond)
	closing, breached := b.marks(bars, end, true)
	d := b.gov.PostClose(end, closing)
	s.Equity = new(big.Rat)
	check := new(big.Rat)
	for i := range s.Legs {
		p := &s.Legs[i]
		p.Mark = rat(money.MustParse(bars[i].C))
		value := new(big.Rat).Mul(p.Qty, p.Mark)
		p.Unrealized = new(big.Rat).Sub(value, p.Basis)
		s.Equity.Add(s.Equity, value).Add(s.Equity, p.Cash)
		check.Add(check, p.Cash).Add(check, p.Basis).Sub(check, p.Realized)
	}
	if check.Cmp(s.Initial) != 0 || s.Equity.Sign() <= 0 {
		return errors.New("forward book conservation failure")
	}
	if s.Equity.Cmp(s.Peak) > 0 {
		s.Peak = new(big.Rat).Set(s.Equity)
	}
	dd := new(big.Rat).Sub(s.Peak, s.Equity)
	if dd.Quo(dd, s.Peak).Cmp(s.Drawdown) > 0 {
		s.Drawdown = dd
	}
	if b.halted || d.Action != risk.Allow || breached {
		b.halted = true
		s.Freshness = "halted"
	}
	s.Last = bars[0].T
	s.Bars++
	return b.numericErr
}

// The fixture can supply digest- and bar-bound historical qualification,
// slippage and decay measurements. Stage requests and shadow counters are
// never accepted from the tape. Missing evidence stays missing.
func (f *forward) evidence(o observation) ([]byte, error) {
	extra := map[string]map[string]json.RawMessage{}
	for _, fields := range o.Evidence {
		var id, config string
		var bar time.Time
		if json.Unmarshal(fields["strategy_id"], &id) != nil || f.books[id] == nil || extra[id] != nil ||
			json.Unmarshal(fields["rule_digest"], &config) != nil || config != f.books[id].handle.Digest() ||
			json.Unmarshal(fields["bar_ts"], &bar) != nil || !bar.Equal(o.At.Add(-f.interval)) {
			return nil, errors.New("unbound forward observation")
		}
		for key := range fields {
			switch key {
			case "strategy_id", "rule_digest", "bar_ts", "oos_days", "closed_trades", "net_expectancy_bps_2x", "max_pairwise_corr", "realized_slippage_bps", "modeled_slippage_bps", "volatility", "decay":
			default:
				return nil, errors.New("unsupported evidence field")
			}
		}
		extra[id] = fields
	}
	var records []row
	for _, s := range f.states {
		b := f.books[s.ID]
		stage := f.snap.Stages[s.ID]
		if b.shadow && !b.halted {
			b.shadowBars++
		}
		r := row{"strategy_id": s.ID, "mode": "replay", "rule_digest": s.Config, "bar_ts": s.Last,
			"shadow_forward_days": int64(b.shadowBars) / int64(24*time.Hour/f.interval), "shadow_trades": b.trades}
		for key, v := range extra[s.ID] {
			r[key] = v
		}
		if b.halted && stage == "paper_allocated" {
			r["target_stage"] = "demoted"
		}
		records = append(records, r)
	}
	return json.Marshal(records)
}

func (f *forward) route(c checkpoint, rows *batch, frame map[string]shadowfleet.Bar) error {
	var err error
	f.fleet, err = json.Marshal(row{"Schema": "gelt.synthetic.replay.v1", "Source": row{"Mode": "replay", "SHA256": f.source}, "Fleet": f.states})
	if err != nil {
		return err
	}
	extra, err := f.evidence(c.Input)
	if err != nil {
		return err
	}
	// The simulated adapter owns only its own inventory. Never feed it a
	// shadow position as a paper fill. The owner reserve stays unassigned.
	sleeves := row{}
	for _, s := range f.states {
		prior := f.plan.Sleeves[s.ID]
		if prior.Positions == nil {
			prior.Positions = map[string]money.Decimal{}
		}
		sleeves[s.ID] = row{"rule_digest": s.Config, "units": prior.Positions, "zero_before": prior.ZeroBefore}
	}
	inventory := f.plan.Inventory
	if inventory == nil {
		inventory = map[string]money.Decimal{"BTC": ownerFloor}
	}
	positions, err := json.Marshal(row{"inventory": inventory, "sleeves": sleeves})
	if err != nil {
		return err
	}
	dir := filepath.Join(f.work, "lifecycle")
	history := dir
	if f.last.IsZero() {
		history = ""
	}
	at := c.Input.At
	// Preview the uncommitted transition. Calling Simulate after Run would
	// turn a fresh promotion or demotion into an already-consumed HOLD.
	f.plan, err = router.SimulateWithHistory(&f.receipts, history, []byte(forwardPolicy), f.fleet, extra, at, positions)
	if err != nil {
		return err
	}
	n, err := f.receipts.Run(dir, []byte(forwardPolicy), f.fleet, extra, at)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "snapshot.json")) // #nosec G304 -- private scratch projection
	if err != nil {
		return err
	}
	var snap lifecycle.Snapshot
	if json.Unmarshal(raw, &snap) != nil || !snap.Locked || !f.plan.Locked || n != len(f.states) || len(snap.Recent) < n || len(f.plan.Sleeves) != n {
		return errors.New("incomplete locked forward decision")
	}
	recent := snap.Recent[len(snap.Recent)-n:]
	for i, rec := range recent {
		s := f.states[i]
		route := f.plan.Sleeves[s.ID]
		if rec.ID != s.ID || rec.Digest != s.Config || !rec.At.Equal(at) || route.ReceiptKey != "" && route.ReceiptKey != rec.Key || rec.To == "live_allocated" {
			return errors.New("unbound simulated route")
		}
	}
	if f.fixture != nil {
		if err := f.paperClose(&c, snap, frame); err != nil {
			return err
		}
	}
	for i, rec := range recent {
		s := f.states[i]
		record := closeRecord{Metrics: rec.Metrics, State: s, Route: f.plan.Sleeves[s.ID]}
		if i == 0 {
			record.Checkpoint = &c
		}
		metrics, err := json.Marshal(record)
		if err != nil {
			return err
		}
		rows.add(row{"table": "lifecycle_receipts", "idempotency_key": rec.Key, "seq": rec.Seq, "ts_utc": at, "strategy_id": rec.ID,
			"from_stage": rec.From, "to_stage": rec.To, "rule_digest": rec.Digest, "reason_code": rec.Reason, "metrics_json": string(metrics)})
	}
	f.snap = snap
	return nil
}
