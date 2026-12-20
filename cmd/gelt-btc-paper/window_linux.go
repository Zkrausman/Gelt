//go:build gelt_btc_paper

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"gelt/internal/brk150/inventory"
	"gelt/internal/brk150/sampling"
	"gelt/pkg/broker"
	"golang.org/x/sys/unix"
)

const windowDay = 24 * time.Hour

type window struct {
	home, slot, pin, release string
	api                      paperAPI
	run                      marketRun
	s                        store
	j                        inventory.Journal
	log                      *slog.Logger
	now                      func() instant
	bars                     func(broker.CryptoShadowGuard, context.Context, string) (broker.CryptoWindow, error)
	daily                    func(broker.CryptoShadowGuard, context.Context, time.Time, int) (broker.BTCDaily, error)
	wait                     func(context.Context)
	mu                       sync.Mutex
	previous                 instant
	pulse, workerPulse       int64
	notify                   func(string) error
	fault                    string
}

// A failed manager heartbeat revokes the grant even if public GETs still work.
func notifyManager(message string) error {
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return errHold
	}
	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: socket, Net: "unixgram"})
	if err != nil {
		return errHold
	}
	defer func() { _ = conn.Close() }()
	if conn.SetWriteDeadline(time.Now().Add(time.Second)) != nil {
		return errHold
	}
	_, err = conn.Write([]byte(message))
	return err
}

func windowMain(args []string) error {
	owner, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || os.Getuid() == 0 || os.Getuid() != os.Geteuid() || !filepath.IsAbs(owner.HomeDir) {
		return errHold
	}
	w := window{home: owner.HomeDir, notify: notifyManager, release: binaryHash(), now: clock, log: slog.New(slog.NewJSONHandler(os.Stdout, nil)),
		bars: broker.CryptoShadowGuard.ReadHeadlessBars, daily: broker.CryptoShadowGuard.ReadBTCDaily,
		wait: func(ctx context.Context) {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}}
	if args[0] == "--window-run" || args[0] == "--window-inspect" || args[0] == "--window-cancel" {
		if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
			return errHold
		}
		w.api, err = manualAPI(os.Stdin)
		_ = os.Stdin.Close()
		if err != nil {
			return errHold
		}
		w.api.rt = fixedMarketPaper{}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return w.command(ctx, args)
}

func (w *window) command(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errHold
	}
	root := filepath.Join(w.home, ".gelt-brk150-paper")
	lock, err := openPrivateDir(root)
	if err != nil {
		return errHold
	}
	defer func() { _ = lock.dir.Close() }()
	action := args[0]
	if action == "--window-run" || action == "--window-init" || action == "--window-prepare" {
		if unix.Flock(int(lock.dir.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
			return errHold
		}
	}
	w.j.Dir = filepath.Join(root, "inventory")
	if action == "--window-init" && len(args) == 2 && validID(args[1]) {
		w.j.Account = args[1]
		if os.Mkdir(w.j.Dir, 0700) != nil || lock.dir.Sync() != nil {
			return errHold
		}
		return w.j.Init()
	}
	if action == "--window-prepare" && len(args) == 3 && validID(args[1]) && len(w.release) == 64 && args[2] == w.release {
		w.j.Account = args[1]
		if _, err := w.j.Read(1); err != nil {
			return errHold
		}
		start := w.now()
		if start.UTC.IsZero() || start.Boot <= 0 || start.Epoch == "" {
			return errHold
		}
		run := marketRun{args[1], w.release, marketRoute, start, start.UTC.Add(windowDay)}
		slot := run.End.Format(time.DateOnly)
		dir := filepath.Join(root, slot)
		if os.Mkdir(dir, 0700) != nil {
			return errHold
		}
		s, err := openPrivateDir(dir)
		if err != nil {
			return errHold
		}
		defer func() { _ = s.dir.Close() }()
		if s.once("market-run", encoded(run)) != nil {
			return errHold
		}
		w.log.Info("window prepared", "slot", slot, "expires", run.End, "approval", digest(encoded(run)))
		return nil
	}
	w.slot = args[1]
	if _, err := time.Parse(time.DateOnly, w.slot); err != nil {
		return errHold
	}
	dir := filepath.Join(root, w.slot)
	if _, err := os.Lstat(dir); err != nil {
		return errHold
	}
	w.s, err = openPrivateDir(dir)
	if err != nil {
		return errHold
	}
	defer func() { _ = w.s.dir.Close() }()
	if action == "--window-stop" && len(args) == 2 {
		return w.s.stop()
	}
	if len(args) < 3 {
		return errHold
	}
	w.pin = args[2]
	raw := w.s.read("market-run")
	if json.Unmarshal(raw, &w.run) != nil || digest(raw) != w.pin || digest(encoded(w.run)) != w.pin || w.run.Release != w.release || len(w.release) != 64 || w.run.Route != marketRoute || !validID(w.run.Account) || !w.run.End.Equal(w.run.Start.UTC.Add(windowDay)) || w.run.End.Format(time.DateOnly) != w.slot {
		return errHold
	}
	w.j.Account = w.run.Account
	switch {
	case action == "--window-run" && len(args) == 3:
		return w.supervise(ctx)
	case action == "--window-inspect" && len(args) == 3, action == "--window-cancel" && len(args) == 4 && validID(args[3]):
		bounded, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		if _, err := w.api.checkedAccount(bounded, w.run.Account, false); err != nil {
			return errHold
		}
		p, pe := w.position(bounded)
		id := ""
		if len(args) == 4 {
			id = args[3]
		}
		status, err := w.reconcile(bounded, id)
		w.log.Info("inspection", "status", status, "broker", string(w.s.read("broker")), "position_checked", pe == nil, "btc_billionths", p.Total, "available_billionths", p.Available, "cancel_requested", id != "")
		if w.s.absent("intent") && id == "" {
			return pe
		}
		return err
	}
	return errHold
}

