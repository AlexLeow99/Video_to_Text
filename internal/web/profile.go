package web

import (
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"summavox/internal/store"
)

const (
	maxDisplayNameRunes = 40
	maxBioRunes         = 180
	maxEmailBytes       = 254
	minPasswordRunes    = 8
	maxPasswordRunes    = 128
	maxProfileJSONBytes = 64 << 10
)

func (s *server) handleProfile(w http.ResponseWriter, r *http.Request) {
	username, ok := requireLogin(w, r)
	if !ok {
		return
	}
	info, err := store.UserByUsername(username)
	if err != nil {
		log.Printf("load profile %s: %v", username, err)
		http.Error(w, "Could not load profile.", http.StatusInternalServerError)
		return
	}
	if info == nil {
		clearSession(w)
		addFlash(w, r, "error", T(r, "flash.please_login"))
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	stats, err := store.ProfileStatsFor(username)
	if err != nil {
		log.Printf("load profile stats %s: %v", username, err)
		http.Error(w, "Could not load profile.", http.StatusInternalServerError)
		return
	}
	recent, err := store.RecentUploadsByUser(username, 4)
	if err != nil {
		log.Printf("load recent uploads %s: %v", username, err)
		recent = nil
	}
	displayName := strings.TrimSpace(info.DisplayName)
	if displayName == "" {
		displayName = info.Username
	}
	renderPage(w, r, "profile", T(r, "nav.profile"), data{
		"info":               info,
		"profileDisplayName": displayName,
		"profileBio":         strings.TrimSpace(info.Bio),
		"stats":              stats,
		"durationLabel":      profileDurationLabel(stats.DurationSeconds, r),
		"recent":             recent,
		"hasCustomAvatar":    hasCustomAvatar(info.ID, info.Username),
	})
}

func profileDurationLabel(seconds float64, r *http.Request) string {
	if seconds <= 0 {
		return T(r, "profile.duration_zero")
	}
	minutes := int(math.Round(seconds / 60))
	if minutes < 1 {
		return T(r, "profile.duration_under_minute")
	}
	if minutes < 60 {
		return T(r, "profile.duration_minutes", "n", minutes)
	}
	hours, rest := minutes/60, minutes%60
	if rest == 0 {
		return T(r, "profile.duration_hours", "hours", hours)
	}
	return T(r, "profile.duration_hours_minutes", "hours", hours, "minutes", rest)
}

func sameOriginRequest(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true // non-browser API clients; browsers send Origin on cross-site POST
	}
	parsed, err := url.Parse(origin)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") &&
		strings.EqualFold(parsed.Host, r.Host)
}

// profileAPIUser authenticates a profile API request and verifies that the
// signed-in username still belongs to a real row. It also rejects cross-origin
// browser writes, complementing the SameSite=Lax session cookie.
func profileAPIUser(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	username := sessionUser(r)
	if username == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return nil, false
	}
	if !sameOriginRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": T(r, "profile.invalid_request")})
		return nil, false
	}
	info, err := store.UserByUsername(username)
	if err != nil {
		log.Printf("load profile account %s: %v", username, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "profile.load_failed")})
		return nil, false
	}
	if info == nil {
		clearSession(w)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return nil, false
	}
	return info, true
}

func decodeProfileJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxProfileJSONBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	return true
}

func (s *server) handleProfileUpdate(w http.ResponseWriter, r *http.Request) {
	info, ok := profileAPIUser(w, r)
	if !ok {
		return
	}
	username := info.Username
	var body struct {
		DisplayName string `json:"display_name"`
		Bio         string `json:"bio"`
		Email       string `json:"email"`
	}
	if !decodeProfileJSON(w, r, &body) {
		return
	}
	if !utf8.ValidString(body.DisplayName) || !utf8.ValidString(body.Bio) || !utf8.ValidString(body.Email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	displayName := strings.TrimSpace(body.DisplayName)
	if strings.IndexFunc(displayName, func(rn rune) bool { return unicode.IsControl(rn) }) >= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_display_name")})
		return
	}
	if utf8.RuneCountInString(displayName) > maxDisplayNameRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_display_name")})
		return
	}
	bio := strings.ReplaceAll(body.Bio, "\r\n", "\n")
	bio = strings.ReplaceAll(bio, "\r", "\n")
	bio = strings.TrimSpace(bio)
	if strings.IndexFunc(bio, func(rn rune) bool { return unicode.IsControl(rn) && rn != '\n' && rn != '\t' }) >= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_bio")})
		return
	}
	if utf8.RuneCountInString(bio) > maxBioRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_bio")})
		return
	}
	email := strings.TrimSpace(body.Email)
	if len(email) > maxEmailBytes || !emailRe.MatchString(email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_email")})
		return
	}
	if err := store.UpdateUserProfile(username, email, displayName, bio); err != nil {
		log.Printf("update profile %s: %v", username, err)
		if store.IsNoRows(err) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "profile.save_failed")})
		return
	}
	// Comment display names are joined from the user profile, so a profile
	// change invalidates every video's cached comment rendering.
	s.commentRevs.bumpAll()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "display_name": displayName, "bio": bio, "email": email,
	})
}

func (s *server) handleProfilePassword(w http.ResponseWriter, r *http.Request) {
	info, ok := profileAPIUser(w, r)
	if !ok {
		return
	}
	username := info.Username
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if !decodeProfileJSON(w, r, &body) {
		return
	}
	if body.CurrentPassword == "" || body.NewPassword == "" || body.ConfirmPassword == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.password_required")})
		return
	}
	if !utf8.ValidString(body.CurrentPassword) || !utf8.ValidString(body.NewPassword) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if n := utf8.RuneCountInString(body.NewPassword); n < minPasswordRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.password_too_short")})
		return
	} else if n > maxPasswordRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.password_too_long")})
		return
	}
	if body.NewPassword != body.ConfirmPassword {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.password_mismatch")})
		return
	}
	if body.NewPassword == body.CurrentPassword {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.password_same")})
		return
	}
	if !store.CheckPassword(info.Password, body.CurrentPassword) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.wrong_password")})
		return
	}
	if err := store.UpdatePasswordHash(username, store.HashPassword(body.NewPassword)); err != nil {
		log.Printf("update password %s: %v", username, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "profile.password_failed")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
