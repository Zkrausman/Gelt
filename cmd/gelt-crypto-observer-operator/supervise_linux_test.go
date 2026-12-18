package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var sampleFrom = time.Date(2026, 12, 18, 13, 58, 0, 0, time.UTC)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func write(t *testing.T, name string, raw []byte, mode os.FileMode) {
	t.Helper()
	must(t, os.WriteFile(name, raw, mode))
	must(t, os.Chmod(name, mode))
}
func encoded(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return b
}
func localFiles(t *testing.T) files {
	t.Helper()
	f := files{root: t.TempDir(), admin: localID(os.Geteuid())}
	for name, mode := range map[string]os.FileMode{inboxDir: 0700, outputDir: 0710, stopDir: 0755, ledgerDir: 0700, privateDir: 0755} {
		must(t, os.MkdirAll(f.path(name), 0700))
		must(t, os.Chmod(f.path(name), mode))
	}
	return f
}

func fixtureApproval() approval {
	return approval{
		Version: "gelt-crypto-observer/v1", Authority: authority, Revision: revision, Binary: strings.Repeat("d", 64),
		Service: serviceSHA, Timer: timerSHA, Mode: "paper", Base: "https://paper-api.alpaca.markets",
		Account: "11111111-2222-4333-8444-555555555555", Equity: "100.65", From: sampleFrom, Until: sampleFrom.Add(24 * time.Hour),
		Month: "2026-12", Evidence: strings.Repeat("e", 64), Supervised: true, Free: true, Exclusive: true, Clear: true, Prior: 3135, External: "unknown",
	}
}
func syntheticSigner(c string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("gelt-observer-session/v1\n" + strings.Repeat(c, 43)))
	return ed25519.NewKeyFromSeed(seed[:])
}

func (f *mockManager) signed(i intent) []byte {
	g := grant{i, min(i.Issued+5000, i.From+startCutoff)}
	key, prefix := syntheticSigner("b"), startContext
	switch f.fault {
	case "unsigned":
		return encoded(f.t, i)
	case "other-owner":
		key = syntheticSigner("a")
	case "operation":
		prefix = "gelt-observer-stop/v1\n"
	case "session-expired":
		g.Expires = i.Issued + 1
	}
	sig := ed25519.Sign(key, append([]byte(prefix), encoded(f.t, g)...))
	switch f.fault {
	case "signature":
		sig[30] ^= 1
	case "changed-issue":
		g.Issued++
	case "changed-window":
		g.From += 300000
		g.Until += 300000
	}
	return encoded(f.t, signedStart{g, base64.RawURLEncoding.EncodeToString(sig)})
}

func fixtureMandate(t *testing.T, a approval) mandate {
	return mandate{Version: "gelt-observer-operator/v1", window: window{strings.Repeat("x", 43), a.From.UnixMilli(), a.Until.UnixMilli()},
		Owner: 1001, Group: 1001, Service: 1002, ServiceGroup: 1002, Operator: strings.Repeat("f", 64), Signer: hex.EncodeToString(syntheticSigner("b").Public().(ed25519.PublicKey)),
		Observer: a.Binary, Approval: digest(encoded(t, a)), Evidence: a.Evidence, Checked: a.From.UnixMilli(), Local: usage{1, 3135, 0},
		Gates: gates{true, true, true, true, true, true, true, true, true}}
}

type mockManager struct {
	t                                            *testing.T
	c                                            *custody
	at                                           time.Time
	fault                                        string
	starts, markers, forced, drains, inspections int
	issued, stopped                              bool
}

func testOperator(t *testing.T, fault string) (*supervisor, *mockManager) {
	t.Helper()
	f := localFiles(t)
	m := fixtureMandate(t, fixtureApproval())
	m.Owner = f.admin
	m.Group = localID(os.Getegid())
	c := &custody{files: f, m: m}
	for i, d := range []string{inboxDir, outputDir, stopDir, ledgerDir} {
		fi, err := os.Lstat(f.path(d))
		must(t, err)
		c.dirs[i] = identity(fi).id
	}
	sim := &mockManager{t: t, c: c, at: sampleFrom.Add(120 * time.Second), fault: fault}
	op := &supervisor{custody: c, machine: sim, now: func() time.Time { return sim.at }, pause: sim.advance}
	return op, sim
}

func (f *mockManager) report(s snapshot) error {
	// Keep the full controlled day CPU-bound. All other cases and
	// the first live and final receipts exercise durable publication.
	if f.fault == "expiry" && s.State == active && f.inspections > 3 {
		return nil
	}
	return f.c.put("snapshot.json", s, true)
}

