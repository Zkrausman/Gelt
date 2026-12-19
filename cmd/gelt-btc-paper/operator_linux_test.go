//go:build gelt_btc_paper

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func operatorFixture(t *testing.T, unresolved bool) (*paperOperator, *fixture, *fixture) {
	t.Helper()
	s, d, f, old := replaySession(t)
	if unresolved {
		old = setup(t)
		s.previousPin = old.arm()
		old.lost = true
		old.deny("--submit-once", s.previousPin)
		old.missing = true
		old.deny("--inspect", s.previousPin)
		if old.lookups != 1 || old.posts != 1 {
			t.Fatal("prior setup")
		}
	}
	f.intentDir = filepath.Join(old.home, sessionSlot)
	if err := os.Rename(filepath.Join(f.home, priorSlot), f.intentDir); err != nil {
		t.Fatal(err)
	}
	root, err := os.Open(old.home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return &paperOperator{root: root, approval: s.approval, release: s.current.release, priorApproval: s.previousPin, priorRelease: s.previousRelease,
		api: s.current.api, now: s.current.now, daily: func(context.Context) (dailyInput, error) { return d, nil }}, f, old
}

func TestOperatorEntry(t *testing.T) {
	for _, arg := range []string{sessionCommand, sessionStop} {
		if entry([]string{arg}) == nil {
			t.Fatal("runtime enabled")
		}
	}
	for _, extra := range []bool{false, true} {
		op, f, _ := operatorFixture(t, false)
		op.api.rt.(*replayHTTP).extra = extra
		var out bytes.Buffer
		if err := sessionEntry([]string{sessionCommand}, op, &out); err != nil || f.posts != 1 || out.String() != "{\"Status\":\"submitted\",\"Hold\":true}\n" {
			t.Fatal("grant", err)
		}
		op.daily = nil
		op.priorApproval = ""
		f.now.Boot += int64(24 * time.Hour)
		f.status, f.filled = "partially_filled", "0.40"
		out.Reset()
		if err := sessionEntry([]string{sessionCommand}, op, &out); err != nil || !strings.Contains(out.String(), `"Hold":true`) || f.posts != 1 || f.lookups != 1 || f.deletes != 0 {
			t.Fatal("original-ID recovery", err)
		}
	}
}

func TestOperatorRefuses(t *testing.T) {
	for _, mode := range []string{"missing-approval", "override", "unresolved", "activity", "orphan", "untrusted", "missing-signal", "stop", "stop-at-grant", "elapsed", "expiry-at-grant", "missing-journal"} {
		t.Run(mode, func(t *testing.T) {
			op, f, old := operatorFixture(t, mode == "unresolved")
			args := []string{sessionCommand}
			stop := func() {
				if err := sessionEntry([]string{sessionStop}, op, io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			initial := f.now
			switch mode {
			case "missing-approval":
				op.approval = ""
			case "override":
				args = append(args, "LONG")
			case "activity":
				if !old.runner().state.remember(activityName("one"), "execution") {
					t.Fatal("activity")
				}
			case "orphan":
				if err := old.runner().state.once("observation-0002", []byte("partial")); err != nil {
					t.Fatal(err)
				}
			case "untrusted":
				op.api.rt = f
			case "missing-signal":
				op.daily = func(context.Context) (dailyInput, error) { return dailyInput{}, nil }
			case "stop":
				stop()
			case "stop-at-grant":
				op.api.rt.(*replayHTTP).beforeGrant = stop
			case "elapsed":
				f.now.Boot += int64(24 * time.Hour)
			case "expiry-at-grant":
				op.api.rt.(*replayHTTP).beforeGrant = func() { f.now.Boot += int64(24 * time.Hour) }
			case "missing-journal":
				if err := os.Rename(filepath.Join(old.home, priorSlot), filepath.Join(old.home, "missing")); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := sessionEntry(args, op, io.Discard); err == nil || f.posts != 0 {
					t.Fatal("admitted", mode)
				}
				f.now = initial
			}
			if _, err := os.Stat(filepath.Join(f.intentDir, "intent")); !os.IsNotExist(err) {
				t.Fatal("unexpected intent")
			}
		})
	}
}

func TestOperatorAmbiguity(t *testing.T) {
	op, f, _ := operatorFixture(t, false)
	f.lost = true
	args := []string{sessionCommand}
	if sessionEntry(args, op, io.Discard) == nil || f.posts != 1 {
		t.Fatal("lost ack")
	}
	op.daily = func(context.Context) (dailyInput, error) { t.Fatal("re-read signal"); return dailyInput{}, errHold }
	f.missing = true
	if sessionEntry(args, op, io.Discard) == nil || f.posts != 1 || f.lookups != 1 {
		t.Fatal("404")
	}
	f.missing = false
	f.status = "canceled"
	var out bytes.Buffer
	if err := sessionEntry(args, op, &out); err != nil || !strings.Contains(out.String(), `"Hold":false`) || f.posts != 1 || f.lookups != 3 {
		t.Fatal("terminal proof", err)
	}
	if sessionEntry(args, op, io.Discard) != nil || f.posts != 1 {
		t.Fatal("rearmed")
	}
}
