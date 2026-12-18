package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const systemctl = "/usr/bin/systemctl"

var invocation = regexp.MustCompile(`^[0-9a-f]{32}$`)

// No shell, agent, pager, inherited caller environment, search path or
// browser-supplied arguments. All mutations have fixed literal targets.
type boundedBuffer struct{ data bytes.Buffer }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 32768 {
		return 0, errEvidence
	}
	return b.data.Write(p)
}

func invoke(ctx context.Context, cred *syscall.Credential, program string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// #nosec G204 -- absolute commands at the closed call sites below.
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "TZ=UTC", "SYSTEMD_COLORS=0", "SYSTEMD_PAGER=cat"}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred, Pdeathsig: syscall.SIGKILL}
	cmd.WaitDelay = 100 * time.Millisecond
	var b boundedBuffer
	cmd.Stdout = &b
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil || ctx.Err() != nil {
		var exit *exec.ExitError
		if program == operatorPath && ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 3 {
			return nil, errInFlight
		}
		return nil, errEvidence
	}
	return b.data.Bytes(), nil
}

type host struct {
	*custody
	hierarchy id
}

func (h *host) launch(ctx context.Context) error {
	_, err := invoke(ctx, nil, systemctl, "--system", "--no-pager", "--no-ask-password", "--no-block", "start", timer)
	return err
}

func (h *host) force(ctx context.Context) error {
	_, err := invoke(ctx, nil, systemctl, "--system", "--no-pager", "--no-ask-password", "--no-block", "stop", timer, service, watch)
	return err
}

func (h *host) veto(ctx context.Context, unsafe bool) error {
	target := stopDir + "/STOP"
	if unsafe {
		target = stopDir + "/STOP_ONLY"
	}
	_, err := invoke(ctx, &syscall.Credential{Uid: h.m.Owner, Gid: h.m.Group}, "/usr/bin/mkdir", "-m", "0700", "--", target)
	return err
}

func (h *host) inspect(ctx context.Context, state string) (inspection, error) {
	var v inspection
	if (state != prepared && state != active && state != terminal) || !h.check() {
		return v, errEvidence
	}
	raw, err := invoke(ctx, &syscall.Credential{Uid: h.m.Service, Gid: h.m.ServiceGroup}, operatorPath, "--read-only", state)
	if err == errInFlight && state == active {
		return inspection{}, errInFlight
	}
	if err != nil || !canonical(raw, &v) || v.State != state || v.Approval != h.m.Approval || !validSHA(v.Permit) {
		return inspection{}, errEvidence
	}
	return v, nil
}

type unit map[string]string
type units struct{ timer, job, watch unit }

const properties = "Id,LoadState,ActiveState,SubState,Job,Result,InvocationID,MainPID,ControlPID,ExecMainStatus,ControlGroup,FragmentPath,DropInPaths,NeedDaemonReload,UnitFileState,BindsTo,After,NextElapseUSecRealtime,LastTriggerUSec,ExecMainStartTimestampMonotonic,NRestarts"

func parseUnits(data []byte) (units, error) {
	var out units
	for _, block := range strings.Split(strings.TrimSpace(string(data)), "\n\n") {
		u := unit{}
		for _, line := range strings.Split(block, "\n") {
			key, value, ok := strings.Cut(line, "=")
			if _, seen := u[key]; !ok || seen || key == "" {
				return units{}, errEvidence
			}
			u[key] = value
		}
		name := u["Id"]
		for _, key := range []string{"Job", "DropInPaths", "InvocationID", "SubState", "ActiveState", "Result"} {
			if _, ok := u[key]; !ok {
				return units{}, errEvidence
			}
		}
		if u["LoadState"] != "loaded" || u["FragmentPath"] != unitDir+name || u["DropInPaths"] != "" ||
			u["NeedDaemonReload"] != "no" || u["UnitFileState"] != "static" {
			return units{}, errEvidence
		}
		if name != watch && (!containsUnit(u["BindsTo"], watch) || !containsUnit(u["After"], watch)) {
			return units{}, errEvidence
		}
		if name != timer && (u["NRestarts"] != "0" || (u["ControlGroup"] != "" && u["ControlGroup"] != "/system.slice/"+name)) {
			return units{}, errEvidence
		}
		switch {
		case name == timer && out.timer == nil:
			out.timer = u
		case name == service && out.job == nil:
			out.job = u
		case name == watch && out.watch == nil:
			out.watch = u
		default:
			return units{}, errEvidence
		}
	}
	if out.timer == nil || out.job == nil || out.watch == nil {
		return units{}, errEvidence
	}
	return out, nil
}

func containsUnit(text, want string) bool {
	for _, value := range strings.Fields(text) {
		if value == want {
			return true
		}
	}
	return false
}

func (h *host) show(ctx context.Context) (units, error) {
	raw, err := invoke(ctx, nil, systemctl, "--system", "--no-ask-password", "--no-pager", "--all", "show",
		"--property="+properties, timer, service, watch)
	if err != nil {
		return units{}, errEvidence
	}
	return parseUnits(raw)
}