func (w *window) operator() paperOperator {
	return paperOperator{market: &marketBinding{run: w.run, client: w.j.ClientID(w.slot), inventory: w.acquire}, approval: w.pin, release: w.release, api: w.api, now: w.checked}
}

// A worker can detect supervision loss but cannot refresh its own heartbeat.
func (w *window) check(poll bool) (instant, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := w.now()
	start := w.run.Start
	switch {
	case w.fault != "":
	case at.Epoch != start.Epoch || at.UTC.Before(w.previous.UTC) || at.Boot < w.previous.Boot || at.Boot < start.Boot || at.UTC.Before(start.UTC) || (at.UTC.Sub(start.UTC)-time.Duration(at.Boot-start.Boot)).Abs() > time.Second:
		w.fault = "clock fault"
	case remainingWindow(start, w.run.End, at) <= 0:
		w.fault = "expired"
	case !w.s.absent("stop"):
		w.fault = "stopped"
	case w.workerPulse != 0 && at.Boot-w.workerPulse > int64(150*time.Second):
		w.fault = "worker timeout"
	case w.pulse != 0 && at.Boot-w.pulse > int64(10*time.Second):
		w.fault = "supervision lost"
	}
	if poll {
		w.pulse = at.Boot
	}
	w.previous = at
	return at, w.fault
}
func (w *window) checked() instant {
	t, reason := w.check(false)
	if reason != "" {
		return instant{}
	}
	return t
}

type summary struct {
	Approval, State, Decision, Signal, Phase, BrokerStatus, PostHash, InventoryHash string
	Started, Ended, LastSample, Expires                                             time.Time
	BTC, ETH, BTCGaps, ETHGaps, Pairs, Gaps, Streak, GETs, Decisions, Lookups       int
	Phases                                                                          map[string]int
	Unresolved                                                                      bool
}
type progress struct {
	summary
	Next time.Time
	Last instant
}

func (w *window) save(p progress) error {
	data := encoded(p)
	return w.publish("progress", append([]byte(digest(data)), data...))
}
func (w *window) publish(name string, data []byte) error {
	// Atomic checkpoint. A crash before publication leaves the preceding
	// checkpoint and the independent immutable claim/intent intact.
	f, err := os.CreateTemp(w.s.dir.Name(), ".progress-*")
	if err != nil {
		return errHold
	}
	_, we := f.Write(data)
	se := f.Sync()
	ce := f.Close()
	if we != nil || se != nil || ce != nil {
		return errHold
	}
	flags := uint(0)
	if name == "terminal" {
		flags = unix.RENAME_NOREPLACE
	}
	fd := int(w.s.dir.Fd())
	if unix.Renameat2(fd, filepath.Base(f.Name()), fd, name, flags) != nil || w.s.dir.Sync() != nil {
		return errHold
	}
	return nil
}
func (w *window) restore() (progress, error) {
	p := progress{}
	if w.s.absent("progress") {
		if !w.s.absent("market-signal") || !w.s.absent("intent") || !w.s.absent("seed") {
			return p, errHold
		}
		p.Approval = w.pin
		p.Expires = w.run.End
		p.Started = w.now().UTC
		p.Next = sampling.First(w.run.Start.UTC)
		p.Phases = map[string]int{}
		p.Decision = "NO_DECISION"
		p.BrokerStatus = "unknown"
		p.Phase = "none"
		if w.save(p) != nil {
			return p, errHold
		}
	} else {
		raw := w.s.read("progress")
		if len(raw) <= 64 || digest(raw[64:]) != string(raw[:64]) || json.Unmarshal(raw[64:], &p) != nil || p.Approval != w.pin || p.Phases == nil {
			return p, errHold
		}
	}
	if !w.s.absent("market-signal") && p.Decisions == 0 {
		p.Decision = "unknown"
		p.Decisions = 1
		p.Unresolved = true
		for _, file := range []string{"intent", "no-order"} {
			var intent marketIntent
			raw := w.s.read(file)
			if json.Unmarshal(raw, &intent) == nil && digest(raw) == string(w.s.read("breakout")) && intent.Signal == string(w.s.read("market-signal")) {
				p.Decision = intent.Decision
				if file == "no-order" {
					p.Phase = "no_order"
					p.Unresolved = false
					p.Phases[p.Phase]++
				}
			}
		}
	}
	w.previous = p.Last
	return p, nil
}

