package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"summavox/internal/config"
	"summavox/internal/media"
)

// videoQualityOption is one entry in the player's quality menu. Height 0 is the
// untouched original upload ("Original"/"原画").
type videoQualityOption struct {
	Label    string `json:"label"`
	Src      string `json:"src"`
	Height   int    `json:"height"`
	Size     int64  `json:"size"`
	Selected bool   `json:"selected"`
}

func videoFileSize(path string) int64 {
	if info, err := os.Stat(path); err == nil {
		return info.Size()
	}
	return 0
}

// videoQualityOptions inspects generated variant files for a ready video.
// Existing lower resolutions become selectable; 1080P is the default when
// available (so 4K sources do not have to stream at full size on first play),
// otherwise the original remains selected. Videos without renditions produce a
// single option and no quality control.
func videoQualityOptions(r *http.Request, filename string) ([]videoQualityOption, videoQualityOption) {
	original := videoQualityOption{
		Label: T(r, "player.quality_original"),
		Src:   "/static/videos/" + filename + ".mp4",
	}
	input := filepath.Join(config.VideosDir, filename+".mp4")
	original.Size = videoFileSize(input)
	options := []videoQualityOption{original}
	heights := media.RenditionHeights(input)
	for _, height := range heights {
		options = append(options, videoQualityOption{
			Label:  fmt.Sprintf("%dP", height),
			Src:    fmt.Sprintf("/static/videos/renditions/%s_%dp.mp4", filename, height),
			Height: height,
			Size:   videoFileSize(filepath.Join(config.VideosDir, "renditions", fmt.Sprintf("%s_%dp.mp4", filename, height))),
		})
	}
	selectedHeight := 0
	for _, height := range heights {
		if height == 1080 {
			selectedHeight = 1080
			break
		}
	}
	selected := options[0]
	for i := range options {
		options[i].Selected = options[i].Height == selectedHeight
		if options[i].Selected {
			selected = options[i]
		}
	}
	return options, selected
}

// handleVideoQualities exposes the available renditions so the cache dialog can
// let the user choose which quality to save locally before downloading.
func (s *server) handleVideoQualities(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if record.Status != "ready" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.quality_unavailable")})
		return
	}
	options, selected := videoQualityOptions(r, filename)
	writeJSON(w, http.StatusOK, map[string]any{
		"filename":       filename,
		"qualities":      options,
		"selected_src":   selected.Src,
		"selected_label": selected.Label,
	})
}
