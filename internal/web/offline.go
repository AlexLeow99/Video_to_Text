package web

import (
	"net/http"
	"os"
	"path/filepath"

	"summavox/internal/config"
)

// handleOfflinePage serves the self-contained offline player shell. The
// service worker caches this exact URL so any failed navigation can fall back
// to it without depending on other static assets.
func (s *server) handleOfflinePage(w http.ResponseWriter, r *http.Request) {
	serveRootShell(w, r, "offline.html", "text/html; charset=utf-8")
}

// handleServiceWorker serves the root-scoped service worker. It intentionally
// has no version query: the browser checks this URL for updates on navigation
// and registration. Cache-Control: no-cache makes that check authoritative.
func (s *server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Service-Worker-Allowed", "/")
	serveRootShell(w, r, "sw.js", "application/javascript; charset=utf-8")
}

func serveRootShell(w http.ResponseWriter, r *http.Request, name, contentType string) {
	target := filepath.Join(config.StaticDir, name)
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, target)
}