func (f *mockManager) post(name string, i intent) {
	b := encoded(f.t, i)
	if strings.HasPrefix(name, "start.") {
		b = f.signed(i)
	}
	write(f.t, f.c.path(inboxDir+"/"+name), b, 0600)
}
func (f *mockManager) advance(ctx context.Context, d time.Duration) {
	f.at = f.at.Add(d)
	if ctx.Err() != nil {
		return
	}
	i := intent{f.c.m.window, f.at.UnixMilli()}
	if !f.issued {
		f.issued = true
		switch f.fault {
		case "wrong-run":
			i.Run = strings.Repeat("z", 43)
		case "equal-cutoff":
			f.at = time.UnixMilli(i.From + 125000)
			i.Issued = f.at.UnixMilli()
		case "equal-expiry":
			i.Issued -= 5000
		case "stale":
			i.Issued -= 5001
		case "future":
			i.Issued += 1
		case "early-veto":
			f.post("stop.request", i)
		}
		f.post("start.request", i)
		if f.fault == "reserved" {
			return
		}
		if f.fault == "pending" {
			f.post("start.request.pending", i)
			return
		}
		if f.fault == "different" {
			i.Issued--
		}
		f.post("start.request.committed", i)
		return
	}
	if f.starts == 0 || f.stopped {
		return
	}
	if f.fault == "expiry" {
		// Traverse the entire fixed window with a controlled clock. The last
		// step lands on the original exclusive cutoff, not 24h from Start.
		end := time.UnixMilli(i.Until)
		f.at = f.at.Add(10 * time.Second)
		if !f.at.Before(end) {
			f.at = end
			f.stopped = true
		}
		return
	}
	if f.fault == "changed-watch" || f.fault == "lost-supervision" || f.fault == "changed-file" {
		return
	}
	if f.fault == "bad-stop" {
		write(f.t, f.c.path(inboxDir+"/stop.request"), []byte("{"), 0600)
		return
	}
	if f.fault == "late" {
		i.Issued = f.at.UnixMilli()
		f.at = f.at.Add(31 * time.Second)
	}
	f.post("stop.request", i)
}
func lifecycle(name string, on bool) unit {
	u := unit{"Id": name, "ActiveState": "inactive", "SubState": "dead", "Result": "success", "Job": "", "MainPID": "0", "ControlPID": "0", "ExecMainStatus": "0"}
	if !on {
		return u
	}
	u["ActiveState"] = active
	u["InvocationID"] = strings.Repeat("1", 32)
	if name == timer {
		u["SubState"] = "waiting"
		u["NextElapseUSecRealtime"] = "Fri 2026-12-18 14:00:30 UTC"
	} else {
		u["SubState"] = "running"
		u["MainPID"] = "123"
		u["ExecMainStartTimestampMonotonic"] = "87"
		u["ControlGroup"] = "/system.slice/" + watch
	}
	return u
}

func (f *mockManager) trusted() bool { return f.fault != "bad-gates" }
func (f *mockManager) healthy() bool {
	return f.fault != "bad-gates" && (f.fault != "lost-supervision" || f.inspections < 3)
}
func (f *mockManager) show(context.Context) (units, error) {
	on := f.starts == 1 && !f.stopped
	u := units{lifecycle(timer, on), lifecycle(service, false), lifecycle(watch, on)}
	if f.starts == 0 && f.fault == "busy" {
		u.job["Job"] = "42"
	}
	if on && f.fault == "wrong-tick" {
		u.timer["NextElapseUSecRealtime"] = "Fri 2026-12-18 14:05:30 UTC"
	}
	if on && f.fault == "changed-watch" && f.inspections >= 3 {
		u.watch["InvocationID"] = strings.Repeat("2", 32)
	}
	if f.stopped {
		f.drains++
		if f.drains == 3 && f.fault == "late-request-swap" {
			f.replaceStop()
		}
		if f.drains == 2 && strings.HasPrefix(f.fault, "regress-") {
			if f.fault != "regress-timer" {
				u.watch = lifecycle(watch, true)
			}
			if f.fault != "regress-watch" {
				u.timer = lifecycle(timer, true)
			}
		}
		if f.drains == 1 {
			switch f.fault {
			case "transient-id":
				u.watch = lifecycle(watch, true)
				u.watch["InvocationID"] = strings.Repeat("2", 32)
			case "transient-oneshot":
				u.job["ActiveState"] = "activating"
				u.job["InvocationID"] = strings.Repeat("3", 32)
			case "transient-stamp":
				u.watch = lifecycle(watch, true)
				u.watch["ExecMainStartTimestampMonotonic"] = "423"
			case "transient-pid":
				u.watch = lifecycle(watch, true)
				u.watch["MainPID"] = "712"
			case "transient-failed":
				u.job["ActiveState"] = "failed"
				u.job["Result"] = "exit-code"
			case "transient-exit":
				u.job["ExecMainStatus"] = "1"
			case "transient-job":
				u.timer["Job"] = "42"
			case "normal-drain", "regress-watch", "regress-timer", "regress-both":
				u.watch = lifecycle(watch, true)
				u.watch["ActiveState"] = "deactivating"
				u.watch["SubState"] = "stop-sigterm"
				u.watch["Job"] = "42"
			}
		}
		switch f.fault {
		case "pending-job":
			u.timer["Job"] = "1"
		case "pid":
			u.job["MainPID"] = "42"
		case "exit":
			u.job["ExecMainStatus"] = "1"
		case "reactivation":
			u.watch["InvocationID"] = strings.Repeat("2", 32)
		case "manager-error":
			return units{}, errEvidence
		case "last-query":
			if f.drains == 3 {
				return units{}, errEvidence
			}
		}
	}
	return u, nil
}
func (f *mockManager) replaceStop() {
	name := f.c.path(inboxDir + "/stop.request")
	i, err := f.c.intent("stop.request")
	must(f.t, err)
	if i == nil {
		f.t.Fatal("original request missing")
	}
	must(f.t, os.Rename(name, name+".prior"))
	if f.fault != "remove-request" {
		f.post("stop.request", *i)
	}
}
func (f *mockManager) inspect(_ context.Context, state string) (inspection, error) {
	if state == terminal {
		switch f.fault {
		case "substitute-request", "remove-request":
			f.replaceStop()
		case "substitute-marker":
			name := f.c.path(stopDir + "/STOP")
			must(f.t, os.Rename(name, name+".prior"))
			must(f.t, os.Mkdir(name, 0700))
			must(f.t, os.Remove(name+".prior"))
		}
	}
	f.inspections++
	if f.inspections == 2 && (f.fault == "session-expired" || f.fault == "equal-consume") {
		f.at = f.at.Add(time.Millisecond)
	}
	if f.fault == "incomplete" || f.fault == "latch" && state == terminal {
		return inspection{}, errEvidence
	}
	if f.fault == "raced-veto" && f.inspections == 2 {
		f.post("stop.request", intent{f.c.m.window, f.at.UnixMilli()})
	}
	if f.fault == "spent" && state == active {
		return inspection{}, errEvidence
	}
	v := inspection{Approval: f.c.m.Approval, Permit: strings.Repeat("c", 64), State: state, File: "12/34", At: f.at.UnixMilli(), Data: projection{Slots: []int64{}}}
	if f.fault == "changed-file" && state == active {
		v.File = "56/78"
	}
	return v, nil
}
func (f *mockManager) launch(context.Context) error {
	f.starts++
	if missing(f.c.path(outputDir + "/start.claimed")) {
		f.t.Fatal("unclaimed start")
	}
	if f.fault == "ambiguous" {
		return errEvidence
	}
	return nil
}
func (f *mockManager) veto(_ context.Context, unsafe bool) error {
	f.markers++
	if f.fault == "marker" {
		return errEvidence
	}
	name := "STOP"
	if unsafe {
		name = "STOP_ONLY"
	}
	if f.fault != "stuck" {
		f.stopped = true
	}
	return os.Mkdir(f.c.path(stopDir+"/"+name), 0700)
}
func (f *mockManager) force(context.Context) error { f.forced++; f.stopped = true; return nil }
func (f *mockManager) empty() bool {
	return !f.stopped || (f.fault != "survivor" && (f.fault != "transient-cgroup" || f.drains != 1))
}
func (f *mockManager) journal(_ context.Context, id string, since int64) bool {
	return validInvocation(id) && since > 0 && f.fault != "journal"
}