func (u unit) idle() bool {
	return u["ActiveState"] == "inactive" && u["SubState"] == "dead" && u["Job"] == "" && u["Result"] == "success" &&
		(u["Id"] == timer || (u["MainPID"] == "0" && u["ControlPID"] == "0" && u["ExecMainStatus"] == "0"))
}
func (v units) idle() bool { return v.timer.idle() && v.job.idle() && v.watch.idle() }

func validInvocation(s string) bool { return invocation.MatchString(s) && s != strings.Repeat("0", 32) }

func (u unit) running() bool {
	pid, pidErr := strconv.ParseUint(u["MainPID"], 10, 31)
	stamp, timeErr := strconv.ParseUint(u["ExecMainStartTimestampMonotonic"], 10, 64)
	return pidErr == nil && pid > 1 && timeErr == nil && stamp > 0 && u["ControlPID"] == "0" &&
		u["ExecMainStatus"] == "0" && u["Result"] == "success" && validInvocation(u["InvocationID"]) &&
		u["ControlGroup"] == "/system.slice/"+u["Id"]
}

func (v units) watching() bool {
	return v.watch.running() && v.watch["ActiveState"] == active && v.watch["SubState"] == "running" &&
		v.timer["ActiveState"] == active && validInvocation(v.timer["InvocationID"]) &&
		v.watch["Job"] == "" && v.timer["Job"] == "" && v.timer["Result"] == "success"
}

func (v units) reading() bool {
	return v.job["ActiveState"] == "activating" && v.job["SubState"] == "start" && v.job.running()
}

func (v units) live() bool {
	return v.watching() && ((v.job.idle() && v.timer["SubState"] == "waiting") ||
		(v.reading() && v.timer["SubState"] == "running"))
}

func (v units) ready(first time.Time) bool {
	return v.timer["NextElapseUSecRealtime"] == first.UTC().Format("Mon 2006-01-02 15:04:05 UTC") && v.live() && v.job.idle()
}

func (v units) same(other units) bool {
	return v.watch["InvocationID"] == other.watch["InvocationID"] && v.watch["MainPID"] == other.watch["MainPID"] &&
		v.watch["ExecMainStartTimestampMonotonic"] == other.watch["ExecMainStartTimestampMonotonic"] &&
		v.timer["InvocationID"] == other.timer["InvocationID"]
}

