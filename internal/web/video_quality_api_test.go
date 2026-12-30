package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"summavox/internal/config"
)

type qualityOptionJSONTest struct {
	Label    string `json:"label"`
	Src      string `json:"src"`
	Height   int    `json:"height"`
	Size     int64  `json:"size"`
	Selected bool   `json:"selected"`
}

type qualitiesResponseJSONTest struct {
	Filename      string                  `json:"filename"`
	Qualities     []qualityOptionJSONTest `json:"qualities"`
	SelectedSrc   string                  `json:"selected_src"`
	SelectedLabel string                  `json:"selected_label"`
	Error         string                  `json:"error"`
}

const testErrQualityUnavailable = "Quality options are not available yet."

func writeQualityFixture(t *testing.T, filename, original string, renditions map[int]string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(config.VideosDir, filename+".mp4"), []byte(original), 0o644); err != nil {
		t.Fatalf("write original %s: %v", filename, err)
	}
	if renditions == nil {
		return
	}
	dir := filepath.Join(config.VideosDir, "renditions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create renditions dir: %v", err)
	}
	for height, content := range renditions {
		name := fmt.Sprintf("%s_%dp.mp4", filename, height)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write rendition %s: %v", name, err)
		}
	}
}

func getQualitiesForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, headers map[string]string) (int, qualitiesResponseJSONTest) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodGet, "/api/videos/"+filename+"/qualities", "", headers)
	var out qualitiesResponseJSONTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("decode qualities response %q: %v", raw, err)
		}
	}
	return resp.StatusCode, out
}

