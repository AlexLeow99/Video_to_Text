package web

import (
	"net/http"
	"os"
	"strings"
)

// videoSubtitleTrack describes one WebVTT subtitle file that is present on
// disk for a video. Lang is "def" for the original/default subtitle and the
// language name for translated variants; Label is ready for display.
type videoSubtitleTrack struct {
	Lang    string `json:"lang"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
	Src     string `json:"src"`
	Size    int64  `json:"size"`
}

// subtitleTracks lists only subtitle files that actually exist and are
// non-empty. The normal player renders a default track whenever subtitles are
// enabled, but an offline cache should never claim a track it cannot play.
func subtitleTracks(r *http.Request, filename string, enabled bool) []videoSubtitleTrack {
	tracks := make([]videoSubtitleTrack, 0)
	if !enabled || filename == "" {
		return tracks
	}
	if info, err := os.Stat(subtitlePath(filename)); err == nil && info.Size() > 0 {
		tracks = append(tracks, videoSubtitleTrack{
			Lang:    "def",
			Label:   T(r, "player.subtitle_default"),
			Default: true,
			Src:     "/static/subtitles/" + filename + ".vtt",
			Size:    info.Size(),
		})
	}
	for _, language := range languageTargets(filename) {
		language = strings.TrimSpace(language)
		if language == "" {
			continue
		}
		info, err := os.Stat(subtitlePath(filename + "_" + language))
		if err != nil || info.Size() <= 0 {
			continue
		}
		tracks = append(tracks, videoSubtitleTrack{
			Lang:    language,
			Label:   language,
			Default: false,
			Src:     "/static/subtitles/" + filename + "_" + language + ".vtt",
			Size:    info.Size(),
		})
	}
	return tracks
}

// handleVideoSubtitles exposes the available subtitle tracks so the cache
// pipeline can save them alongside the video and danmaku. FeatureSubtitles is
// the master switch, matching the normal player's track/subtitle controls.
func (s *server) handleVideoSubtitles(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if record.Status != "ready" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.subtitle_unavailable")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"filename": filename,
		"enabled":  record.FeatureSubtitles,
		"tracks":   subtitleTracks(r, filename, record.FeatureSubtitles),
	})
}
