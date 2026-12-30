package web

import (
	"bytes"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"summavox/internal/config"
)

// handleOfflinePage serves the self-contained offline player shell. The
// service worker caches this exact URL so any failed navigation can fall back
// to it without depending on other static assets.
func (s *server) handleOfflinePage(w http.ResponseWriter, r *http.Request) {
	// The shell must be fully self-contained so the service worker can cache
	// one HTML response and play it with no network. Inline the pure danmaku
	// computation and offline renderer at serve time instead of requesting
	// /static/... assets that would be unavailable offline.
	target := filepath.Join(config.StaticDir, "offline.html")
	page, err := os.ReadFile(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var inline strings.Builder
	for _, name := range []string{"danmaku-fx.js", "offline-danmaku.js"} {
		script, err := os.ReadFile(filepath.Join(config.StaticDir, name))
		if err != nil {
			log.Printf("offline shell: inline %s: %v", name, err)
			continue
		}
		inline.WriteString("<script>\n")
		inline.WriteString(strings.ReplaceAll(string(script), "</script", "<\\/script"))
		inline.WriteString("\n</script>\n")
	}
	page = bytes.Replace(page, []byte("<!--INLINE_DANMAKU_RUNTIME-->"), []byte(inline.String()), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(page)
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
