package web

import (
	"log"
	"net/http"

	"summavox/internal/store"
)

// handleWatchLater renders the signed-in user's flat "watch later" list.
func (s *server) handleWatchLater(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	items, err := store.ListWatchLater(user)
	if err != nil {
		log.Printf("list watch later for %s: %v", user, err)
		http.Error(w, "Could not load watch later.", http.StatusInternalServerError)
		return
	}
	for i := range items {
		items[i].WatchLater = true
	}
	applyFavoriteCounts(items)
	renderPage(w, r, "watchLater", T(r, "library.watch_later_title"), data{
		"watchLater":      items,
		"watchLaterCount": len(items),
	})
}

// handleWatchLaterList returns the viewer's saved filenames so buttons can
// resync after an in-place login or bfcache restore.
func (s *server) handleWatchLaterList(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	items, err := store.ListWatchLater(user)
	if err != nil {
		log.Printf("list watch later for %s: %v", user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.load_failed")})
		return
	}
	filenames := make([]string, 0, len(items))
	for _, item := range items {
		filenames = append(filenames, item.Filename)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"watchLater": filenames,
		"count":      len(filenames),
	})
}

// handleWatchLaterItem reads or updates one video's watch-later state. It
// requires login, a visible ready video, and same-origin JSON writes.
func (s *server) handleWatchLaterItem(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if record.Status != "ready" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.watch_later_not_ready")})
		return
	}
	if r.Method == http.MethodGet {
		saved, err := store.IsWatchLater(filename, user)
		if err != nil {
			log.Printf("watch later state %s for %s: %v", filename, user, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.watch_later_failed")})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"filename": filename, "watchLater": saved})
		return
	}
	var body struct {
		WatchLater *bool `json:"watchLater"`
	}
	if !decodeSameOriginJSON(w, r, &body) {
		return
	}
	if body.WatchLater == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if err := store.SetWatchLater(filename, user, *body.WatchLater); err != nil {
		log.Printf("set watch later %s for %s: %v", filename, user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.watch_later_failed")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"filename": filename, "watchLater": *body.WatchLater})
}