func TestOwnerOneShot(t *testing.T) {
	for _, reason := range []string{emergency, expiry} {
		t.Run(reason, func(t *testing.T) {
			op, sim := testOperator(t, reason)
			must(t, op.run(t.Context()))
			raw, err := os.ReadFile(op.path(outputDir + "/snapshot.json"))
			must(t, err)
			var v snapshot
			if !canonical(raw, &v) || v.State != terminal || v.Stop == nil || v.Stop.Reason != reason || v.Stop.Triggered < op.claimed.Issued || v.Stop.Triggered > v.Stop.Verified || !v.Stop.Locked || !v.Stop.Killed ||
				v.Budget == nil || v.Budget.Run != (usage{}) || v.Budget.Local.Settled != 3135 || v.Budget.LocalAsOf != op.m.Checked || v.Evidence.Count != 0 ||
				sim.starts != 1 || sim.forced != 0 || sim.drains < 3 {
				t.Fatal("missing actual drain evidence")
			}
			if reason == expiry && (sim.markers != 0 || v.Stop.Triggered != op.m.Until || v.Stop.Verified < op.m.Until || v.Stop.Verified > op.m.Until+30000) {
				t.Fatal("expiry not independent")
			}
			if reason == emergency {
				original, err := op.stop()
				if err != nil || original == nil || original.Issued != v.Stop.Triggered || sim.markers != 1 || v.Stop.Verified >= op.m.Until {
					t.Fatal("emergency request")
				}
			}
			if !errors.Is(op.run(t.Context()), errEvidence) || sim.starts != 1 {
				t.Fatal("rearm")
			}
		})
	}
}

func TestNoStartWithoutAuthority(t *testing.T) {
	for _, fault := range []string{"bad-gates", "incomplete", "busy", "wrong-run", "reserved", "pending", "different", "stale", "future", "early-veto", "raced-veto", "lost-process"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			if fault == "lost-process" {
				must(t, op.put("armed", op.m.window, false))
			}
			if op.run(t.Context()) == nil || sim.starts != 0 || sim.forced != 0 || sim.markers != 0 {
				t.Fatal("effect before authority")
			}
		})
	}
}

func TestNeverConvertUncertaintyToStopProof(t *testing.T) {
	for _, fault := range []string{"ambiguous", "bad-stop", "wrong-tick", "marker", "pending-job", "pid", "exit", "manager-error", "last-query", "reactivation", "stuck", "survivor", "journal", "latch", "changed-watch", "changed-file", "lost-supervision", "spent", "late"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			if op.run(t.Context()) == nil || sim.starts != 1 || sim.markers > 1 || sim.forced > 1 {
				t.Fatal("unearned proof or repeated effect")
			}
			raw, err := os.ReadFile(filepath.Join(op.root, outputDir, "snapshot.json"))
			must(t, err)
			var v snapshot
			if !canonical(raw, &v) || v.State == terminal || v.Stop != nil {
				t.Fatal("reported clean stop")
			}
		})
	}
}

func TestUncertainFinalQueryEscalatesOnce(t *testing.T) {
	op, sim := testOperator(t, "last-query")
	if op.run(t.Context()) == nil || sim.forced != 1 || sim.markers != 1 {
		t.Fatal("lost manager must escalate")
	}
}

func TestInvalidAndChangedEffectiveUnits(t *testing.T) {
	var bodies []string
	for _, name := range []string{timer, service, watch} {
		raw := "Id=" + name + "\nFragmentPath=" + unitDir + name + "\nLoadState=loaded\nActiveState=inactive\nSubState=dead\nJob=\nResult=success\nDropInPaths=\nUnitFileState=static\nNeedDaemonReload=no\nInvocationID=\n"
		if name != watch {
			raw += "After=time-sync.target " + watch + "\nBindsTo=" + watch + "\n"
		}
		if name != timer {
			raw += "MainPID=0\nControlPID=0\nExecMainStatus=0\nNRestarts=0\nControlGroup=\nExecMainStartTimestampMonotonic=0\n"
		}
		bodies = append(bodies, strings.TrimSuffix(raw, "\n"))
	}
	wire := strings.Join(bodies, "\n\n")
	v, err := parseUnits([]byte(wire))
	must(t, err)
	if !v.idle() {
		t.Fatal("expected inactive manager")
	}
	for _, pair := range [][2]string{{"DropInPaths=", "DropInPaths=changed.conf"}, {"NeedDaemonReload=no", "NeedDaemonReload=yes"},
		{"UnitFileState=static", "UnitFileState=enabled"}, {"BindsTo=", "Other="}, {"Job=\n", ""}, {"NRestarts=0", "NRestarts=1"},
		{"Id=" + timer, "Id=" + service}, {"LoadState=loaded", "LoadState=masked"}, {"After=", "Unknown="}, {"Id=" + watch, "Id=" + watch + "\nId=" + watch}} {
		if _, err := parseUnits([]byte(strings.Replace(wire, pair[0], pair[1], 1))); err == nil {
			t.Fatalf("accepted invalid %s", pair[0])
		}
	}
}

