package web

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"

	"summavox/internal/store"
)

// publicProfileView is an allow-listed projection of a user row. It must never
// gain the private email or password fields from store.User.
type publicProfileView struct {
	Username    string
	DisplayName string
	Bio         string
	CreatedAt   string
	AvatarURL   string
	ProfileURL  string
	Stats       store.PublicStats
}

// loadPublicProfile returns (nil, nil) for an unknown username.
func loadPublicProfile(username string) (*publicProfileView, error) {
	info, err := store.UserByUsername(username)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, nil
	}
	stats, err := store.PublicProfileStatsFor(info.Username)
	if err != nil {
		return nil, err
	}
	displayName := strings.TrimSpace(info.DisplayName)
	if displayName == "" {
		displayName = info.Username
	}
	escaped := url.PathEscape(info.Username)
	return &publicProfileView{
		Username:    info.Username,
		DisplayName: displayName,
		Bio:         strings.TrimSpace(info.Bio),
		CreatedAt:   info.CreatedAt,
		AvatarURL:   "/avatar/" + escaped,
		ProfileURL:  "/u/" + escaped,
		Stats:       stats,
	}, nil
}

func (s *server) handlePublicProfile(w http.ResponseWriter, r *http.Request) {
	profile, err := loadPublicProfile(r.PathValue("username"))
	if err != nil {
		log.Printf("load public profile: %v", err)
		http.Error(w, T(r, "user_preview.load_failed"), http.StatusInternalServerError)
		return
	}
	if profile == nil {
		http.NotFound(w, r)
		return
	}
	videos, err := store.PublicUploadsByUser(profile.Username)
	if err != nil {
		log.Printf("load public uploads %s: %v", profile.Username, err)
		http.Error(w, T(r, "user_preview.load_failed"), http.StatusInternalServerError)
		return
	}
	renderPage(w, r, "publicProfile",
		fmt.Sprintf("%s (@%s) - %s", profile.DisplayName, profile.Username, siteName),
		data{
			"profile":       profile,
			"videos":        videos,
			"durationLabel": profileDurationLabel(profile.Stats.DurationSeconds, r),
			"isSelf":        sessionUser(r) == profile.Username,
		})
}

// handlePublicProfilePreview powers the small popup shown before a visitor
// chooses to open the full public profile page.
func (s *server) handlePublicProfilePreview(w http.ResponseWriter, r *http.Request) {
	profile, err := loadPublicProfile(r.PathValue("username"))
	if err != nil {
		log.Printf("load public profile preview: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "user_preview.load_failed")})
		return
	}
	if profile == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": T(r, "public_profile.not_found")})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"username":     profile.Username,
		"display_name": profile.DisplayName,
		"bio":          profile.Bio,
		"joined":       profile.CreatedAt,
		"avatar_url":   profile.AvatarURL,
		"profile_url":  profile.ProfileURL,
		"stats": map[string]any{
			"videos":     profile.Stats.Videos,
			"watch_time": profileDurationLabel(profile.Stats.DurationSeconds, r),
			"comments":   profile.Stats.Comments,
			"danmaku":    profile.Stats.Danmaku,
		},
	})
}
