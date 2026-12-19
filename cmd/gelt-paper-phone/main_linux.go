// Command gelt-paper-phone accepts only private Tailscale Serve socket traffic.
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const backend = "127.0.0.1:8770"

func panel(host, owner string, transport http.RoundTripper) http.Handler {
	proxy := httputil.ReverseProxy{
		Transport: transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		Rewrite: func(p *httputil.ProxyRequest) {
			out := p.Out
			out.URL.Scheme = "http"
			out.URL.Host = backend
			out.Host = backend
			out.Header = make(http.Header)
			for _, key := range []string{"X-Gelt-Token", "X-Gelt-Click"} {
				if v := p.In.Header.Values(key); len(v) == 1 {
					out.Header.Set(key, v[0])
				}
			}
			if out.Method == http.MethodPost {
				out.Header.Set("Origin", "http://"+backend)
			}
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Serve replaces the Unix backend Host and sets the original HTTPS authority.
		publicHost := r.Header.Values("X-Forwarded-Host")
		proto := r.Header.Values("X-Forwarded-Proto")
		login := r.Header.Values("Tailscale-User-Login")
		origin := r.Header.Values("Origin")
		read := r.Method == "GET" && (r.RequestURI == "/" || r.RequestURI == "/state")
		click := r.Method == "POST" && (r.RequestURI == "/buy" || r.RequestURI == "/sell") &&
			len(origin) == 1 && origin[0] == "https://"+host
		if r.Host != "localhost" || len(publicHost) != 1 || publicHost[0] != host ||
			len(proto) != 1 || proto[0] != "https" ||
			owner == "" || len(login) != 1 || login[0] != owner || (!read && !click) ||
			r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.Header.Get("Upgrade") != "" {
			http.Error(w, "Unavailable", http.StatusForbidden)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func listen(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err != nil || !filepath.IsAbs(path) || filepath.Clean(path) != path || !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil, os.ErrPermission
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

func run() bool {
	path := flag.String("socket", "", "absolute Unix socket inside an existing private directory")
	flag.Parse()
	host, owner := os.Getenv("GELT_PHONE_HOST"), os.Getenv("GELT_PHONE_LOGIN")
	if flag.NArg() != 0 || os.Geteuid() == 0 || os.Getuid() != os.Geteuid() ||
		!regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*[a-z0-9]:8444$`).MatchString(host) ||
		owner == "" || strings.ContainsAny(owner, ", \t\r\n") {
		return false
	}
	syscall.Umask(0077)
	l, err := listen(*path)
	if err != nil {
		return false
	}
	defer func() { _ = l.Close() }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tr := &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 36 * time.Second}
	srv := http.Server{Handler: panel(host, owner, tr), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384, ErrorLog: log.New(io.Discard, "", 0)}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	return errors.Is(srv.Serve(l), http.ErrServerClosed)
}

func main() {
	if !run() {
		os.Exit(1)
	}
}
