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

// normalize enforces the upload-time invariant that choosing an AI feature
// also chooses subtitles. It is deliberately NOT used when reading stored
// flags or saving the edit form: AI flags may stay true as dormant preferences
// while subtitles is off, and the player/API gates require subtitles on top
// of each AI flag.
func (f *videoFeatures) normalize() {
	if f.AISummary || f.AITags || f.AIAsk {
		f.Subtitles = true
	}
}

// readVideoFeatures reads the four upload feature switches. present reports
// whether any feature key was posted at all: new uploads treat absent values
// as disabled. AI switches imply subtitles at upload time. The edit form uses
// applyEditVideoFeatures instead, which preserves dormant AI flags.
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

// featuresOf returns the feature switches stored on an upload exactly as
// stored. Dormant AI flags (true while subtitles is off) are preserved.
func featuresOf(record *store.Upload) videoFeatures {
	if record == nil {
		return videoFeatures{}
	}
	return videoFeatures{
		Subtitles: record.FeatureSubtitles,
		AISummary: record.FeatureAISummary,
		AITags:    record.FeatureAITags,
		AIAsk:     record.FeatureAIAsk,
	}
}

// applyEditVideoFeatures overlays the feature fields posted by the video info
// editor on top of the stored flags. The current edit form posts only
// featureSubtitles, so the AI flags are preserved unchanged (including dormant
// AI preferences while subtitles is off). Legacy forms and direct POSTs that
// still post featureAISummary/featureAITags/featureAIAsk are applied
// presence-aware on top of the previous flags: a present hidden "0" with no
// checked box clears that flag, while an absent field preserves it. Missing
// featureSubtitles preserves the stored subtitles flag; AI flags never force
// subtitles on here.
func applyEditVideoFeatures(r *http.Request, previous videoFeatures) videoFeatures {
	if r.PostForm == nil {
		_ = r.ParseForm()
	}
	features := previous
	if _, ok := r.PostForm["featureSubtitles"]; ok {
		features.Subtitles = postFlag(r, "featureSubtitles")
	}
	if _, ok := r.PostForm["featureAISummary"]; ok {
		features.AISummary = postFlag(r, "featureAISummary")
	}
	if _, ok := r.PostForm["featureAITags"]; ok {
		features.AITags = postFlag(r, "featureAITags")
	}
	if _, ok := r.PostForm["featureAIAsk"]; ok {
		features.AIAsk = postFlag(r, "featureAIAsk")
	}
	return features
}