// Queued jobs and a watch awaiting READY are normal. Once a positive
// activation identity appears it cannot disappear or change before ready.
func (v units) starting(previous, baseline units, first time.Time) bool {
	if !v.job.idle() || !v.job.retained(baseline.job) {
		return false
	}
	for _, pair := range [][3]unit{{v.timer, previous.timer, baseline.timer}, {v.watch, previous.watch, baseline.watch}} {
		u, prev := pair[0], pair[1]
		if u["Result"] != "success" || (u["Id"] == watch && (u["ExecMainStatus"] != "0" || u["ControlPID"] != "0")) {
			return false
		}
		if prev["ActiveState"] == active && u["ActiveState"] != active {
			return false
		}
		if prev["ActiveState"] == "activating" || prev["ActiveState"] == active {
			if u["ActiveState"] == "inactive" {
				return false
			}
			for _, k := range []string{"InvocationID", "MainPID", "ExecMainStartTimestampMonotonic"} {
				if old := prev[k]; old != "" && old != "0" && u[k] != old {
					return false
				}
			}
		}
		switch u["ActiveState"] {
		case "inactive":
			if u["SubState"] != "dead" || !u.retained(pair[2]) || (u["Id"] == watch && u["MainPID"] != "0") {
				return false
			}
		case "activating":
			if id := u["InvocationID"]; id != "" && !validInvocation(id) {
				return false
			}
			if u["Id"] == watch && (u["SubState"] != "start" || (u["MainPID"] != "0" && !u.running())) {
				return false
			}
		case active:
			if !validInvocation(u["InvocationID"]) {
				return false
			}
			if u["Id"] == timer && (u["SubState"] != "waiting" || u["NextElapseUSecRealtime"] != first.UTC().Format("Mon 2006-01-02 15:04:05 UTC")) {
				return false
			}
			if u["Id"] == watch && (u["SubState"] != "running" || !u.running()) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// An unloaded inactive unit may clear its IDs. Check positive identity
// evidence during every transition, before the manager can discard it.
func (u unit) retained(prev unit) bool {
	for _, key := range []string{"InvocationID", "MainPID", "ControlPID", "ExecMainStartTimestampMonotonic"} {
		if current := u[key]; current != "" && current != "0" && current != prev[key] {
			return false
		}
	}
	return true
}

// One eligible tick may account for one new service invocation. Keep
// its last positive identity separately from the current manager sample:
// an inactive unit can discard IDs, but that cannot reopen the same tick.
type jobObservation struct {
	unit unit
	slot int64
	done bool
}

func (s *supervisor) trackJob(v units) bool {
	now, reading := s.now(), v.reading()
	u := v.job
	if (!reading && !u.idle()) || (reading && !s.scheduled(now)) {
		return false
	}
	if s.job.unit == nil {
		s.job = jobObservation{unit: s.last.job, done: true}
	}
	prior := s.job.unit
	slot := int64(now.Sub(s.first)/(5*time.Minute)) + 1
	if u.retained(prior) {
		if reading {
			return !s.job.done && slot == s.job.slot
		}
		s.job.done = true
		return true
	}
	// The one-shot can finish between polls. A newly completed positive
	// identity must still follow a distinct eligible trigger, even if
	// the timer and job are already back to waiting/dead.
	if !s.scheduled(now) || slot <= s.job.slot || !s.job.done {
		return false
	}
	if id := u["InvocationID"]; id != "" && (!validInvocation(id) || id == prior["InvocationID"]) {
		return false
	}
	const key = "ExecMainStartTimestampMonotonic"
	stamp, err := strconv.ParseUint(u[key], 10, 64)
	old, e := strconv.ParseUint(prior[key], 10, 64)
	if err != nil || (prior[key] != "" && e != nil) || stamp <= old {
		return false
	}
	s.job = jobObservation{unit: u, slot: slot, done: !reading}
	return true
}

func (v units) stillIdle(last units) bool {
	return v.idle() && (last.watch == nil || (v.watch.retained(last.watch) && v.timer.retained(last.timer) && v.job.retained(last.job)))
}

func (v units) draining(last units) bool {
	for _, pair := range [][2]unit{{v.timer, last.timer}, {v.job, last.job}, {v.watch, last.watch}} {
		u, prev := pair[0], pair[1]
		if !u.retained(prev) || u["Result"] != "success" || (u["Id"] != timer && u["ExecMainStatus"] != "0") {
			return false
		}
		switch u["ActiveState"] {
		case "inactive":
			if !u.idle() {
				return false
			}
		case "deactivating":
			if prev["ActiveState"] == "inactive" {
				return false
			}
		case active, "activating":
			if !validInvocation(u["InvocationID"]) || u["ActiveState"] != prev["ActiveState"] || u["SubState"] != prev["SubState"] ||
				(u["Id"] != timer && !u.running()) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Cleanup still needs independent process readback when a unit failed.
// A failed result may be quiet but can never prove a successful stop.
func (v units) quiet() bool {
	for _, u := range []unit{v.timer, v.job, v.watch} {
		if (u["ActiveState"] != "inactive" && u["ActiveState"] != "failed") || u["Job"] != "" ||
			(u["Id"] != timer && (u["MainPID"] != "0" || u["ControlPID"] != "0")) {
			return false
		}
	}
	return true
}

func (v units) ended(last units) bool { return v.idle() && v.draining(last) }

func (h *host) empty() bool {
	const base = "/sys/fs/cgroup/system.slice"
	var fs unix.Statfs_t
	st, err := os.Lstat(base)
	if err != nil || !st.IsDir() || unix.Statfs(base, &fs) != nil || fs.Type != unix.CGROUP2_SUPER_MAGIC {
		return false
	}
	ident := identity(st).id
	if h.hierarchy != (id{}) && ident != h.hierarchy {
		return false
	}
	h.hierarchy = ident
	for _, name := range []string{watch, service} {
		dir := base + "/" + name
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() || identity(info).dev != ident.dev {
			return false
		}
		var data []byte
		var e error
		if name == watch {
			data, e = os.ReadFile(base + "/" + watch + "/cgroup.events")
		} else {
			data, e = os.ReadFile(base + "/" + service + "/cgroup.events")
		}
		if e != nil || !bytes.Contains(append([]byte("\n"), data...), []byte("\npopulated 0\n")) {
			return false
		}
	}
	return true
}

func (h *host) journal(ctx context.Context, id string, since int64) bool {
	if !validInvocation(id) {
		return false
	}
	raw, err := invoke(ctx, nil, "/usr/bin/journalctl", "--no-pager", "--quiet", "--boot=0", "--output=cat", "--lines=2",
		"_SYSTEMD_UNIT="+watch, "_SYSTEMD_INVOCATION_ID="+id, "_TRANSPORT=stdout")
	var entry struct {
		Time     time.Time `json:"time"`
		Level    string    `json:"level"`
		Message  string    `json:"msg"`
		Revision string    `json:"revision"`
	}
	return err == nil && len(bytes.Split(bytes.TrimSpace(raw), []byte("\n"))) == 1 && json.Unmarshal(raw, &entry) == nil &&
		entry.Time.UnixMilli() >= since && !entry.Time.After(time.Now()) &&
		entry.Level == "INFO" && entry.Message == "halt_latched" && entry.Revision == revision
}