func TestUntrustedStartNeverLaunches(t *testing.T) {
	for _, fault := range []string{"unsigned", "other-owner", "operation", "signature", "changed-issue", "changed-window", "equal-expiry", "equal-cutoff", "equal-consume", "session-expired"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			if fault == "equal-consume" {
				sim.at = time.UnixMilli(op.m.From + 124749)
			}
			if op.run(t.Context()) == nil || sim.starts != 0 || !missing(op.path(outputDir+"/start.claimed")) {
				t.Fatal("unauthenticated or expired request reached the timer")
			}
		})
	}
}
func TestReaderWaitsForRealStartPublication(t *testing.T) {
	op, sim := testOperator(t, emergency)
	x := intent{op.m.window, sim.at.UnixMilli()}
	write(t, op.path(inboxDir+"/start.request"), nil, 0600)
	for _, pending := range []bool{false, true} {
		if pending {
			sim.post("start.request", x)
			write(t, op.path(inboxDir+"/start.request.pending"), nil, 0600)
		}
		if got, err := op.start(); err != nil || got != nil {
			t.Fatal("partial publication is neither committed nor malformed")
		}
	}
	must(t, os.Remove(op.path(inboxDir+"/start.request.pending")))
	x.Issued = op.m.From + 125000
	sim.post("start.request", x)
	sim.post("start.request.committed", x)
	if got, _ := op.start(); got != nil {
		t.Fatal("Go accepted a request beyond the browser cutoff")
	}
}

type raced struct {
	*mockManager
	faultAt       int
	queries       int
	overlap, once bool
}

func (r *raced) healthy() bool {
	return ((r.fault != "startup-detached" && r.fault != "startup-detached-bad-stop") || r.queries == 0) &&
		(r.fault != "active-detached-bad-stop" || r.inspections < 3) && r.mockManager.healthy()
}