func TestVideoQualitiesAPISelectionVisibilityAndErrors(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "full", "Full Quality Video", "creator", true, true)
	seedFavoriteUpload(t, "low", "720 Only Video", "creator", true, true)
	seedFavoriteUpload(t, "plain", "Plain Video", "creator", true, true)
	seedFavoriteUpload(t, "draft", "Alice Draft", "alice", true, false)
	seedFavoriteUpload(t, "proc", "Alice Processing", "alice", false, true)

	const (
		fullOriginal  = "ORIGINAL-FULL-BYTES"
		full1080      = "HD-1080-BYTES"
		full720       = "HD-720"
		full480       = "SD-480"
		lowOriginal   = "ORIGINAL-LOW"
		low720        = "LOW-720"
		plainOriginal = "ORIGINAL-PLAIN"
		draftOriginal = "ORIGINAL-DRAFT"
		draft1080     = "DRAFT-1080"
		procOriginal  = "ORIGINAL-PROC"
	)
	writeQualityFixture(t, "full", fullOriginal, map[int]string{1080: full1080, 720: full720, 480: full480})
	writeQualityFixture(t, "low", lowOriginal, map[int]string{720: low720})
	writeQualityFixture(t, "plain", plainOriginal, nil)
	writeQualityFixture(t, "draft", draftOriginal, map[int]string{1080: draft1080})
	writeQualityFixture(t, "proc", procOriginal, nil)

	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Read-only access follows the existing visibleUploadForAPI convention:
	// guests may inspect public ready videos, while invisible videos are 404.
	status, full := getQualitiesForTest(t, env, guest, "full", nil)
	if status != http.StatusOK || full.Error != "" {
		t.Fatalf("guest qualities full = %d error=%q", status, full.Error)
	}
	if full.Filename != "full" {
		t.Fatalf("qualities filename = %q, want full", full.Filename)
	}
	wantFull := []qualityOptionJSONTest{
		{Label: "Original", Src: "/static/videos/full.mp4", Height: 0, Size: int64(len(fullOriginal)), Selected: false},
		{Label: "1080P", Src: "/static/videos/renditions/full_1080p.mp4", Height: 1080, Size: int64(len(full1080)), Selected: true},
		{Label: "720P", Src: "/static/videos/renditions/full_720p.mp4", Height: 720, Size: int64(len(full720)), Selected: false},
		{Label: "480P", Src: "/static/videos/renditions/full_480p.mp4", Height: 480, Size: int64(len(full480)), Selected: false},
	}
	if !reflect.DeepEqual(full.Qualities, wantFull) {
		t.Fatalf("full qualities = %+v, want %+v", full.Qualities, wantFull)
	}
	if full.SelectedSrc != wantFull[1].Src || full.SelectedLabel != "1080P" {
		t.Fatalf("full selection = src %q label %q, want 1080P", full.SelectedSrc, full.SelectedLabel)
	}
	// The original label is localized, while the 1080P selection is unaffected.
	status, fullZh := getQualitiesForTest(t, env, guest, "full", map[string]string{"Cookie": "lang=zh"})
	if status != http.StatusOK || len(fullZh.Qualities) != 4 || fullZh.Qualities[0].Label != "原画" || fullZh.Qualities[1].Label != "1080P" {
		t.Fatalf("zh full qualities = %d %+v", status, fullZh.Qualities)
	}
	if fullZh.SelectedSrc != wantFull[1].Src || fullZh.SelectedLabel != "1080P" {
		t.Fatalf("zh full selection = %q / %q, want 1080P", fullZh.SelectedSrc, fullZh.SelectedLabel)
	}

	// With only a 720P rendition, the original is selected by default. The
	// original label and selection label follow the UI language.
	status, low := getQualitiesForTest(t, env, guest, "low", nil)
	if status != http.StatusOK || low.Error != "" {
		t.Fatalf("guest qualities low = %d error=%q", status, low.Error)
	}
	wantLow := []qualityOptionJSONTest{
		{Label: "Original", Src: "/static/videos/low.mp4", Height: 0, Size: int64(len(lowOriginal)), Selected: true},
		{Label: "720P", Src: "/static/videos/renditions/low_720p.mp4", Height: 720, Size: int64(len(low720)), Selected: false},
	}
	if !reflect.DeepEqual(low.Qualities, wantLow) {
		t.Fatalf("low qualities = %+v, want %+v", low.Qualities, wantLow)
	}
	if low.SelectedSrc != "/static/videos/low.mp4" || low.SelectedLabel != "Original" {
		t.Fatalf("low selection = %q / %q, want original", low.SelectedSrc, low.SelectedLabel)
	}
	status, lowZh := getQualitiesForTest(t, env, guest, "low", map[string]string{"Cookie": "lang=zh"})
	if status != http.StatusOK || lowZh.SelectedLabel != "原画" || lowZh.Qualities[0].Label != "原画" || lowZh.Qualities[0].Height != 0 || lowZh.Qualities[1].Label != "720P" {
		t.Fatalf("zh low qualities = %d %+v", status, lowZh)
	}

	// A video without renditions exposes a single original option, still
	// selected, and keeps the original as the playback source.
	status, plain := getQualitiesForTest(t, env, guest, "plain", nil)
	if status != http.StatusOK || plain.Error != "" {
		t.Fatalf("guest qualities plain = %d error=%q", status, plain.Error)
	}
	wantPlain := []qualityOptionJSONTest{
		{Label: "Original", Src: "/static/videos/plain.mp4", Height: 0, Size: int64(len(plainOriginal)), Selected: true},
	}
	if !reflect.DeepEqual(plain.Qualities, wantPlain) {
		t.Fatalf("plain qualities = %+v, want single selected original %+v", plain.Qualities, wantPlain)
	}
	if plain.SelectedSrc != "/static/videos/plain.mp4" || plain.SelectedLabel != "Original" {
		t.Fatalf("plain selection = %q / %q, want original", plain.SelectedSrc, plain.SelectedLabel)
	}
	if strings.Contains(plain.SelectedSrc, "/renditions/") {
		t.Fatal("plain video must not reference a rendition")
	}

	// Invisible videos are 404: guests and other users cannot inspect Alice's
	// unpublished draft or processing upload, nor a missing filename.
	for _, tc := range []struct {
		name   string
		client *http.Client
		file   string
	}{
		{"guest draft", guest, "draft"},
		{"bob draft", bob, "draft"},
		{"guest proc", guest, "proc"},
		{"bob proc", bob, "proc"},
		{"alice missing", alice, "missing"},
		{"guest missing", guest, "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, payload := getQualitiesForTest(t, env, tc.client, tc.file, nil)
			if status != http.StatusNotFound || payload.Error != testErrVideoNotFound {
				t.Fatalf("qualities %s = %d error=%q, want 404 %q", tc.file, status, payload.Error, testErrVideoNotFound)
			}
		})
	}

	// The owner can inspect their own ready unpublished preview (renditions
	// included), but a processing upload is 409 until it is ready.
	status, draft := getQualitiesForTest(t, env, alice, "draft", nil)
	if status != http.StatusOK || draft.Error != "" {
		t.Fatalf("owner qualities draft = %d error=%q", status, draft.Error)
	}
	wantDraft := []qualityOptionJSONTest{
		{Label: "Original", Src: "/static/videos/draft.mp4", Height: 0, Size: int64(len(draftOriginal)), Selected: false},
		{Label: "1080P", Src: "/static/videos/renditions/draft_1080p.mp4", Height: 1080, Size: int64(len(draft1080)), Selected: true},
	}
	if !reflect.DeepEqual(draft.Qualities, wantDraft) || draft.SelectedSrc != wantDraft[1].Src || draft.SelectedLabel != "1080P" {
		t.Fatalf("draft qualities = %+v selection=%q/%q", draft.Qualities, draft.SelectedSrc, draft.SelectedLabel)
	}
	status, proc := getQualitiesForTest(t, env, alice, "proc", nil)
	if status != http.StatusConflict || proc.Error != testErrQualityUnavailable || len(proc.Qualities) != 0 {
		t.Fatalf("owner qualities proc = %d %+v, want 409 %q", status, proc, testErrQualityUnavailable)
	}
	// Localized version of the 409 message.
	status, procZh := getQualitiesForTest(t, env, alice, "proc", map[string]string{"Cookie": "lang=zh"})
	if status != http.StatusConflict || procZh.Error != "暂时无法获取清晰度信息。" {
		t.Fatalf("owner zh qualities proc = %d error=%q", status, procZh.Error)
	}

	// Only GET is registered.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		resp, _ := env.request(t, guest, method, "/api/videos/full/qualities", "", nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s /api/videos/full/qualities = %d, want 405", method, resp.StatusCode)
		}
	}
}
