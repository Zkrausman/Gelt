//go:build gelt_btc_paper

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"gelt/internal/buildinfo"
	_ "gelt/pkg/notify" // Bind the default alert dispatcher.
)

const usage = `gelt-btc-paper --prepare ACCOUNT BINARY_SHA256 END_UTC BTC_QTY LIMIT_USD MAX_FEE_USD CAP_USD BASELINE_CASH
gelt-btc-paper --verify-rollback APPROVAL | --submit-once APPROVAL | --inspect APPROVAL
gelt-btc-paper --cancel APPROVAL BROKER_ID | --stop
gelt-btc-paper --audit-paper-drift SHADOW.jsonl PAPER.jsonl [THRESHOLD_BPS]`

func binaryHash() string {
	f, e := os.Open("/proc/self/exe")
	if e != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (r runner) execute(ctx context.Context, args []string) (receipt, error) {
	if len(args) == 1 && args[0] == "--stop" {
		return receipt{Status: "stopped", Hold: true}, r.state.stop()
	}
	if len(args) == 9 && args[0] == "--prepare" {
		a := [9]string(args)
		end, err := time.Parse(time.RFC3339, a[3])
		if err != nil {
			return receipt{}, errHold
		}
		return r.prepare(ctx, plan{Account: a[1], Release: a[2], Qty: a[4], Price: a[5], MaxFeeUSD: a[6], CapUSD: a[7], Cash: a[8], Start: r.now(), End: end})
	}
	if len(args) < 2 {
		return receipt{}, errHold
	}
	m, err := r.state.load(args[1], r.release)
	if err != nil {
		return receipt{}, errHold
	}
	if len(args) == 3 && args[0] == "--cancel" && validID(args[2]) {
		return r.rollback(ctx, m, args[2])
	}
	if len(args) != 2 {
		return receipt{}, errHold
	}
	switch args[0] {
	case "--verify-rollback":
		if m.remaining(r.now()) <= 0 || r.api.preflight(ctx, m) != nil {
			_ = r.state.stop()
			return receipt{}, errHold
		}
		err = r.state.locked(func() error {
			if !r.state.absent("stop") || !r.state.absent("intent") || m.remaining(r.now()) <= 0 {
				return errHold
			}
			return r.state.once("rollback", []byte(m.approval()))
		})
		return receipt{Status: "rollback_preflight", ClientID: m.client()}, err
	case "--submit-once":
		return r.submit(ctx, m)
	case "--inspect":
		return r.rollback(ctx, m, "")
	}
	return receipt{}, errHold
}

func entry(args []string) error {
	return dispatch(args, windowMain)
}

func dispatch(args []string, runWindow func([]string) error) error {
	if len(args) > 0 && args[0] == driftCommand {
		return driftReport(args[1:], os.Stdout)
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "--window-") {
		return runWindow(args)
	}
	if len(args) == 1 && args[0] == "--manual-ui" {
		return serveManual()
	}
	if len(args) > 0 && (args[0] == marketCommand || args[0] == sessionCommand || args[0] == sessionStop) {
		// No operational binding in this release.
		return sessionEntry(args, nil, os.Stdout)
	}
	if len(args) == 1 && args[0] == "--help" {
		_, err := fmt.Println(usage)
		return err
	}
	if len(args) == 0 || os.Getuid() == 0 {
		return errHold
	}
	owner, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || owner.HomeDir == "" {
		return errHold
	}
	stop := len(args) == 1 && args[0] == "--stop"
	r := runner{now: clock}
	if !stop {
		switch args[0] {
		case "--prepare":
			if len(args) != 9 {
				return errHold
			}
		case "--submit-once", "--verify-rollback", "--inspect":
			if len(args) != 2 {
				return errHold
			}
		case "--cancel":
			if len(args) != 3 || !validID(args[2]) {
				return errHold
			}
		default:
			return errHold
		}
		st, e := os.Stdin.Stat()
		if e != nil || st.Mode()&os.ModeNamedPipe == 0 || os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
			return errHold
		}
		raw, e := io.ReadAll(io.LimitReader(os.Stdin, 515))
		if e != nil || len(raw) > 514 {
			return errHold
		}
		parts := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
		clear(raw)
		if len(parts) != 2 || !validAuth(parts[0]) || !validAuth(parts[1]) {
			return errHold
		}
		r.api = paperAPI{parts[0], parts[1], fixedTransport()}
		r.release = binaryHash()
		if r.release == "" {
			return errHold
		}
	}
	// Cover in-flight legacy POSTs as well as the short journal grant.
	if args[0] == "--submit-once" {
		guard, e := openPrivateDir(filepath.Join(owner.HomeDir, ".gelt-brk150-paper"))
		if e != nil {
			return errHold
		}
		defer func() { _ = guard.dir.Close() }()
		if unix.Flock(int(guard.dir.Fd()), unix.LOCK_SH|unix.LOCK_NB) != nil {
			return errHold
		}
	}
	r.state, err = openStore(owner.HomeDir)
	if err != nil {
		return errHold
	}
	defer func() { _ = r.state.dir.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	out, err := r.execute(ctx, args)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func main() {
	if buildinfo.PrintVersion("gelt-btc-paper") {
		return
	}
	if err := entry(os.Args[1:]); err != nil {
		if len(os.Args) > 1 && os.Args[1] == driftCommand {
			_, _ = fmt.Fprintln(os.Stderr, "offline drift audit failed")
		} else {
			_, _ = fmt.Fprintln(os.Stderr, failureText(os.Args[1:], err))
		}
		os.Exit(1)
	}
}
