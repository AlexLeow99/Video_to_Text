package web

import (
	"net/http"
	"strings"
	"testing"
)

// The edit page groups the AI tag editor with the subtitle/AI-language area:
// subtitle editor -> AI language select -> tags module -> description -> save
// actions. Keep this order stable so the tags module never slips back below
// the description.
func TestVideoInfoEditorPlacesTagsBetweenSubtitleAndDescription(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "layout_owner")
	seedFeatureUpload(t, "layout-video", "Layout Video", "layout_owner", videoFeatures{Subtitles: true, AISummary: true, AITags: true})
	writeSubtitle("layout-video", featureVTT)

	resp, body := env.request(t, owner, http.MethodPost, "/manageVideo", "filename=layout-video", formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /manageVideo (edit) = %d, want 200: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `id="editForm"`) {
		t.Fatal("edit response is missing the video info form")
	}
	if got := strings.Count(body, `id="tagsField"`); got != 1 {
		t.Fatalf("tags module count = %d, want 1", got)
	}

	order := []struct {
		name   string
		marker string
	}{
		{"title", `id="title"`},
		{"subtitle editor", `id="subtitle"`},
		{"AI language select", `id="summaryLanguage"`},
		{"tags module", `id="tagsField"`},
		{"description", `id="summarize"`},
		{"save actions", `formaction="/videoInfo"`},
	}
	previous := -1
	previousName := ""
	for _, item := range order {
		index := strings.Index(body, item.marker)
		if index < 0 {
			t.Fatalf("edit page is missing %s (%s)", item.name, item.marker)
		}
		if index <= previous {
			t.Fatalf("edit page order: %s (%s) should come after %s", item.name, item.marker, previousName)
		}
		previous = index
		previousName = item.name
	}

	// The tags module must still contain every editing control; moving it must
	// not detach the module from the form or the tag-editing script hooks.
	tagsStart := strings.Index(body, `id="tagsField"`)
	descriptionStart := strings.Index(body, `id="summarize"`)
	if tagsStart < 0 || descriptionStart < 0 || tagsStart >= descriptionStart {
		t.Fatal("tags module is not between the subtitle area and the description")
	}
	tagsBlock := body[tagsStart:descriptionStart]
	for _, want := range []string{`id="tagList"`, `id="tagInput"`, `id="tagAddBtn"`, `id="generateTagsBtn"`, `formaction="/regenerateTags"`} {
		if !strings.Contains(tagsBlock, want) {
			t.Fatalf("tags module is missing %q", want)
		}
	}
	formStart := strings.Index(body, `id="editForm"`)
	formEnd := strings.Index(body[formStart:], "</form>")
	if formStart < 0 || formEnd < 0 || tagsStart < formStart || tagsStart > formStart+formEnd {
		t.Fatal("tags module is outside the edit form")
	}
}
