package web

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"summavox/internal/store"
)

// uploadVisibleTo treats ready+published videos as public. The owner can
// always preview their own unfinished or unpublished upload.
func uploadVisibleTo(r *http.Request, record *store.Upload) bool {
	if record == nil {
		return false
	}
	if owner := sessionUser(r); owner != "" && owner == record.Username {
		return true
	}
	return record.Status == "ready" && record.Published
}

// visibleUploadForAPI loads a video and hides drafts/non-ready uploads from
// everyone except their owner.
func visibleUploadForAPI(w http.ResponseWriter, r *http.Request, filename string) (*store.Upload, bool) {
	record, err := store.UploadByFilename(filename)
	if err != nil {
		log.Printf("load upload %s: %v", filename, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load this video."})
		return nil, false
	}
	if record == nil || !uploadVisibleTo(r, record) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Video not found."})
		return nil, false
	}
	return record, true
}

// handleReaction lets a signed-in viewer like, dislike or clear their reaction.
func (s *server) handleReaction(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "player.login_to_react")})
		return
	}
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		summary, err := store.ReactionSummaryFor(filename, user)
		if err != nil {
			log.Printf("reaction summary %s: %v", filename, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "player.reaction_failed")})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"likes": summary.Likes, "dislikes": summary.Dislikes, "user_reaction": summary.UserReaction,
		})
		return
	}
	if record.Status != "ready" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "player.reactions_not_ready")})
		return
	}
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var body struct {
		Reaction string `json:"reaction"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	value := 0
	switch body.Reaction {
	case "like":
		value = 1
	case "dislike":
		value = -1
	case "none":
		value = 0
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if err := store.SetReaction(filename, user, value); err != nil {
		log.Printf("set reaction %s by %s: %v", filename, user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "player.reaction_failed")})
		return
	}
	summary, err := store.ReactionSummaryFor(filename, user)
	if err != nil {
		log.Printf("reaction summary %s: %v", filename, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "player.reaction_failed")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"likes": summary.Likes, "dislikes": summary.Dislikes, "user_reaction": summary.UserReaction,
	})
}

// publishRedirectTarget returns where the publish toggle should land. Only the
// video's own preview and the manage list are accepted, so a hidden "next"
// field can never turn this endpoint into an open redirect.
func publishRedirectTarget(r *http.Request, filename string) string {
	next := strings.TrimSpace(r.FormValue("next"))
	if next == "/player/"+filename || next == "/manageVideo" {
		return next
	}
	return "/manageVideo"
}

// handlePublish toggles public listing. It is a normal form POST from the
// owner's manage page or preview page, with the same login + ownership checks
// as delete.
func (s *server) handlePublish(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		addFlash(w, r, "error", T(r, "profile.invalid_request"))
		http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
		return
	}
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	target := publishRedirectTarget(r, filename)
	publish := r.FormValue("published") == "1"
	if publish && record.Status != "ready" {
		addFlash(w, r, "error", T(r, "flash.publish_not_ready"))
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	if err := store.SetPublished(filename, publish); err != nil {
		if store.IsNoRows(err) {
			http.NotFound(w, r)
			return
		}
		log.Printf("publish toggle %s: %v", filename, err)
		addFlash(w, r, "error", T(r, "flash.publish_failed"))
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	if publish {
		addFlash(w, r, "message", T(r, "flash.video_published"))
	} else {
		addFlash(w, r, "message", T(r, "flash.video_unpublished"))
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
