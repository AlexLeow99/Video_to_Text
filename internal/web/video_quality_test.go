package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"summavox/internal/config"
)

func seedVideoFile(t *testing.T, filename string, variants ...string) {
	t.Helper()
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(config.VideosDir, name), []byte("fake mp4 for template test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filename + ".mp4")
	variantDir := filepath.Join(config.VideosDir, "renditions")
	if err := os.MkdirAll(variantDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, variant := range variants {
		if err := os.WriteFile(filepath.Join(variantDir, filename+"_"+variant+"p.mp4"), []byte("fake mp4 variant"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlayerQualitySelectionAndCacheTargets(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "quality-video", "Quality Video", "owner", true, true)
	seedVideoFile(t, "quality-video", "720", "1080")
	seedFavoriteUpload(t, "plain-video", "Plain Video", "owner", true, true)
	seedVideoFile(t, "plain-video")
	seedFavoriteUpload(t, "low-video", "Low Only", "owner", true, true)
	seedVideoFile(t, "low-video", "720")
	guest := env.newClient(t)

	// A 1080P rendition is preferred initially; the original and every generated
	// rendition remain selectable, and the cache button follows the initial source.
	resp, page := env.request(t, guest, http.MethodGet, "/player/quality-video", "", map[string]string{"Cookie": "lang=zh"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("player status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`id="videoQualityWrap"`,
		`<source src="/static/videos/renditions/quality-video_1080p.mp4" type="video/mp4">`,
		`<span id="videoQualityLabel">1080P</span>`,
		`data-quality="1080"`,
		`data-quality-label="1080P"`,
		`aria-selected="true">1080P</button>`,
		`data-quality="720"`,
		`data-src="/static/videos/renditions/quality-video_720p.mp4"`,
		`data-quality="0"`,
		`>原画</button>`,
		`data-cache-src="/static/videos/renditions/quality-video_1080p.mp4"`,
		`data-cache-quality="1080P"`,
		`data-max-images="9"`,
		`data-max-bytes="5242880"`,
		`id="lightboxOriginalBtn"`,
		`查看原图`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("quality player is missing %q", want)
		}
	}
	if strings.Contains(page, `<source src="/static/videos/quality-video.mp4"`) {
		t.Error("default source should be the 1080P rendition, not the original")
	}

	// A video without generated renditions gets no selector and keeps the original.
	_, plain := env.request(t, guest, http.MethodGet, "/player/plain-video", "", map[string]string{"Cookie": "lang=zh"})
	if strings.Contains(plain, `id="videoQualityWrap"`) {
		t.Error("single-quality video should not render a quality selector")
	}
	if !strings.Contains(plain, `<source src="/static/videos/plain-video.mp4" type="video/mp4">`) {
		t.Error("plain video should use its original source")
	}
	if strings.Contains(plain, `data-cache-quality`) {
		t.Error("single-quality cache button should not carry a quality attribute")
	}

	// With only a lower rendition present, the original is the default and the
	// Original label follows the requested UI language.
	_, low := env.request(t, guest, http.MethodGet, "/player/low-video", "", map[string]string{"Cookie": "lang=zh"})
	if !strings.Contains(low, `<source src="/static/videos/low-video.mp4" type="video/mp4">`) {
		t.Error("720P-only video should start on the original")
	}
	if !strings.Contains(low, `<span id="videoQualityLabel">原画</span>`) {
		t.Error("original label should be 原画 in Chinese")
	}
	if !strings.Contains(low, `data-quality="720"`) {
		t.Error("720P rendition should be offered")
	}
	_, englishLow := env.request(t, guest, http.MethodGet, "/player/low-video", "", map[string]string{"Cookie": "lang=en"})
	if !strings.Contains(englishLow, `<span id="videoQualityLabel">Original</span>`) {
		t.Error("original label should be Original in English")
	}
	if !strings.Contains(englishLow, `data-tooltip="Video quality"`) {
		t.Error("English quality tooltip missing")
	}
}

func TestRemoveUploadFilesDeletesOnlyOwnRenditions(t *testing.T) {
	newFavoritesTestEnv(t)
	seedVideoFile(t, "clip", "1080", "720")
	seedVideoFile(t, "other", "1080")
	// Another upload whose original filename looks like a rendition must survive.
	unrelated := filepath.Join(config.VideosDir, "clip_1080p.mp4")
	if err := os.WriteFile(unrelated, []byte("other original"), 0o644); err != nil {
		t.Fatal(err)
	}
	removeUploadFiles("clip")
	for _, gone := range []string{
		filepath.Join(config.VideosDir, "clip.mp4"),
		filepath.Join(config.VideosDir, "renditions", "clip_1080p.mp4"),
		filepath.Join(config.VideosDir, "renditions", "clip_720p.mp4"),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s should have been removed", gone)
		}
	}
	for _, kept := range []string{
		unrelated,
		filepath.Join(config.VideosDir, "other.mp4"),
		filepath.Join(config.VideosDir, "renditions", "other_1080p.mp4"),
	} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s should have been kept: %v", kept, err)
		}
	}
}
