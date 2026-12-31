//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	risk "gelt/pkg/options"
)

const assignmentNoticeJSON = `{"id":"event-1","status":"ASSIGNED","contract":"SPY250221C00105000",
	"contracts":2,"assigned_at":"2025-02-10T14:00:00Z","received_at":"2025-02-10T15:00:00Z"}`

const assignmentJSON = `{
	"synthetic":true,"long":"SPY250221C00100000","short":"SPY250221C00105000",
	"contracts":2,"debit_per_share":"1.23","share_root":"SPY","delta_shares":"-200.00",
	"opened_at":"2025-02-07T15:00:00Z","notice_due":"2025-02-10T15:00:00Z",
	"as_of":"2025-02-10T16:00:00Z","notices":[` + assignmentNoticeJSON + `]
}`

func writeAssignment(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func assignmentOutput(t *testing.T, raw []byte, verdict string) risk.AssignmentReport {
	t.Helper()
	var r risk.AssignmentReport
	if err := json.Unmarshal(raw, &r); err != nil || r.Schema != "gelt.options.assignment.v1" ||
		r.Verdict != verdict || r.Reason == "" || r.Exposure != "UNRESOLVED" || !r.Synthetic ||
		r.Status != "NOT_QUALIFIED" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" || bytes.Contains(raw, []byte("event-1")) {
		t.Fatalf("invalid report %s (%v)", raw, err)
	}
	return r
}

func TestAssignmentCLI(t *testing.T) {
	path := filepath.Join(privateReplayDir(t), "assignment.json")
	args := []string{"-op", "audit-options-assignment", "-fixture", path}
	writeAssignment(t, path, assignmentJSON)
	out := runOperatorCLI(t, 0, args...)
	r := assignmentOutput(t, out, "DELIVERY_MATCHED")
	if r.Root != "SPY" || r.AssignedCalls != 2 || r.DeltaShares != "-200" || r.Residual != "0" ||
		!bytes.Equal(out, runOperatorCLI(t, 0, "--fixture="+path, "--op="+optionsAssignmentOp)) {
		t.Fatalf("unexpected or unstable delivery %s", out)
	}
	put := strings.NewReplacer("SPY", "QQQ", "C00100000", "P00105000", "C00105000", "P00100000", "-200.00", "200").Replace(assignmentJSON)
	writeAssignment(t, path, put)
	r = assignmentOutput(t, runOperatorCLI(t, 0, args...), "DELIVERY_MATCHED")
	if r.Root != "QQQ" || r.AssignedPuts != 2 || r.DeltaShares != "200" || r.Residual != "0" {
		t.Fatalf("unexpected put delivery %+v", r)
	}
	writeAssignment(t, path, strings.Replace(put, `"200"`, `"200.00000000000000000001"`, 1))
	r = assignmentOutput(t, runOperatorCLI(t, 1, args...), "HOLD")
	if r.Residual != "0.00000000000000000001" {
		t.Fatalf("lost residual %+v", r)
	}
	if len(runOperatorCLI(t, 1, append(args, "--op=collect-options")...)) != 0 {
		t.Fatal("accepted mixed operations")
	}
}

func TestAssignmentCLIRejectsAmbiguousEvidence(t *testing.T) {
	path := filepath.Join(privateReplayDir(t), "assignment.json")
	args := []string{"-op", optionsAssignmentOp, "-fixture", path}
	for _, tc := range []struct{ from, to string }{
		{`"synthetic":true`, `"synthetic":false`},
		{`"synthetic":true`, `"route":"override","synthetic":true`},
		{`"synthetic":true`, `"synthetic":false,"synthetic":true`},
		{`"contracts":2`, `"contracts":2.0`},
		{`"contracts":2`, `"contracts":9223372036854775808`},
		{`"debit_per_share":"1.23"`, `"debit_per_share":"1e0"`},
		{`"delta_shares":"-200.00"`, `"delta_shares":-200`},
		{`"share_root":"SPY"`, `"share_root":"QQQ"`},
		{`"short":"SPY`, `"short":"SPY   `},
		{assignmentNoticeJSON, ""},
		{assignmentNoticeJSON, assignmentNoticeJSON + "," + assignmentNoticeJSON},
		{assignmentNoticeJSON, "null"},
		{`"contract":"SPY`, `"contract":"QQQ`},
		{`"contract":"SPY`, `"contract":"BAD-SPY`},
		{`"status":`, `"Status":`},
		{`"status":`, `"status":"UNKNOWN","status":`},
		{`"status":`, `"adjusted":true,"status":`},
		{`"status":"ASSIGNED"`, `"status":"UNKNOWN"`},
		{`"received_at":"2025-02-10T15:00:00Z"`, `"received_at":"2025-02-10T15:00:00.000000001Z"`},
		{`"received_at":"2025-02-10T15:00:00Z"`, `"received_at":"2025-02-10T15:00:00.0000000001Z"`},
		{`"received_at":"2025-02-10T15:00:00Z"`, `"received_at":null`},
		{assignmentJSON, assignmentJSON + "{}"},
		{assignmentJSON, "{"},
	} {
		data := strings.Replace(assignmentJSON, tc.from, tc.to, 1)
		writeAssignment(t, path, data)
		var out bytes.Buffer
		if err := auditOptionsAssignment(args, &out); !errors.Is(err, errAssignmentHold) {
			t.Fatalf("replacement %q yielded %v (%s)", tc.to, err, out.String())
		}
		assignmentOutput(t, out.Bytes(), "HOLD")
	}
}

func TestAssignmentCLIPrivateInputOnly(t *testing.T) {
	dir := privateReplayDir(t)
	path := filepath.Join(dir, "assignment.json")
	writeAssignment(t, path, assignmentJSON)
	base := []string{"-op", optionsAssignmentOp, "-fixture", path}
	reject := func(args []string) {
		t.Helper()
		var out bytes.Buffer
		if auditOptionsAssignment(args, &out) == nil || out.Len() != 0 {
			t.Fatalf("accepted %v: %s", args, out.String())
		}
	}
	for _, extra := range [][]string{{"-op", optionsAssignmentOp}, {"-fixture", path}, {"-env-file", "blocked"},
		{"-out", path}, {"-mode", "live-forward"}, {"--paper"}, {"-watch-file", path}, {"--"}, {"extra"}} {
		reject(slices.Concat(base, extra))
	}
	reject(base[:2])
	for _, name := range []string{"relative.json", ".env.json", "sealed-holdout.json", strings.Repeat("a", 64) + ".json"} {
		p := filepath.Join(dir, name)
		writeAssignment(t, p, assignmentJSON)
		if name == "relative.json" {
			p = name
		}
		reject([]string{"-op", optionsAssignmentOp, "-fixture", p})
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject([]string{"-op", optionsAssignmentOp, "-fixture", link})
	if err := os.Chmod(path, 0644); err != nil { // #nosec G302 -- deliberate test of public fixture rejection
		t.Fatal(err)
	}
	reject(base)
}