func (w *window) supervise(parent context.Context) error {
	if !w.s.absent("terminal") {
		return errHold
	}
	p, err := w.restore()
	if err != nil {
		_ = w.s.stop()
		return errHold
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	_, reason := w.check(true)
	if w.notify != nil && w.notify("READY=1") != nil {
		reason = "supervision lost"
	}
	done := make(chan error, 1)
	if reason == "" {
		go func() { done <- w.work(ctx, &p) }()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for reason == "" {
			select {
			case <-ticker.C:
				if w.notify != nil && w.notify("WATCHDOG=1") != nil {
					reason = "supervision lost"
					break
				}
				_, reason = w.check(true)
			case <-parent.Done():
				reason = "stopped"
			case err = <-done:
				_, reason = w.check(true)
				if reason == "" {
					reason = "worker stopped"
				}
				done = nil
			}
		}
	} else {
		done = nil
	}
	cancel()
	w.log.Info("supervisor stopped", "reason", reason)
	// Use a separate open description so the worker's final grant and
	// supervisor Stop cannot share (and inadvertently unlock) one flock.
	control, openErr := openPrivateDir(w.s.dir.Name())
	stopFailed := openErr != nil
	if !stopFailed {
		stopFailed = control.stop() != nil
		_ = control.dir.Close()
	}
	if done != nil {
		select {
		case err = <-done:
		case <-time.After(12 * time.Second):
			w.log.Error("drain timeout")
			return errHold
		}
	}
	w.log.Info("worker drained")
	if err != nil || stopFailed {
		reason = "persistence failure"
	}
	if !w.s.absent("intent") && p.Phase != "settled" {
		drain, stop := context.WithTimeout(context.Background(), 10*time.Second)
		w.lookup(drain, &p)
		stop()
	}
	p.State = reason
	p.Ended = w.now().UTC
	p.Signal = string(w.s.read("market-signal"))
	if b := w.s.read("post-outcome"); len(b) > 0 {
		p.PostHash = digest(b)
	}
	if st, e := w.j.Read(1); e == nil {
		p.InventoryHash = digest(encoded(st))
		if st.Conflict {
			p.Unresolved = true
		}
		for _, o := range st.Orders {
			if !o.Settled {
				p.Unresolved = true
			}
		}
	} else {
		p.Unresolved = true
	}
	body := encoded(p.summary)
	if w.publish("terminal", body) != nil {
		return errHold
	}
	w.log.Info("terminal", "receipt", p.summary, "sha256", digest(body))
	if reason != "expired" && reason != "stopped" {
		return errHold
	}
	return err
}

func (w *window) lookup(ctx context.Context, p *progress) {
	p.Lookups++
	status, err := w.reconcile(ctx, "")
	p.BrokerStatus = status
	p.Unresolved = err != nil
	p.Phase = "unresolved"
	if err == nil {
		p.Phase = "settled"
	}
	p.Phases[p.Phase]++
}

func (w *window) work(ctx context.Context, p *progress) error {
	var retry time.Time
	for ctx.Err() == nil {
		now := w.checked()
		if now.UTC.IsZero() {
			return nil
		}
		w.mu.Lock()
		w.workerPulse = now.Boot
		w.mu.Unlock()
		dirty := false
		if sampling.Due(now.UTC, p.Next, false) && w.run.End.Sub(now.UTC) > 30*time.Second {
			slot := p.Next.Add(-30 * time.Second)
			p.Next = p.Next.Add(5 * time.Minute)
			// Commit the cursor before I/O. Never replay an interrupted slot.
			p.Last = now
			if w.save(*p) != nil {
				return errHold
			}
			w.sample(ctx, p, slot, now)
			dirty = true
		}
		if !w.s.absent("intent") && p.Phase != "settled" && !now.UTC.Before(retry) && ctx.Err() == nil {
			bounded, cancel := context.WithTimeout(ctx, 35*time.Second)
			w.lookup(bounded, p)
			cancel()
			retry = now.UTC.Add(time.Minute)
			dirty = true
		}
		if dirty {
			p.Last, _ = w.check(false)
			if w.save(*p) != nil {
				return errHold
			}
		}
		if !p.Next.After(now.UTC) && w.run.End.Sub(now.UTC) > 30*time.Second {
			continue
		}
		w.wait(ctx)
	}
	return nil
}

func (w *window) sample(parent context.Context, p *progress, slot time.Time, start instant) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	guard := broker.CryptoShadowGuard{Now: func() time.Time { return w.checked().UTC }, Check: func() error {
		at := w.checked()
		if ctx.Err() != nil || at.UTC.IsZero() || at.UTC.Before(slot.Add(30*time.Second)) || !at.UTC.Before(slot.Add(120*time.Second)) || at.Boot-start.Boot >= int64(25*time.Second) {
			return errHold
		}
		p.GETs++
		return nil
	}}
	previous := start.UTC
	var receipts [2]time.Time
	gap := ""
	for i, symbol := range []string{"BTC/USD", "ETH/USD"} {
		reason := "missed slot"
		if start.UTC.Before(slot.Add(120 * time.Second)) {
			before := p.GETs
			bars, err := w.bars(guard, ctx, symbol)
			at := w.checked()
			reason = sampling.Validate(bars, err, p.GETs == before+1, ctx.Err() != nil || at.UTC.IsZero() || at.Boot-start.Boot >= int64(25*time.Second), at.UTC, previous, slot, symbol)
			if reason == "" {
				receipts[i] = bars.Receipts[0]
				previous = bars.AsOf
				if i == 0 {
					p.BTC++
				} else {
					p.ETH++
				}
				continue
			}
		}
		if i == 0 {
			p.BTCGaps++
		} else {
			p.ETHGaps++
		}
		if gap == "" {
			gap = symbol
			p.Gaps++
			p.Streak++
			w.log.Warn("sample gap", "slot", slot, "pair", symbol, "reason", reason, "gaps", p.Gaps, "streak", p.Streak)
		}
	}
	if gap == "" {
		at := w.checked()
		if at.UTC.IsZero() {
			return
		}
		p.LastSample = at.UTC
		p.Pairs++
		p.Streak = 0
		w.log.Info("pair accepted", "slot", slot, "btc_received", receipts[0], "eth_received", receipts[1], "pairs", p.Pairs, "get_admissions", p.GETs)
	}
	target := w.run.End.Truncate(windowDay)
	if slot.Before(target) && w.s.absent("seed") && start.UTC.Before(slot.Add(120*time.Second)) {
		seed, err := w.daily(guard, ctx, target.Add(-windowDay), 150)
		at := w.checked()
		if err == nil && ctx.Err() == nil && !at.UTC.IsZero() && at.UTC.Before(target) && seed.ValidTiming() && len(seed.Closes) == 150 && seed.End.Equal(target.Add(-windowDay)) && !seed.AsOf.After(at.UTC) {
			data := encoded(frozenSeed{seed, at})
			if w.s.once("seed", append([]byte(digest(data)), data...)) != nil {
				_ = w.s.stop()
			}
		} else {
			w.log.Warn("daily gap", "slot", slot)
		}
	}
	if !slot.Equal(target) || !w.s.absent("market-signal") || !w.s.absent("intent") {
		return
	}
	var seed frozenSeed
	op := w.operator()
	op.daily = func(context.Context) (dailyInput, error) {
		raw := w.s.read("seed")
		if len(raw) <= 64 || digest(raw[64:]) != string(raw[:64]) || json.Unmarshal(raw[64:], &seed) != nil || !start.UTC.Before(target.Add(120*time.Second)) {
			return dailyInput{}, errHold
		}
		signal, err := w.daily(guard, ctx, target, 1)
		if err != nil || ctx.Err() != nil {
			return dailyInput{}, errHold
		}
		return dailyInput{seed.Data, signal, seed.At, w.checked()}, nil
	}
	bounded, stop := context.WithTimeout(parent, 75*time.Second)
	defer stop()
	result, err := op.marketStep(bounded, w.s)
	p.Decision = result.Decision
	if p.Decision == "" {
		p.Decision = "NO_DECISION"
	}
	p.Phase = result.Phase
	p.Phases[result.Phase]++
	p.Unresolved = result.Hold
	if p.Decision == "LONG" || p.Decision == "CASH" {
		p.Decisions++
	}
	w.log.Info("BRK150", "decision", p.Decision, "phase", p.Phase, "model_enabled", false, "eth_observation_only", true)
	if err == errOutcomeUnavailable {
		_ = w.s.stop()
	}
}

type frozenSeed struct {
	Data broker.BTCDaily
	At   instant
}
