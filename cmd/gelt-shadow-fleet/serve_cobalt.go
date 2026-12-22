package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"gelt/internal/lifecycle"
	"gelt/pkg/server"
)

// Pin localhost to a literal address without consulting the resolver.
func cobaltAddress(addr string) (string, error) {
	if addr == "" {
		return "127.0.0.1:8090", nil
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || (host != "localhost" && host != "127.0.0.1" && host != "::1") || net.JoinHostPort(host, port) != addr {
		return "", errOperator
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", errOperator
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port), nil
}

func serveCobalt(ctx context.Context, values map[string]string, out io.Writer) error {
	addr, err := cobaltAddress(values["addr"])
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	authority := ln.Addr().String()
	srv := &http.Server{
		Handler:                      cobaltHandler(values, authority),
		BaseContext:                  func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout:            5 * time.Second,
		IdleTimeout:                  30 * time.Second,
		DisableGeneralOptionsHandler: true,
	}
	if _, err := fmt.Fprintln(out, "http://"+authority); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		// BaseContext also cancels the console's long-lived event streams.
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(drain); err != nil {
			_ = srv.Close()
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

type cobaltHead struct{ http.ResponseWriter }

func (cobaltHead) Write(p []byte) (int, error) { return len(p), nil }

func cobaltHandler(values map[string]string, authority string) http.Handler {
	paths := lifecycle.DigestInputs{Fleet: values["fleet"], Lifecycle: values["lifecycle"], Store: values["store"], Research: values["research"]}
	console := server.NewCobaltConsole(server.CobaltFiles{Fleet: paths.Fleet, Lifecycle: paths.Lifecycle, Funnel: paths.Research})
	dir := values["paper-journal"]
	if dir == "" {
		dir = os.Getenv("GELT_PAPER_JOURNAL_DIR")
	}
	journal := server.NewPaperJournalHandler(dir)
	_, port, _ := net.SplitHostPort(authority)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Read only", http.StatusMethodNotAllowed)
			return
		}
		host := r.Host
		if port == "80" && (host == "localhost" || host == "127.0.0.1" || host == "[::1]") {
			host += ":80"
		}
		if host != authority && host != "localhost:"+port {
			http.Error(w, "Invalid host", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/api/v1/paper-journal" {
			journal.ServeHTTP(w, r)
			return
		}
		// The operations console only accepts GET. HEAD must never start SSE.
		if r.Method == http.MethodHead {
			if r.URL.Path == "/events" {
				w.Header().Set("Content-Type", "text/event-stream")
				return
			}
			w = cobaltHead{w}
			r = r.Clone(r.Context())
			r.Method = http.MethodGet
		}
		if r.URL.Path == "/api/v1/digest" {
			report, err := lifecycle.Digest(paths, "daily", time.Now())
			if err != nil {
				http.Error(w, "Invalid offline export", http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(report)
			return
		}
		console.ServeHTTP(w, r)
	})
}
