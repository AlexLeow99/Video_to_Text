package web

import (
	"fmt"
	"net/http"
	"path/filepath"

	"summavox/internal/config"
	"summavox/internal/media"
)

// videoQualityOption is one entry in the player's quality menu. Height 0 is the
// untouched original upload ("Original"/"原画").
type videoQualityOption struct {
	Label    string
	Src      string
	Height   int
	Selected bool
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
	options := []videoQualityOption{original}
	input := filepath.Join(config.VideosDir, filename+".mp4")
	heights := media.RenditionHeights(input)
	for _, height := range heights {
		options = append(options, videoQualityOption{
			Label:  fmt.Sprintf("%dP", height),
			Src:    fmt.Sprintf("/static/videos/renditions/%s_%dp.mp4", filename, height),
			Height: height,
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