func (r *raced) show(ctx context.Context) (units, error) {
	if r.starts != 0 && !r.stopped {
		r.queries++
		if r.faultAt == r.queries {
			switch r.fault {
			case "lost-query-stop":
				r.post("stop.request", intent{r.c.m.window, r.at.UnixMilli()})
				return units{}, errEvidence
			case "lost-query-expiry":
				r.at = time.UnixMilli(r.c.m.Until)
				return units{}, errEvidence
			case "off-schedule-id", "off-schedule-stamp", "off-schedule-both":
				v, err := r.mockManager.show(ctx)
				r.post("stop.request", intent{r.c.m.window, r.at.UnixMilli()})
				if r.fault != "off-schedule-stamp" {
					v.job["InvocationID"] = strings.Repeat("a", 32)
				}
				if r.fault != "off-schedule-id" {
					v.job["ExecMainStartTimestampMonotonic"] = "4242"
				}
				return v, err
			case "live-exit", "live-control", "live-stamp", "live-zero-stamp":
				r.post("stop.request", intent{r.c.m.window, r.at.UnixMilli()})
				v, e := r.mockManager.show(ctx)
				switch r.fault {
				case "live-exit":
					v.watch["ExecMainStatus"] = "1"
				case "live-control":
					v.watch["ControlPID"] = "712"
				case "live-stamp":
					v.watch["ExecMainStartTimestampMonotonic"] = "713"
				case "live-zero-stamp":
					v.watch["ExecMainStartTimestampMonotonic"] = "0"
				}
				return v, e
			case "startup-detached-bad-stop":
				v, e := r.mockManager.show(ctx)
				v.timer = lifecycle(timer, false)
				v.timer["Job"] = "31"
				write(r.t, r.c.path(inboxDir+"/stop.request"), []byte("{"), 0600)
				return v, e
			case "startup-show-error":
				return units{}, errEvidence
			case "startup-failed", "startup-tick", "startup-changed-pid", "startup-normal", "startup-queued",
				"startup-queued-pid", "startup-queued-control", "startup-queued-id", "startup-queued-timer", "startup-queued-stamp",
				"startup-live-control", "startup-live-stamp", "startup-veto", "startup-detached":
				v, e := r.mockManager.show(ctx)
				switch r.fault {
				case "startup-failed":
					v.job["ActiveState"] = "failed"
					v.job["Result"] = "exit-code"
				case "startup-tick":
					v.timer["NextElapseUSecRealtime"] = "Fri 2026-12-18 14:05:30 UTC"
				case "startup-live-control":
					v.watch["ControlPID"] = "712"
				case "startup-live-stamp":
					v.watch["ExecMainStartTimestampMonotonic"] = "0"
				case "startup-queued", "startup-queued-pid", "startup-queued-control", "startup-queued-id", "startup-queued-timer", "startup-queued-stamp", "startup-veto", "startup-detached":
					v.timer = lifecycle(timer, false)
					v.watch = lifecycle(watch, false)
					v.timer["Job"] = "31"
					v.watch["Job"] = "32"
					switch r.fault {
					case "startup-queued-pid":
						v.watch["MainPID"] = "712"
					case "startup-queued-control":
						v.watch["ControlPID"] = "713"
					case "startup-queued-id":
						v.watch["InvocationID"] = strings.Repeat("b", 32)
					case "startup-queued-timer":
						v.timer["InvocationID"] = strings.Repeat("c", 32)
					case "startup-queued-stamp":
						v.watch["ExecMainStartTimestampMonotonic"] = "714"
					case "startup-veto":
						r.post("stop.request", intent{r.c.m.window, r.at.UnixMilli()})
					}
				default:
					v.timer = lifecycle(timer, false)
					v.timer["Job"] = "31"
					v.watch["ActiveState"] = "activating"
					v.watch["SubState"] = "start"
					if r.fault == "startup-changed-pid" {
						v.watch["MainPID"] = "999"
					}
				}
				return v, e
			case "mixed-changed":
				v, e := r.mockManager.show(ctx)
				v.job = scheduledService("567", "122", "a", true)
				r.overlap = true
				return v, e
			case "mixed-read":
				v, err := r.mockManager.show(ctx)
				v.timer["SubState"] = "running"
				return v, err
			}
		}
	}
	v, err := r.mockManager.show(ctx)
	if r.overlap {
		v.timer["SubState"] = "running"
		v.job["ActiveState"] = "activating"
		v.job["SubState"] = "start"
		v.job["ControlGroup"] = "/system.slice/" + service
		v.job["ExecMainStartTimestampMonotonic"] = "123"
		v.job["MainPID"] = "518"
		v.job["InvocationID"] = strings.Repeat("e", 32)
	}
	return v, err
}
func (r *raced) inspect(ctx context.Context, state string) (inspection, error) {
	if state == active {
		switch r.fault {
		case "tick-coalescing":
			return inspection{}, errEvidence
		case "leased", "wrong-phase", "damaged":
			r.overlap = true
			if r.fault == "damaged" {
				return inspection{}, errEvidence
			}
			return inspection{}, errInFlight
		case "no-job":
			return inspection{}, errInFlight
		case "veto-sampling":
			r.post("stop.request", intent{r.c.m.window, r.at.UnixMilli()})
		case "stop-only-sampling":
			must(r.t, os.Mkdir(r.c.path(stopDir+"/STOP_ONLY"), 0700))
		case "malformed-sampling", "active-detached-bad-stop":
			write(r.t, r.c.path(inboxDir+"/stop.request"), []byte("{"), 0600)
		}
	}
	return r.mockManager.inspect(ctx, state)
}
func (r *raced) advance(ctx context.Context, d time.Duration) {
	if r.starts == 1 && !r.stopped && !r.once {
		r.once = true
		switch r.fault {
		case "pending-stop", "interrupted-stop":
			r.post("stop.request.pending", intent{r.c.m.window, r.at.UnixMilli()})
			return
		case "replace-commit":
			name := r.c.path(inboxDir + "/start.request.committed")
			raw := r.signed(intent{r.c.m.window, r.at.UnixMilli()})
			must(r.t, os.Rename(name, name+".old"))
			write(r.t, name, raw, 0600)
			return
		case "future-expiry-veto":
			r.post("stop.request", intent{r.c.m.window, r.c.m.Until})
			return
		case "claim-removed":
			must(r.t, os.Remove(r.c.path(outputDir+"/start.claimed")))
			return
		case "commit-removed":
			must(r.t, os.Remove(r.c.path(inboxDir+"/start.request.committed")))
			return
		}
	}
	r.mockManager.advance(ctx, d)
}
func TestLossDuringStopIsSticky(t *testing.T) {
	for _, fault := range []string{"lost-query-stop", "lost-query-expiry", "future-expiry-veto", "claim-removed", "commit-removed", "replace-commit", "lost-supervision", "changed-file"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim, faultAt: 2}
			op.machine = r
			op.pause = r.advance
			if op.run(t.Context()) == nil {
				t.Fatal("ambiguous shutdown converted into success")
			}
			if strings.HasPrefix(fault, "lost-query") && sim.forced != 1 {
				t.Fatal("lost manager did not trigger fallback")
			}
			if fault == "lost-supervision" && missing(op.path(stopDir+"/STOP")) {
				t.Fatal("intact custody needs ordinary halt")
			}
			if fault == "changed-file" && missing(op.path(stopDir+"/STOP_ONLY")) {
				t.Fatal("untrusted state may not latch")
			}
		})
	}
}

func TestTickCoalescingIsNotControlLoss(t *testing.T) {
	for _, dt := range []time.Duration{-time.Second, 100 * time.Millisecond, 990 * time.Millisecond, 5 * time.Second} {
		t.Run(dt.String(), func(t *testing.T) {
			op, sim := testOperator(t, "tick-coalescing")
			r := &raced{mockManager: sim}
			if dt > 3*time.Second {
				r.fault = "mixed-read"
				r.faultAt = 1
			}
			op.machine = r
			op.first = sampleFrom.Add(150 * time.Second)
			op.until = sampleFrom.Add(24 * time.Hour)
			sim.at = op.first.Add(dt)
			op.previous = sim.at
			op.began = sim.at
			sim.starts = 1
			op.last = units{lifecycle(timer, true), lifecycle(service, false), lifecycle(watch, true)}
			if offer, err := op.observe(t.Context()); offer || err != nil {
				t.Fatal("scheduled transition aborted the campaign")
			}
			if !missing(op.path(outputDir + "/snapshot.json")) {
				t.Fatal("transition refreshed the last trusted timestamp")
			}
		})
	}
}

