package server

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
)

//go:embed web/*
var webFS embed.FS

// getFileSystem returns a sub-filesystem for the web directory.
func getFileSystem() http.FileSystem {
	fsys, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	return http.FS(fsys)
}

func (s *TelemetryServer) serveStaticFiles() {
	cobalt := cobaltViewer()
	s.mux.Handle("/api/v1/paper-journal", configuredJournal())
	// Custom handler for root to handle theme switching
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		root := r.URL.Path == "/" || r.URL.Path == "/index.html"
		if (root || strings.HasPrefix(r.URL.Path, "/cobalt/")) && r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "Only GET is supported.", http.StatusMethodNotAllowed)
			return
		}
		if !root {
			// For all other files (like static/app.js), serve them normally
			http.FileServer(getFileSystem()).ServeHTTP(w, r)
			return
		}

		theme := r.URL.Query().Get("theme")
		var fileToServe string

		switch theme {
		case "glass":
			fileToServe = "theme_glass.html"
		case "blueprint":
			fileToServe = "theme_blueprint.html"
		case "retro":
			fileToServe = "theme_retro.html"
		case "cyberpunk":
			fileToServe = "theme_cyberpunk.html"
		default:
			cobalt(w, r)
			return
		}

		content, err := webFS.ReadFile("web/" + fileToServe)
		if err != nil {
			http.Error(w, "Theme file not found", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/html")
		if _, err := w.Write(content); err != nil {
			slog.Warn("failed to write static theme response", "error", err)
		}
	})
}
