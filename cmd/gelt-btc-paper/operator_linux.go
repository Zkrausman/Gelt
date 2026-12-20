//go:build gelt_btc_paper

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	sessionCommand = "--headless-paper"
	sessionStop    = "--headless-paper-stop"
	priorSlot      = ".gelt-btc-paper-once"
	sessionSlot    = ".gelt-btc-paper-session"
)

// No flag, environment variable or stdin document can construct this
// binding. Only the offline tests supply one. The native handoff is the
// qualified pair of windows, never a caller-provided LONG assertion.
type paperOperator struct {
	market                                         *marketBinding
	zero                                           *terminalZero
	root                                           *os.File
	approval, release, priorApproval, priorRelease string
	api                                            paperAPI
	now                                            func() instant
	daily                                          func(context.Context) (dailyInput, error)
}

// Open both existing journals relative to the same pinned root. Each
// invocation needs its own open file description for flock, including Stop.
func (op *paperOperator) journal(name string) (store, error) {
	if op == nil || op.root == nil || (name != priorSlot && name != sessionSlot) {
		return store{}, errHold
	}
	fd, err := unix.Openat(int(op.root.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return store{}, errHold
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&0777 != 0700 || int(st.Uid) != os.Getuid() || os.Getuid() != os.Geteuid() {
		_ = unix.Close(fd)
		return store{}, errHold
	}
	return store{os.NewFile(uintptr(fd), name)}, nil
}

// Scan an independently opened journal once. Even an orphaned later
// observation or activity is evidence against a clean baseline.
func noExecution(j store) bool {
	return j.locked(func() error {
		names, err := j.dir.Readdirnames(-1)
		if err != nil {
			return errHold
		}
		for _, name := range names {
			if name == "conflict" || name == "broker" || name == "cancel" || strings.HasPrefix(name, "observation-") || strings.HasPrefix(name, "activity-") {
				return errHold
			}
		}
		return nil
	}) == nil
}

func sessionEntry(args []string, op *paperOperator, out io.Writer) error {
	if len(args) != 1 || op == nil || (args[0] != sessionCommand && args[0] != sessionStop && args[0] != marketCommand) {
		return errHold
	}
	current, err := op.journal(sessionSlot)
	if err != nil {
		return errHold
	}
	defer func() { _ = current.dir.Close() }()
	if args[0] == sessionStop {
		return current.stop()
	}
	if op.now == nil {
		return errHold
	}
	if args[0] == marketCommand {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		result, err := op.marketStep(ctx, current)
		if encodeErr := json.NewEncoder(out).Encode(result); encodeErr != nil {
			return encodeErr
		}
		return err
	}
	if _, ok := op.api.rt.(replayTransport); !ok {
		return errHold
	}
	m, err := current.load(op.approval, op.release)
	if err != nil {
		return errHold
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s := paperSession{current: runner{api: op.api, state: current, release: op.release, now: op.now}, approval: op.approval}
	var d dailyInput
	// Recovery uses only the pinned successor. Never require fresh market
	// data, a readable predecessor, or a still-open window to inspect it.
	if current.absent("intent") {
		if m.remaining(op.now()) <= 0 {
			_ = current.stop()
			return errHold
		}
		if !current.absent("stop") || !current.absent("breakout") || op.daily == nil {
			return errHold
		}
		prior, err := op.journal(priorSlot)
		if err != nil {
			return errHold
		}
		defer func() { _ = prior.dir.Close() }()
		s.previous, s.previousPin, s.previousRelease = prior, op.priorApproval, op.priorRelease
		d, err = op.daily(ctx)
		if err != nil {
			return errHold
		}
		if !noExecution(current) || (op.zero == nil && !noExecution(prior)) {
			return errHold
		}
		s.zero = op.zero
	}
	result, err := s.advance(ctx, d)
	if err != nil {
		return errHold
	}
	return json.NewEncoder(out).Encode(struct {
		Status string
		Hold   bool
	}{result.Status, result.Hold})
}
