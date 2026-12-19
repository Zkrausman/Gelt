//go:build gelt_btc_paper

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

// Process-local result of independent inspection, never parsed from a
// command, file or receipt string. A restart cannot reconstruct this grant.
type terminalZero struct {
	journal                                     os.FileInfo
	original, successor, client, broker, status string
}

// Only the existing inspection path can supply the evidence. It can
// append observations to the original journal but cannot cancel, replace
// the intent, or clear Stop. No successor operation writes there.
func (r runner) reconcileZero(ctx context.Context, pin string, next plan) (*terminalZero, error) {
	if _, ok := r.api.rt.(replayTransport); !ok || r.state.dir == nil || !next.valid() {
		return nil, errHold
	}
	old, err := r.state.load(pin, r.release)
	if err != nil || old.Account != next.Account || old.client() == next.client() || string(r.state.read("stop")) != "stop" || !bytes.Equal(r.state.read("intent"), old.intent()) {
		return nil, errHold
	}
	out, err := r.rollback(ctx, old, "")
	if err != nil || out.Hold || out.settlement == nil || out.ClientID != old.client() || !validID(out.BrokerID) ||
		(out.Status != "canceled" && out.Status != "expired" && out.Status != "rejected") ||
		!same(out.FilledBTC, num("0")) || out.UniqueActivities != 0 || !same(out.FeeBTC, num("0")) || !same(out.ResidualBTC, num("0")) ||
		!same(out.ClosingCashUSD, num(old.Cash)) || !same(next.Cash, num(old.Cash)) {
		return nil, errHold
	}
	info, err := r.state.dir.Stat()
	if err != nil {
		return nil, errHold
	}
	return &terminalZero{info, pin, next.approval(), out.ClientID, out.BrokerID, out.Status}, nil
}

// Called under the predecessor lock. Recheck all recorded observations,
// including any facts appended since inspection, at the final POST grant.
func (z *terminalZero) matches(s store, old, next plan) bool {
	info, err := s.dir.Stat()
	if err != nil || z.journal == nil || !os.SameFile(info, z.journal) || z.original != old.approval() || z.successor != next.approval() || z.client != old.client() ||
		!bytes.Equal(s.read("intent"), old.intent()) || string(s.read("broker")) != z.broker {
		return false
	}
	fd, err := unix.Openat(int(s.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	dir := os.NewFile(uintptr(fd), ".")
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return false
	}
	sort.Strings(names)
	n := 0
	terminal := false
	for _, name := range names {
		if strings.HasPrefix(name, "activity-") {
			return false
		}
		if !strings.HasPrefix(name, "observation-") {
			continue
		}
		var o order
		if name != fmt.Sprintf("observation-%04d", n) || json.Unmarshal(s.read(name), &o) != nil || o.ID != z.broker || !same(o.Filled, num("0")) || o.Status == "" || o.Status == "partially_filled" {
			return false
		}
		if terminal || o.terminal() {
			if o.Status != z.status {
				return false
			}
			terminal = true
		}
		n++
	}
	return terminal
}