func TestLeaseMustMatchScheduledJob(t *testing.T) {
	for _, fault := range []string{"leased", "no-job", "wrong-phase", "damaged"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim}
			op.machine = r
			op.first = sampleFrom.Add(150 * time.Second)
			op.until = sampleFrom.Add(24 * time.Hour)
			sim.at = op.first.Add(5 * time.Second)
			if fault == "wrong-phase" {
				sim.at = op.first.Add(100 * time.Second)
			}
			op.previous, op.began = sim.at, sim.at
			sim.starts = 1
			op.last = units{lifecycle(timer, true), lifecycle(service, false), lifecycle(watch, true)}
			if offer, err := op.observe(t.Context()); offer || (err == nil) != (fault == "leased") || !missing(op.path(outputDir+"/snapshot.json")) {
				t.Fatal("invalid in-flight classification")
			}
		})
	}
}

func (r *raced) veto(ctx context.Context, unsafe bool) error {
	if r.fault == "pending-stop" {
		name := r.c.path(inboxDir + "/stop.request")
		must(r.t, os.Link(name+".pending", name))
		must(r.t, os.Remove(name+".pending"))
	}
	return r.mockManager.veto(ctx, unsafe)
}

func TestBoundStopAtPublication(t *testing.T) {
	for _, fault := range []string{"pending-stop", "interrupted-stop", "veto-sampling"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim}
			op.machine, op.pause = r, r.advance
			err := op.run(t.Context())
			if (err != nil) != (fault == "interrupted-stop") || sim.markers != 1 || missing(op.path(stopDir+"/STOP")) ||
				(fault != "interrupted-stop" && sim.forced != 0) {
				t.Fatal("pending stop must halt but never prove success until fully published")
			}
		})
	}
}

func TestSamplingVetoCannotBeCleared(t *testing.T) {
	for _, fault := range []string{"stop-only-sampling", "malformed-sampling"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim}
			op.machine = r
			op.pause = func(ctx context.Context, d time.Duration) {
				if sim.starts == 1 && !sim.stopped {
					t.Fatal("extra sample or delay after an observed veto")
				}
				sim.advance(ctx, d)
			}
			if op.run(t.Context()) == nil || sim.starts != 1 || sim.forced != 1 || r.queries != 3 ||
				!missing(op.path(stopDir+"/STOP")) || missing(op.path(stopDir+"/STOP_ONLY")) {
				t.Fatal("veto must preempt publication and trigger immediate fallback")
			}
			assertUnknown(t, op)
		})
	}
}

func TestNeverDiscardFirstDrainContradiction(t *testing.T) {
	for _, fault := range []string{"transient-id", "transient-oneshot", "transient-stamp", "transient-pid", "transient-failed", "transient-exit", "transient-job", "transient-cgroup", "normal-drain"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			err := op.run(t.Context())
			clean := fault == "normal-drain"
			if (err == nil) != clean || (sim.forced == 0) != clean || sim.forced > 1 || sim.starts != 1 || sim.markers != 1 || sim.drains < 3 {
				t.Fatal("contradictory sample was lost or normal drain was rejected")
			}
			raw, e := os.ReadFile(op.path(outputDir + "/snapshot.json"))
			must(t, e)
			var record snapshot
			if !canonical(raw, &record) || (record.State == terminal) != clean || (record.Stop != nil) != clean {
				t.Fatal("incorrect independent receipt")
			}
			if !clean {
				assertUnknown(t, op)
			}
		})
	}
}

func TestLiveContradictionAtStop(t *testing.T) {
	for _, fault := range []string{"live-exit", "live-control", "live-stamp", "live-zero-stamp"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim, faultAt: 2}
			op.machine, op.pause = r, r.advance
			if op.run(t.Context()) == nil || r.queries != 2 || sim.starts != 1 || sim.forced != 1 || sim.markers != 1 ||
				missing(op.path(stopDir+"/STOP_ONLY")) || !missing(op.path(stopDir+"/STOP")) {
				t.Fatal("positive manager contradiction at stop was lost or ordinary latch requested")
			}
			assertUnknown(t, op)
		})
	}
}

func assertUnknown(t *testing.T, op *supervisor) {
	t.Helper()
	raw, err := os.ReadFile(op.path(outputDir + "/snapshot.json"))
	must(t, err)
	var rec snapshot
	if !canonical(raw, &rec) || rec.State != "unknown" || rec.Stop != nil || rec.Budget != nil || rec.Evidence != nil {
		t.Fatal("unconfirmed state missing during incident")
	}
}

func TestNeverDiscardFirstStartupContradiction(t *testing.T) {
	for _, fault := range []string{"startup-show-error", "startup-failed", "startup-tick", "startup-changed-pid", "startup-normal", "startup-queued",
		"startup-queued-pid", "startup-queued-control", "startup-queued-id", "startup-queued-timer", "startup-queued-stamp",
		"startup-live-control", "startup-live-stamp", "startup-veto", "startup-detached"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim, faultAt: 1}
			op.machine = r
			op.pause = func(ctx context.Context, d time.Duration) {
				if sim.starts == 1 && !sim.stopped && r.queries == 1 {
					sim.at = sim.at.Add(d)
					return
				}
				sim.advance(ctx, d)
			}
			clean := fault == "startup-normal" || fault == "startup-queued"
			err := op.run(t.Context())
			if (err == nil) != clean || (sim.forced == 0) != clean || sim.forced > 1 || sim.starts != 1 || sim.markers != 1 {
				t.Fatal("startup uncertainty was cleared or normal queue failed")
			}
			ordinary := clean || fault == "startup-veto" || fault == "startup-detached"
			if missing(op.path(stopDir+"/STOP")) == ordinary || missing(op.path(stopDir+"/STOP_ONLY")) != ordinary {
				t.Fatal("only trusted cancellation may request an ordinary latch")
			}
			if !clean {
				assertUnknown(t, op)
			}
			want := 1
			if fault == "startup-changed-pid" {
				want = 2
			}
			if !clean && r.queries != want {
				t.Fatal("did not escalate immediately")
			}
		})
	}
}

