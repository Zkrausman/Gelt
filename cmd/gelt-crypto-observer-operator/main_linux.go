package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func (h *host) healthy() bool {
	// This detects a lost controlling terminal, not loss of an independent
	// remote access path. Both access paths remain human supervision gates.
	fg, err := unix.IoctlGetInt(0, unix.TIOCGPGRP)
	return err == nil && fg == unix.Getpgrp()
}

func (h *host) trusted() bool {
	if !h.check() {
		return false
	}
	self, err := os.Stat("/proc/self/exe")
	return err == nil && identity(self) == h.pins[0]
}

func localID(id int) uint32 {
	if id < 0 || id > 2147483647 {
		return 0
	}
	return uint32(id)
}

// This private child has no manager or publisher authority. Run under
// the service identity with no credential mounts, flags or inherited env.
func readOnly(state string) int {
	if localID(os.Geteuid()) == 0 || localID(os.Getegid()) == 0 {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	reader := inspector{files{root: "/"}, localID(os.Geteuid()), localID(os.Getegid())}
	out, err := reader.inspect(ctx, state, time.Now().UTC())
	if err == errInFlight && state == active {
		return 3
	}
	if err != nil {
		return 1
	}
	b, err := json.Marshal(out)
	if err != nil {
		return 1
	}
	if n, err := os.Stdout.Write(b); err != nil || n != len(b) {
		return 1
	}
	return 0
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func execute(args []string) int {
	if len(args) == 2 && args[0] == "--read-only" {
		return readOnly(args[1])
	}
	if len(args) != 1 || args[0] != "--supervise" || os.Geteuid() != 0 || os.Getuid() != 0 {
		return 2
	}
	unix.Umask(0077)
	if unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}) != nil {
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)
	defer cancel()
	f := files{root: "/"}
	m, err := f.mandate()
	if err != nil {
		return 1
	}
	c := &custody{files: f, m: m}
	op := supervisor{custody: c, machine: &host{custody: c}, now: time.Now, pause: wait}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if op.run(ctx) != nil {
		if op.owned {
			_ = op.publish("unknown", nil, nil)
		}
		log.Error("operator_unconfirmed", "retry", false)
		return 1
	}
	log.Info("verified_terminal", "paired", op.prior.Data.Count, "expected", 288, "retry", false)
	return 0
}

func main() { os.Exit(execute(os.Args[1:])) }
