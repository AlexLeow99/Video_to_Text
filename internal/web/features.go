package web

import (
	"net/http"
	"strings"

	"summavox/internal/store"
)

// videoFeatures are the per-video feature switches chosen at upload time and
// editable later in the video info editor.
type videoFeatures struct {
	Subtitles bool
	AISummary bool
	AITags    bool
	AIAsk     bool
}

// featureKeys are the posted form fields for the feature switches, in the
// same order as the struct fields above.
var featureKeys = [4]string{"featureSubtitles", "featureAISummary", "featureAITags", "featureAIAsk"}

// postFlag reports whether any posted value for key is truthy. Feature
// checkboxes post a hidden "0" followed by the checkbox value "1", so the
// presence of any truthy value wins.
func postFlag(r *http.Request, key string) bool {
	if r.PostForm == nil {
		_ = r.ParseForm()
	}
	for _, value := range r.PostForm[key] {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "1", "on", "true", "yes":
			return true
		}
	}
	return false
}

// normalize enforces the invariant that AI features require subtitles.
func (f *videoFeatures) normalize() {
	if f.AISummary || f.AITags || f.AIAsk {
		f.Subtitles = true
	}
}

// readVideoFeatures reads the four feature switches. present reports whether
// any feature key was posted at all: direct POSTs that predate the feature
// switches keep the stored flags on edit, while new uploads treat absent
// values as disabled. AI switches imply subtitles.
func readVideoFeatures(r *http.Request) (videoFeatures, bool) {
	if r.PostForm == nil {
		_ = r.ParseForm()
	}
	present := false
	for _, key := range featureKeys {
		if _, ok := r.PostForm[key]; ok {
			present = true
			break
		}
	}
	features := videoFeatures{
		Subtitles: postFlag(r, "featureSubtitles"),
		AISummary: postFlag(r, "featureAISummary"),
		AITags:    postFlag(r, "featureAITags"),
		AIAsk:     postFlag(r, "featureAIAsk"),
	}
	features.normalize()
	return features, present
}

// featuresOf returns the effective feature switches stored on an upload.
func featuresOf(record *store.Upload) videoFeatures {
	if record == nil {
		return videoFeatures{}
	}
	features := videoFeatures{
		Subtitles: record.FeatureSubtitles,
		AISummary: record.FeatureAISummary,
		AITags:    record.FeatureAITags,
		AIAsk:     record.FeatureAIAsk,
	}
	features.normalize()
	return features
}