func TestOffScheduleJobAtStop(t *testing.T) {
	for _, query := range []int{2, 3} {
		for _, fault := range []string{"off-schedule-id", "off-schedule-stamp", "off-schedule-both"} {
			t.Run(fault, func(t *testing.T) {
				op, sim := testOperator(t, fault)
				r := &raced{mockManager: sim, faultAt: query}
				op.machine, op.pause = r, r.advance
				if op.run(t.Context()) == nil || r.queries != query || sim.forced != 1 || sim.markers != 1 ||
					missing(op.path(stopDir+"/STOP_ONLY")) || !missing(op.path(stopDir+"/STOP")) {
					t.Fatal("new off-schedule job converted to a verified stop")
				}
				assertUnknown(t, op)
			})
		}
	}
}

func TestStopStagingCustody(t *testing.T) {
	for _, fault := range []string{"directory", "link", "fifo", "mode", "oversized", "extra-link", "wrong-name", "other-inode", "busy", "linked", "partial"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, "staging")
			r := &raced{mockManager: sim}
			op.machine = r
			op.pause = func(ctx context.Context, d time.Duration) {
				if sim.starts == 0 || sim.stopped {
					sim.advance(ctx, d)
					return
				}
				p := op.path(inboxDir + "/stop.request.pending")
				final := op.path(inboxDir + "/stop.request")
				switch fault {
				case "directory":
					must(t, os.Mkdir(p, 0700))
				case "link":
					must(t, os.Symlink("missing", p))
				case "fifo":
					must(t, syscall.Mkfifo(p, 0600))
				case "mode":
					write(t, p, []byte("x"), 0644)
				case "oversized":
					write(t, p, make([]byte, 257), 0600)
				case "partial":
					write(t, p, []byte("{"), 0600)
				default:
					r.post("stop.request.pending", intent{r.c.m.window, r.at.UnixMilli()})
					switch fault {
					case "other-inode":
						write(t, final, []byte("{"), 0600)
					case "linked":
						must(t, os.Link(p, final))
					case "extra-link":
						must(t, os.Link(p, final))
						must(t, os.Link(p, p+".extra"))
					case "wrong-name":
						must(t, os.Link(p, p+".extra"))
					}
				}
			}
			ordinary := fault == "busy" || fault == "linked" || fault == "partial"
			if op.run(t.Context()) == nil || sim.starts != 1 || sim.forced != 1 || sim.markers != 1 ||
				missing(op.path(stopDir+"/STOP")) == ordinary || missing(op.path(stopDir+"/STOP_ONLY")) != ordinary {
				t.Fatal("unusable staging custody misclassified or proven")
			}
			assertUnknown(t, op)
		})
	}
}

// The final observed dispatch time is itself evidence. Advancing to the
// signed deadline after verification may not authorize a manager start.
func TestExclusiveDispatchAtLastClockRead(t *testing.T) {
	last := 0
	for _, fault := range []bool{false, true} {
		op, sim := testOperator(t, emergency)
		reads := 0
		op.now = func() time.Time {
			if sim.starts == 0 {
				reads++
				if fault && reads == last {
					sim.at = time.UnixMilli(op.claimed.Expires)
				}
			}
			return sim.at
		}
		err := op.run(t.Context())
		if !fault {
			must(t, err)
			if sim.starts != 1 || reads == 0 {
				t.Fatal("missing launch control")
			}
			last = reads
			continue
		}
		if err == nil || sim.starts != 0 || sim.markers != 0 || sim.forced != 0 {
			t.Fatalf("dispatched on last-read equality, starts=%d", sim.starts)
		}
	}
}

func scheduledService(pid, stamp, inv string, reading bool) unit {
	u := lifecycle(service, false)
	u["InvocationID"] = strings.Repeat(inv, 32)
	u["ExecMainStartTimestampMonotonic"] = stamp
	if reading {
		u["MainPID"] = pid
		u["ControlGroup"] = "/system.slice/" + service
		u["ActiveState"] = "activating"
		u["SubState"] = "start"
	}
	return u
}

func TestSingleJobPerTick(t *testing.T) {
	for _, changed := range []string{"MainPID", "InvocationID", "ExecMainStartTimestampMonotonic", "second", "resurrect", "backward", "next", "cleared"} {
		t.Run(changed, func(t *testing.T) {
			op, sim := testOperator(t, "")
			op.first = sampleFrom.Add(150 * time.Second)
			sim.at = op.first.Add(5 * time.Second)
			op.last = units{lifecycle(timer, true), lifecycle(service, false), lifecycle(watch, true)}
			job := func(u unit) bool { return op.trackJob(units{job: u}) }
			first := func(active bool) unit { return scheduledService("713", "111", "a", active) }
			for range 2 {
				if !job(first(true)) {
					t.Fatal("one genuine in-flight job rejected")
				}
			}
			second := scheduledService("714", "112", "b", true)
			switch changed {
			case "MainPID", "InvocationID", "ExecMainStartTimestampMonotonic":
				v := first(true)
				v[changed] = second[changed]
				if job(v) {
					t.Fatal("changed running identity accepted")
				}
			default:
				if !job(first(false)) || !job(lifecycle(service, false)) {
					t.Fatal("expected successful completion and legitimate clear")
				}
				switch changed {
				case "resurrect":
					second = first(true)
				case "second":
					second = scheduledService("0", "112", "b", false)
				case "next":
					sim.at = sim.at.Add(5 * time.Minute)
				case "cleared":
					second = lifecycle(service, false)
				case "backward":
					sim.at = sim.at.Add(5 * time.Minute)
					second["ExecMainStartTimestampMonotonic"] = "110"
				}
				if job(second) != (changed == "next" || changed == "cleared") {
					t.Fatal("incorrect service admission after retired invocation")
				}
			}
		})
	}
}

