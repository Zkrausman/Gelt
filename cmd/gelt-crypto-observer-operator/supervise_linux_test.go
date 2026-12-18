package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
func fixtureMandate(t *testing.T, a approval) mandate {
	return mandate{Version: "gelt-observer-operator/v1", window: window{strings.Repeat("x", 43), a.From.UnixMilli(), a.Until.UnixMilli()},
		Owner: 1001, Group: 1001, Service: 1002, ServiceGroup: 1002, Operator: strings.Repeat("f", 64),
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
	write(f.t, f.c.path(inboxDir+"/"+name), encoded(f.t, i), 0600)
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
		u["ControlGroup"] = "/system.slice/" + watch
	}
	return u
}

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
func (f *mockManager) inspect(_ context.Context, state string) (inspection, error) {
	f.inspections++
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
func (f *mockManager) empty() bool                 { return !f.stopped || f.fault != "survivor" }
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
			if !canonical(raw, &v) || v.State != terminal || v.Stop == nil || v.Stop.Reason != reason || !v.Stop.Locked || !v.Stop.Killed ||
				v.Budget == nil || v.Budget.Run != (usage{}) || v.Budget.Local.Settled != 3135 || v.Budget.LocalAsOf != op.m.Checked || v.Evidence.Count != 0 ||
				sim.starts != 1 || sim.forced != 0 || sim.drains < 3 {
				t.Fatal("missing actual drain evidence")
			}
			if reason == expiry && (sim.markers != 0 || v.Stop.Verified < op.m.Until || v.Stop.Verified > op.m.Until+30000) {
				t.Fatal("expiry not independent")
			}
			if reason == emergency && (sim.markers != 1 || v.Stop.Verified >= op.m.Until) {
				t.Fatal("emergency request")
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
