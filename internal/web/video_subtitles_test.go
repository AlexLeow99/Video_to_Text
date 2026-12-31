package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"summavox/internal/store"
)

type subtitleTrackJSONTest struct {
	Lang    string `json:"lang"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
	Src     string `json:"src"`
	Size    int64  `json:"size"`
}

type subtitlesResponseJSONTest struct {
	Filename string                  `json:"filename"`
	Enabled  bool                    `json:"enabled"`
	Tracks   []subtitleTrackJSONTest `json:"tracks"`
	Error    string                  `json:"error"`
}

func getSubtitlesForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, headers map[string]string) (int, subtitlesResponseJSONTest) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodGet, "/api/videos/"+filename+"/subtitles", "", headers)
	var out subtitlesResponseJSONTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("decode subtitles response %q: %v", raw, err)
		}
	}
	return resp.StatusCode, out
}

func TestVideoSubtitlesAPIListsOnlyExistingTracks(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFeatureUpload(t, "subs-all", "Subs All", "creator", videoFeatures{Subtitles: true})
	seedFeatureUpload(t, "subs-off", "Subs Off", "creator", videoFeatures{})
	seedFeatureUpload(t, "subs-none", "Subs None", "creator", videoFeatures{Subtitles: true})
	seedFeatureUpload(t, "subs-trans", "Subs Translation Only", "creator", videoFeatures{Subtitles: true})
	seedFavoriteUpload(t, "subs-draft", "Alice Draft", "alice", true, false)
	seedFavoriteUpload(t, "subs-proc", "Alice Processing", "alice", false, true)
	store.UpdateFeatureFlags("subs-draft", true, false, false, false)

	const (
		defaultVTT = "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nDefault line\n"
		englishVTT = "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nEnglish line\n"
		chineseVTT = "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n中文字幕\n"
	)
	writeSubtitle("subs-all", defaultVTT)
	writeSubtitle("subs-all_English", englishVTT)
	writeSubtitle("subs-all_Chinese", chineseVTT)
	writeSubtitle("subs-off", defaultVTT)
	writeSubtitle("subs-off_English", englishVTT)
	writeSubtitle("subs-none", "")
	writeSubtitle("subs-trans_English", englishVTT)
	writeSubtitle("subs-draft", defaultVTT)
	writeSubtitle("subs-proc", defaultVTT)

	guest := env.newClient(t)
	alice := env.newClient(t)
	env.register(t, alice, "alice")

	// Default labels are localized, while translated tracks keep their language
	// names exactly like the normal player's subtitle menu.
	status, all := getSubtitlesForTest(t, env, guest, "subs-all", nil)
	if status != http.StatusOK || all.Error != "" {
		t.Fatalf("guest subtitles subs-all = %d error=%q", status, all.Error)
	}
	if all.Filename != "subs-all" || !all.Enabled {
		t.Fatalf("subs-all response = %+v, want enabled filename", all)
	}
	want := []subtitleTrackJSONTest{
		{Lang: "def", Label: "Default", Default: true, Src: "/static/subtitles/subs-all.vtt", Size: int64(len(defaultVTT))},
		{Lang: "English", Label: "English", Default: false, Src: "/static/subtitles/subs-all_English.vtt", Size: int64(len(englishVTT))},
		{Lang: "Chinese", Label: "Chinese", Default: false, Src: "/static/subtitles/subs-all_Chinese.vtt", Size: int64(len(chineseVTT))},
	}
	if len(all.Tracks) != len(want) {
		t.Fatalf("subs-all tracks = %+v, want %+v", all.Tracks, want)
	}
	for i := range want {
		if all.Tracks[i] != want[i] {
			t.Fatalf("subs-all track %d = %+v, want %+v", i, all.Tracks[i], want[i])
		}
	}

	status, allZh := getSubtitlesForTest(t, env, guest, "subs-all", map[string]string{"Cookie": "lang=zh"})
	if status != http.StatusOK || len(allZh.Tracks) != 3 {
		t.Fatalf("zh subtitles subs-all = %d tracks=%+v", status, allZh.Tracks)
	}
	if allZh.Tracks[0].Label != "默认" || !allZh.Tracks[0].Default {
		t.Fatalf("zh default track = %+v, want 默认", allZh.Tracks[0])
	}
	if allZh.Tracks[1].Label != "English" || allZh.Tracks[2].Label != "Chinese" {
		t.Fatalf("zh translated labels = %+v, want language names", allZh.Tracks)
	}

	// Subtitles disabled: enabled=false and no track is exposed even when
	// subtitle files are still present on disk.
	status, off := getSubtitlesForTest(t, env, guest, "subs-off", nil)
	if status != http.StatusOK || off.Enabled || len(off.Tracks) != 0 || off.Error != "" {
		t.Fatalf("subs-off response = %d %+v, want enabled=false with no tracks", status, off)
	}

	// Enabled but no usable subtitle files: empty list, never a fake track.
	status, none := getSubtitlesForTest(t, env, guest, "subs-none", nil)
	if status != http.StatusOK || !none.Enabled || len(none.Tracks) != 0 {
		t.Fatalf("subs-none response = %d %+v, want enabled with no tracks", status, none)
	}

	// A translated variant without a default file is still cacheable and is
	// reported without a default flag.
	status, trans := getSubtitlesForTest(t, env, guest, "subs-trans", nil)
	if status != http.StatusOK || !trans.Enabled || len(trans.Tracks) != 1 {
		t.Fatalf("subs-trans response = %d %+v, want one translated track", status, trans)
	}
	if trans.Tracks[0].Lang != "English" || trans.Tracks[0].Default || trans.Tracks[0].Label != "English" {
		t.Fatalf("subs-trans track = %+v", trans.Tracks[0])
	}

	// Visibility follows the other read-only APIs: hidden videos are 404 for
	// guests, and videos that are not ready yet are 409.
	status, draft := getSubtitlesForTest(t, env, guest, "subs-draft", nil)
	if status != http.StatusNotFound {
		t.Fatalf("draft subtitles status = %d, want 404 (%+v)", status, draft)
	}
	// The owner may inspect their own ready unpublished video, but a
	// processing upload is 409 until it is ready.
	status, draftOwner := getSubtitlesForTest(t, env, alice, "subs-draft", nil)
	if status != http.StatusOK || !draftOwner.Enabled || len(draftOwner.Tracks) != 1 || draftOwner.Tracks[0].Lang != "def" {
		t.Fatalf("owner draft subtitles = %d %+v, want one default track", status, draftOwner)
	}
	status, proc := getSubtitlesForTest(t, env, alice, "subs-proc", nil)
	if status != http.StatusConflict || proc.Error != "Subtitles are not available yet." {
		t.Fatalf("processing subtitles = %d error=%q, want 409", status, proc.Error)
	}
	status, missing := getSubtitlesForTest(t, env, guest, "no-such-video", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing subtitles status = %d, want 404 (%+v)", status, missing)
	}
	// Only GET is registered, matching the quality listing endpoint.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		resp, _ := env.request(t, guest, method, "/api/videos/subs-all/subtitles", "", nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s /api/videos/subs-all/subtitles = %d, want 405", method, resp.StatusCode)
		}
	}
}