func TestMixedJobCannotHideReplacement(t *testing.T) {
	op, sim := testOperator(t, "mixed-changed")
	r := &raced{mockManager: sim, faultAt: 1}
	op.machine = r
	op.first = sampleFrom.Add(150 * time.Second)
	sim.at = op.first.Add(5 * time.Second)
	sim.starts = 1
	op.last = units{lifecycle(timer, true), lifecycle(service, false), lifecycle(watch, true)}
	if _, _, err := op.sample(t.Context()); err != errEvidence || r.queries != 2 {
		t.Fatal("mixed query replaced one invocation with another")
	}
}

func TestStopPublicationReplacement(t *testing.T) {
	for _, phase := range []string{"staged", "committed"} {
		t.Run(phase, func(t *testing.T) {
			op, sim := testOperator(t, "")
			i := intent{op.m.window, sim.at.UnixMilli()}
			name := "stop.request"
			if phase == "staged" {
				name += ".pending"
			}
			sim.post(name, i)
			if _, err := op.stop(); (phase == "staged" && err != errPublishing) || (phase == "committed" && err != nil) {
				t.Fatal("missing original stop")
			}
			path := op.path(inboxDir + "/" + name)
			must(t, os.Rename(path, path+".old"))
			sim.post("stop.request", i)
			if _, err := op.stop(); err != errEvidence {
				t.Fatal("replacement stop accepted")
			}
		})
	}
}

func TestSuspectCustodyAtExpiryVetoesLatch(t *testing.T) {
	op, sim := testOperator(t, expiry)
	op.began, op.previous = sim.at, sim.at
	op.first = sampleFrom.Add(150 * time.Second)
	op.until = sampleFrom.Add(24 * time.Hour)
	must(t, op.arm(t.Context()))
	must(t, sim.launch(t.Context()))
	must(t, op.confirm(t.Context()))
	sim.at = op.until
	sim.fault = "bad-gates"
	if op.drain(expiry, op.until, false) == nil || sim.markers != 1 || sim.forced != 1 ||
		missing(op.path(stopDir+"/STOP_ONLY")) || !missing(op.path(stopDir+"/STOP")) {
		t.Fatal("expired clock failed to veto a suspect latch")
	}
	assertUnknown(t, op)
}

func TestExistingMarkerWhenCustodyChanges(t *testing.T) {
	for _, fault := range []string{"trusted", "unsafe-stop", "unsafe-expiry", "existing-veto", "unexpected-entry"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, emergency)
			op.began, op.previous = sim.at, sim.at
			op.first = sampleFrom.Add(150 * time.Second)
			op.until = sampleFrom.Add(24 * time.Hour)
			must(t, op.arm(t.Context()))
			must(t, sim.launch(t.Context()))
			must(t, op.confirm(t.Context()))
			reason := emergency
			if fault == "unsafe-expiry" {
				reason = expiry
				sim.at = op.until
			} else {
				sim.post("stop.request", intent{op.m.window, sim.at.UnixMilli()})
			}
			ordinary, veto := op.path(stopDir+"/STOP"), op.path(stopDir+"/STOP_ONLY")
			must(t, os.Mkdir(ordinary, 0700))
			st, err := os.Lstat(ordinary)
			must(t, err)
			if fault == "existing-veto" {
				must(t, os.Mkdir(veto, 0700))
			}
			if fault == "unexpected-entry" {
				must(t, os.Mkdir(op.path(stopDir+"/unexpected"), 0700))
			}
			sim.stopped = true
			clean := fault == "trusted"
			err = op.drain(reason, sim.at, !clean)
			expected := 0
			if strings.HasPrefix(fault, "unsafe-") {
				expected = 1
			}
			after, e := os.Lstat(ordinary)
			if e != nil || !os.SameFile(st, after) || sim.markers != expected || (expected == 1 && missing(veto)) ||
				(err == nil) != clean || (sim.forced == 0) != clean || sim.forced > 1 {
				t.Fatal("ordinary request changed, trusted stop rejected or custody veto missing")
			}
			if !clean {
				assertUnknown(t, op)
			}
		})
	}
}

func TestNoVerifiedStopAfterTerminalSubstitution(t *testing.T) {
	for _, fault := range []string{"substitute-request", "remove-request", "substitute-marker", "late-request-swap", "regress-watch", "regress-timer", "regress-both"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			if op.run(t.Context()) == nil || sim.starts != 1 || sim.markers != 1 || sim.forced != 1 {
				t.Fatal("lost shutdown observation or custody change became verified")
			}
			assertUnknown(t, op)
		})
	}
}

func TestDetachCannotHideBadStop(t *testing.T) {
	for _, fault := range []string{"startup-detached-bad-stop", "active-detached-bad-stop"} {
		t.Run(fault, func(t *testing.T) {
			op, sim := testOperator(t, fault)
			r := &raced{mockManager: sim, faultAt: 1}
			op.machine = r
			op.pause = func(ctx context.Context, d time.Duration) {
				if sim.starts > 0 && !sim.stopped {
					sim.at = sim.at.Add(d)
					return
				}
				r.advance(ctx, d)
			}
			if op.run(t.Context()) == nil || sim.starts != 1 || sim.forced != 1 || sim.markers != 1 ||
				!missing(op.path(stopDir+"/STOP")) || missing(op.path(stopDir+"/STOP_ONLY")) {
				t.Fatal("loss of supervision masked an unsafe stop")
			}
			assertUnknown(t, op)
		})
	}
}
