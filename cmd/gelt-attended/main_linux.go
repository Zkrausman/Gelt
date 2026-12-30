package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"gelt/internal/buildinfo"
	"gelt/pkg/broker"
	"golang.org/x/sys/unix"
)

//go:embed Observer.module.css
var observerStyleCSS string

// One reviewed replacement only. Never derive a port or a marker from input.
const attempt = "replacement-1"
const address = "127.0.0.1:8766"
const marker = ".gelt-fleet-460-attended-" + attempt + "-used"

//go:embed observer.html
var page string

//go:embed observer.js
var script string

func privateHome(slot string) (string, error) {
	uid := os.Getuid()
	if uid <= 0 || uid != os.Geteuid() {
		return "", errClosed
	}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil || !filepath.IsAbs(u.HomeDir) {
		return "", errClosed
	}
	h := u.HomeDir
	real, err := filepath.EvalSymlinks(h)
	if err != nil || real != h {
		return "", errClosed
	}
	st, err := os.Lstat(h)
	if err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 || int(st.Sys().(*syscall.Stat_t).Uid) != uid {
		return "", errClosed
	}
	if _, err = os.Lstat(filepath.Join(h, slot)); !os.IsNotExist(err) {
		return "", errClosed
	}
	return h, nil
}
func burn(home string) error { return burnSlot(home, marker) }
func burnSlot(home, slot string) error {
	d, err := os.Open(filepath.Clean(home))
	if err != nil {
		return errClosed
	}
	if unix.Mkdirat(int(d.Fd()), slot, 0700) != nil {
		_ = d.Close()
		return errClosed
	}
	return errors.Join(d.Sync(), d.Close())
}

func random() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

type controller struct {
	mu                                sync.Mutex
	app                               *session
	host, bootstrap, sessionID, nonce string
	issued                            instant
}
type reply struct {
	View               view
	Session, Challenge string
}

func same(a, b string) bool {
	return len(a) == 43 && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (c *controller) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; img-src data:; connect-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'")
	reject := func() { w.WriteHeader(http.StatusForbidden) }
	if r.Host != c.host || r.RequestURI != r.URL.Path || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		reject()
		return
	}
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/observer":
			h.Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, page)
		case "/observer.js":
			h.Set("Content-Type", "text/javascript")
			_, _ = io.WriteString(w, script)
		case "/observer.css":
			h.Set("Content-Type", "text/css")
			_, _ = io.WriteString(w, observerStyleCSS)
		default:
			reject()
		}
		return
	}
	if r.Method != http.MethodPost || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "http://"+c.host ||
		len(r.Header.Values("X-Owner")) != 1 {
		reject()
		return
	}
	token := r.Header.Get("X-Owner")
	var out reply
	c.mu.Lock()
	if r.URL.Path == "/unlock" && same(token, c.bootstrap) {
		c.bootstrap = ""
		c.sessionID = random()
		out.Session = c.sessionID
	} else if !same(token, c.sessionID) || r.URL.Path == "/unlock" {
		c.mu.Unlock()
		reject()
		return
	}
	switch r.URL.Path {
	case "/start":
		if len(r.Header.Values("X-Attempt")) != 1 || r.Header.Get("X-Attempt") != attempt ||
			len(r.Header.Values("X-Start")) != 1 || !same(r.Header.Get("X-Start"), c.nonce) {
			c.mu.Unlock()
			reject()
			return
		}
		issued := c.issued
		c.nonce = ""
		c.mu.Unlock()
		if !c.app.start(issued) {
			w.WriteHeader(http.StatusConflict)
			return
		}
	case "/stop":
		c.nonce = ""
		c.app.stop()
		c.mu.Unlock()
	case "/status", "/unlock":
		if c.app.status().State == "ready" {
			c.nonce = random()
			c.issued = c.app.now()
			out.Challenge = c.nonce
		}
		c.mu.Unlock()
	default:
		c.mu.Unlock()
		reject()
		return
	}
	out.View = c.app.status()
	h.Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func foreground() bool {
	group, err := unix.IoctlGetInt(0, unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp()
}
func replacementArgs(args []string) bool {
	return len(args) == 2 && args[0] == "--attended-public-bars" && args[1] == "--attempt="+attempt
}

func run() error {
	if headlessArgs(os.Args[1:]) {
		home, err := privateHome(headlessMarker)
		if err != nil || unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}) != nil {
			return errClosed
		}
		ctx, done := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
		defer done()
		return headless(ctx, home, clock, headlessBars, broker.CryptoShadowGuard.ReadObserverDaily, slog.Default())
	}
	if !replacementArgs(os.Args[1:]) || !foreground() {
		return errClosed
	}
	home, err := privateHome(marker)
	if err != nil {
		return errClosed
	}
	if unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}) != nil {
		return errClosed
	}
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return errClosed
	}
	defer func() { _ = tty.Close() }()
	ln, err := net.Listen("tcp4", address)
	if err != nil {
		return errClosed
	}
	defer func() { _ = ln.Close() }()
	app := &session{now: clock, logger: slog.Default(), claim: func() error { return burn(home) }, read: publicBars, v: view{State: "ready"}}
	ctrl := &controller{app: app, host: address, bootstrap: random()}
	server := &http.Server{Handler: ctrl, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 4096}
	ctx, done := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer done()
	if _, err = fmt.Fprintf(tty, "Replacement 1 · Private single-use link (keep local) http://%s/observer#%s\nCtrl+C stops the session.\n", address, ctrl.bootstrap); err != nil {
		return errClosed
	}
	exited := make(chan error, 1)
	go func() { exited <- server.Serve(ln) }()
	return supervise(ctx, app, server, exited, foreground)
}

var errDrainTimeout = errors.New("attended shutdown unconfirmed")

func supervise(ctx context.Context, app *session, server *http.Server, exited <-chan error, inForeground func() bool) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var failure error
running:
	for {
		select {
		case <-ctx.Done():
			break running
		case failure = <-exited:
			failure = errors.Join(errClosed, failure)
			break running
		case <-ticker.C:
			if !inForeground() {
				failure = errClosed
				break running
			}
			app.poll()
			if server == nil && app.status().State != "running" {
				break running
			}
		}
	}
	app.stop()
	// Stop prevents any further worker registration. Bound both the drain
	// and summary write, including when the terminal itself is blocked.
	drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		if server != nil {
			_ = server.Close()
		}
		app.workers.Wait()
		v := app.status()
		if drain.Err() != nil {
			return
		}
		if failure != nil || v.Busy || v.State != "stopped" && v.State != "expired" {
			app.logger.Error("attended session unavailable or unconfirmed", "result", v.State, "pairs", v.Samples, "gaps", v.Gaps, "get_admissions", v.GETs)
			finished <- errClosed
			return
		}
		app.logger.Info("attended session closed", "result", v.State, "pairs", v.Samples, "gaps", v.Gaps, "get_admissions", v.GETs)
		finished <- nil
	}()
	select {
	case <-drain.Done():
		return errDrainTimeout
	case err := <-finished:
		if drain.Err() != nil {
			return errDrainTimeout
		}
		return err
	}
}
func main() {
	if buildinfo.PrintVersion("gelt-attended") {
		return
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	// The supervisor owns all terminal reporting within its deadline.
	// Never retry stdout on failure, including when the handler is blocked.
	if run() != nil {
		os.Exit(1)
	}
}
