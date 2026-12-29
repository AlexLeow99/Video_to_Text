package web

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"summavox/internal/store"
)

// applyFavoriteFlags decorates upload cards with the signed-in viewer's
// favorite state in one query, avoiding a per-card lookup.
func applyFavoriteFlags(records []store.Upload, user string) {
	if user == "" || len(records) == 0 {
		return
	}
	filenames, err := store.ListFavoriteFilenames(user)
	if err != nil {
		log.Printf("load favorite flags for %s: %v", user, err)
		return
	}
	favorited := make(map[string]bool, len(filenames))
	for _, filename := range filenames {
		favorited[filename] = true
	}
	for i := range records {
		records[i].Favorited = favorited[records[i].Filename]
	}
}

// handleFavorites renders the signed-in user's account favorites and the
// browser-local offline cache manager (rendered by cache.js).
func (s *server) handleFavorites(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	favorites, err := store.ListFavorites(user)
	if err != nil {
		log.Printf("list favorites for %s: %v", user, err)
		http.Error(w, "Could not load favorites.", http.StatusInternalServerError)
		return
	}
	renderPage(w, r, "favorites", T(r, "library.title"), data{
		"favorites":     favorites,
		"favoriteCount": len(favorites),
	})
}

// handleFavoritesList returns the viewer's visible favorited filenames so
// client-side buttons can resync after an in-place login or a bfcache restore.
// It uses the same visibility rules as the favorites page, so rows for deleted
// or other users' unpublished videos are not reported.
func (s *server) handleFavoritesList(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	favorites, err := store.ListFavorites(user)
	if err != nil {
		log.Printf("list favorites for %s: %v", user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.load_failed")})
		return
	}
	filenames := make([]string, 0, len(favorites))
	for _, favorite := range favorites {
		filenames = append(filenames, favorite.Filename)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"favorites": filenames,
		"count":     len(filenames),
	})
}

// handleFavorite reads or updates one video's favorite state. It mirrors the
// reaction API: login is required, the video must be visible to the caller,
// and writes must be same-origin JSON.
func (s *server) handleFavorite(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.favorite_not_ready")})
		return
	}
	if r.Method == http.MethodGet {
		favorited, err := store.IsFavorite(filename, user)
		if err != nil {
			log.Printf("favorite state %s for %s: %v", filename, user, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"filename": filename, "favorited": favorited})
		return
	}
	if !sameOriginRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var body struct {
		Favorited *bool `json:"favorited"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Favorited == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if err := store.SetFavorite(filename, user, *body.Favorited); err != nil {
		log.Printf("set favorite %s for %s: %v", filename, user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"filename": filename, "favorited": *body.Favorited})
}
