package web

import (
	"bytes"
	"errors"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"summavox/internal/i18n"
	"summavox/internal/store"
)

const featureVTT = "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nHello from the transcript\n\n00:00:02.000 --> 00:00:04.000\nSecond cue\n"

// seedFeatureUpload inserts a ready, public upload with the given feature
// flags. Unlike raw SQL, InsertUpload writes zero-value flags explicitly, so
// tests that want the legacy all-on default must pass it in.
func seedFeatureUpload(t *testing.T, filename, title, owner string, features videoFeatures) {
	t.Helper()
	u := &store.Upload{
		Filename: filename, Title: title, Username: owner, Date: store.Now(),
		Model: "small", Language: "English", SummaryLang: "English",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
		FeatureSubtitles: features.Subtitles, FeatureAISummary: features.AISummary,
		FeatureAITags: features.AITags, FeatureAIAsk: features.AIAsk,
	}
	if err := store.InsertUpload(u); err != nil {
		t.Fatalf("insert %s: %v", filename, err)
	}
}

func mustUpload(t *testing.T, filename string) *store.Upload {
	t.Helper()
	record, err := store.UploadByFilename(filename)
	if err != nil || record == nil {
		t.Fatalf("load upload %s: err=%v record=%v", filename, err, record)
	}
	return record
}

// formFlag mirrors the frontend: a hidden "0" for unchecked and "0"+"1" for
// checked checkboxes, so any truthy posted value must win.
func formFlag(enabled bool) []string {
	if enabled {
		return []string{"0", "1"}
	}
	return []string{"0"}
}

func featureForm(features videoFeatures, extra url.Values) url.Values {
	values := url.Values{}
	for key, list := range extra {
		values[key] = append([]string(nil), list...)
	}
	values["featureSubtitles"] = formFlag(features.Subtitles)
	values["featureAISummary"] = formFlag(features.AISummary)
	values["featureAITags"] = formFlag(features.AITags)
	values["featureAIAsk"] = formFlag(features.AIAsk)
	return values
}

// editForm mirrors the current video info editor: it posts only the subtitles
// switch. The three AI flags are deliberately not part of the form and must be
// preserved by the save path (dormant while subtitles is off).
func editForm(subtitles bool, extra url.Values) url.Values {
	values := url.Values{}
	for key, list := range extra {
		values[key] = append([]string(nil), list...)
	}
	values["featureSubtitles"] = formFlag(subtitles)
	return values
}

func formHeaders() map[string]string {
	return map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
}

func newFormRequest(values url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/videoInfo", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func stubGenerateSubtitles(t *testing.T, fn func(filename, model, language string, progress func(int)) (string, error)) {
	t.Helper()
	old := generateSubtitles
	generateSubtitles = fn
	t.Cleanup(func() { generateSubtitles = old })
}

func stubSummarize(t *testing.T, fn func(vttText, title, lang string) (string, error)) {
	t.Helper()
	old := summarizeVideo
	summarizeVideo = fn
	t.Cleanup(func() { summarizeVideo = old })
}

func stubGenerateVideoTags(t *testing.T, fn func(vttText, title, lang string) ([]string, error)) {
	t.Helper()
	old := generateVideoTags
	generateVideoTags = fn
	t.Cleanup(func() { generateVideoTags = old })
}

func stubAskVideo(t *testing.T, fn func(vttText, question string) (string, error)) {
	t.Helper()
	old := askVideo
	askVideo = fn
	t.Cleanup(func() { askVideo = old })
}

type askCall struct{ vttText, question string }

// askAbout POSTs a question to the AI Q&A API and decodes its JSON response.
func askAbout(t *testing.T, env *favoritesTestEnv, client *http.Client, filename, payload string) (int, map[string]any) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodPost, "/api/ask/"+filename, payload,
		map[string]string{"Content-Type": "application/json"})
	return resp.StatusCode, decodeJSONBody(t, body)
}

func stubLookupYouTube(t *testing.T, fn func(url string) (string, string, error)) {
	t.Helper()
	old := lookupYouTube
	lookupYouTube = fn
	t.Cleanup(func() { lookupYouTube = old })
}

func stubStartPipeline(t *testing.T) chan pipelineParams {
	t.Helper()
	captured := make(chan pipelineParams, 16)
	old := startPipeline
	startPipeline = func(p pipelineParams) { captured <- p }
	t.Cleanup(func() { startPipeline = old })
	return captured
}

type genSubtitleCall struct {
	filename, model, language string
	progressNil               bool
}

type aiTextCall struct {
	vttText, title, lang string
}

var flashMessageRe = regexp.MustCompile(`(?s)<div class="toast(?: error)?">(.*?)</div>`)

// flashMessages returns the flash messages actually rendered into the page.
// Every page also embeds the full i18n dictionary as JSON, so a plain
// strings.Contains(body, message) would pass even when no flash was shown.
func flashMessages(body string) []string {
	matches := flashMessageRe.FindAllStringSubmatch(body, -1)
	messages := make([]string, 0, len(matches))
	for _, match := range matches {
		messages = append(messages, html.UnescapeString(strings.TrimSpace(match[1])))
	}
	return messages
}

func hasFlash(body, message string) bool {
	for _, got := range flashMessages(body) {
		if got == message {
			return true
		}
	}
	return false
}

func multipartUploadBody(t *testing.T, fields map[string][]string, fileField, fileName, fileContent string) (string, string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for key, values := range fields {
		for _, value := range values {
			if err := writer.WriteField(key, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	part, err := writer.CreateFormFile(fileField, fileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(fileContent)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.String(), writer.FormDataContentType()
}

func TestPostFlagAcceptsTruthyValues(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []string
		want   bool
	}{
		{"hidden zero then checked", []string{"0", "1"}, true},
		{"on", []string{"on"}, true},
		{"true", []string{"true"}, true},
		{"yes", []string{"yes"}, true},
		{"case and spaces", []string{" YES "}, true},
		{"hidden zero only", []string{"0"}, false},
		{"off", []string{"off"}, false},
		{"absent", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/upload", nil)
			r.PostForm = url.Values{"autoProcess": tc.values}
			if got := postFlag(r, "autoProcess"); got != tc.want {
				t.Fatalf("postFlag(%v) = %v, want %v", tc.values, got, tc.want)
			}
		})
	}
}

func TestReadVideoFeaturesNormalizationAndPresence(t *testing.T) {
	cases := []struct {
		name        string
		form        url.Values
		want        videoFeatures
		wantPresent bool
	}{
		{
			name: "hidden zero only means all off",
			form: url.Values{
				"featureSubtitles": {"0"}, "featureAISummary": {"0"},
				"featureAITags": {"0"}, "featureAIAsk": {"0"},
			},
			want:        videoFeatures{},
			wantPresent: true,
		},
		{
			name: "checked checkbox wins over hidden zero",
			form: url.Values{
				"featureSubtitles": {"0", "1"}, "featureAISummary": {"0"},
				"featureAITags": {"0"}, "featureAIAsk": {"0"},
			},
			want:        videoFeatures{Subtitles: true},
			wantPresent: true,
		},
		{
			name: "any AI flag implies subtitles",
			form: url.Values{
				"featureSubtitles": {"0"}, "featureAISummary": {"0", "1"},
				"featureAITags": {"0", "on"}, "featureAIAsk": {"0", "yes"},
			},
			want:        videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true},
			wantPresent: true,
		},
		{
			name: "truthy spellings for every flag",
			form: url.Values{
				"featureSubtitles": {"true"}, "featureAISummary": {"1"},
				"featureAITags": {"1"}, "featureAIAsk": {"1"},
			},
			want:        videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true},
			wantPresent: true,
		},
		{
			name:        "no feature keys means absent",
			form:        url.Values{"title": {"A title"}},
			want:        videoFeatures{},
			wantPresent: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, present := readVideoFeatures(newFormRequest(tc.form))
			if got != tc.want || present != tc.wantPresent {
				t.Fatalf("readVideoFeatures = (%+v, %v), want (%+v, %v)", got, present, tc.want, tc.wantPresent)
			}
		})
	}
}

func TestEditVideoFeaturesOverlay(t *testing.T) {
	allOn := videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true}
	cases := []struct {
		name string
		prev videoFeatures
		form url.Values
		want videoFeatures
	}{
		{
			name: "only subtitles posted off keeps AI flags dormant",
			prev: allOn,
			form: url.Values{"featureSubtitles": {"0"}},
			want: videoFeatures{AISummary: true, AITags: true, AIAsk: true},
		},
		{
			name: "only subtitles posted on keeps AI flags",
			prev: videoFeatures{AISummary: true, AIAsk: true},
			form: url.Values{"featureSubtitles": {"0", "1"}},
			want: videoFeatures{Subtitles: true, AISummary: true, AIAsk: true},
		},
		{
			name: "no feature fields preserves every stored flag",
			prev: allOn,
			form: url.Values{"title": {"A title"}},
			want: allOn,
		},
		{
			name: "legacy full form applies AI fields without normalizing subtitles",
			prev: videoFeatures{},
			form: url.Values{
				"featureSubtitles": {"0"}, "featureAISummary": {"0", "1"},
				"featureAITags": {"0"}, "featureAIAsk": {"0", "1"},
			},
			want: videoFeatures{AISummary: true, AIAsk: true},
		},
		{
			name: "legacy AI fields without subtitles field preserve stored subtitles",
			prev: videoFeatures{Subtitles: true, AISummary: true},
			form: url.Values{"featureAISummary": {"0"}, "featureAIAsk": {"1"}},
			want: videoFeatures{Subtitles: true, AIAsk: true},
		},
		{
			name: "legacy hidden zero clears only its own AI flag",
			prev: allOn,
			form: url.Values{"featureSubtitles": {"0", "1"}, "featureAISummary": {"0"}},
			want: videoFeatures{Subtitles: true, AITags: true, AIAsk: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := applyEditVideoFeatures(newFormRequest(tc.form), tc.prev)
			if got != tc.want {
				t.Fatalf("applyEditVideoFeatures = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestSaveVideoInfoFormDormantAIFlags(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFeatureUpload(t, "dormant-video", "Original Title", "owner",
		videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true})
	writeSubtitle("dormant-video", featureVTT)
	store.UpdateTags("dormant-video", []string{"keep-tag"})
	store.UpdateSummaryWithSource("dormant-video", "Original description", "English", true)

	// The current edit form only posts featureSubtitles. Turning subtitles off
	// keeps the AI flags as dormant preferences, ignores pending subtitle text
	// edits and keeps the existing description/tags.
	form := editForm(false, url.Values{
		"title":           {"Updated Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nnew subtitle\n"},
		"tags":            {"keep-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	saved := saveVideoInfoForm(newFormRequest(form), "dormant-video")
	record := mustUpload(t, "dormant-video")
	if got, want := featuresOf(record), (videoFeatures{AISummary: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("dormant flags = %+v, want %+v (AI preserved, subtitles off)", got, want)
	}
	if record.Title != "Updated Title" {
		t.Fatalf("title = %q, want Updated Title", record.Title)
	}
	if got := readSubtitle("dormant-video"); got != featureVTT {
		t.Fatalf("subtitle changed while subtitles were off: %q", got)
	}
	if saved.subtitle != featureVTT || !saved.hasTranscript {
		t.Fatalf("saved subtitle state = (%q, %v), want stored VTT with transcript", saved.subtitle, saved.hasTranscript)
	}
	if record.Summarize != "Original description" || record.SummaryLang != "English" || !record.SummaryCustom {
		t.Fatalf("description changed while subtitles were off: %+v", record)
	}
	if got := record.Tags; len(got) != 1 || got[0] != "keep-tag" {
		t.Fatalf("tags = %v, want [keep-tag]", got)
	}
	if saved.record == nil || !saved.record.FeatureAISummary || saved.record.FeatureSubtitles {
		t.Fatalf("saved record = %+v, want dormant AI flags and subtitles off", saved.record)
	}

	// Player + Ask API: description and tags follow their own AI flags and stay
	// visible while subtitles is off; subtitle controls and AI Q&A remain gated
	// by the subtitles switch.
	guest := env.newClient(t)
	askCalls := make(chan askCall, 4)
	stubAskVideo(t, func(vttText, question string) (string, error) {
		askCalls <- askCall{vttText, question}
		return "Stub answer", nil
	})
	resp, body := env.request(t, guest, http.MethodGet, "/player/dormant-video", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dormant player status = %d, want 200", resp.StatusCode)
	}
	for _, shown := range []string{"Original description", "keep-tag", `id="tagsPanel"`} {
		if !strings.Contains(body, shown) {
			t.Fatalf("player did not show %q while subtitles were off", shown)
		}
	}
	for _, hidden := range []string{`id="askPanel"`, `id="videoSubtitleBtn"`, `id="videoSubtitleMenu"`} {
		if strings.Contains(body, hidden) {
			t.Fatalf("player showed %q while subtitles were off", hidden)
		}
	}
	status, payload := askAbout(t, env, guest, "dormant-video", `{"question":"What is this about?"}`)
	if status != http.StatusForbidden || payload["error"] != i18n.T("en", "flash.ai_ask_disabled") {
		t.Fatalf("dormant ask = %d %v, want 403 %q", status, payload, i18n.T("en", "flash.ai_ask_disabled"))
	}
	if len(askCalls) != 0 {
		t.Fatalf("dormant ask called AI %d time(s)", len(askCalls))
	}

	// Turning subtitles back on restores the features and visibility: the AI
	// flags were never cleared and the content was never lost.
	form = editForm(true, url.Values{
		"title":           {"Updated Title"},
		"subtitle":        {featureVTT},
		"tags":            {"keep-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	saved = saveVideoInfoForm(newFormRequest(form), "dormant-video")
	record = mustUpload(t, "dormant-video")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("restored flags = %+v, want %+v", got, want)
	}
	if saved.record == nil || !saved.record.FeatureSubtitles {
		t.Fatalf("saved record did not reload the restored flags: %+v", saved.record)
	}
	if record.Summarize != "Original description" || len(record.Tags) != 1 || record.Tags[0] != "keep-tag" {
		t.Fatalf("content was not preserved across subtitles toggle: %+v", record)
	}
	_, body = env.request(t, guest, http.MethodGet, "/player/dormant-video", "", nil)
	for _, shown := range []string{"Original description", "keep-tag", `id="tagsPanel"`, `id="askPanel"`} {
		if !strings.Contains(body, shown) {
			t.Fatalf("player did not restore %q after subtitles were re-enabled", shown)
		}
	}
	status, payload = askAbout(t, env, guest, "dormant-video", `{"question":"What is this about?"}`)
	if status != http.StatusOK || payload["answer"] != "Stub answer" {
		t.Fatalf("restored ask = %d %v, want 200 Stub answer", status, payload)
	}
	if len(askCalls) != 1 {
		t.Fatalf("restored ask AI calls = %d, want 1", len(askCalls))
	}
}

func TestSaveVideoInfoFormAutoEnablesContentFlags(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFeatureUpload(t, "subs-only-edit", "Subs Only", "owner", videoFeatures{Subtitles: true})
	writeSubtitle("subs-only-edit", featureVTT)
	store.UpdateSummaryWithSource("subs-only-edit", "Original description", "English", true)
	store.UpdateTags("subs-only-edit", []string{"original-tag"})

	// A minimal EDIT POST that carries only title + featureSubtitles leaves the
	// AI flags off and keeps the stored subtitle/description/tags untouched.
	saveVideoInfoForm(newFormRequest(editForm(true, url.Values{"title": {"Subs Only"}})), "subs-only-edit")
	record := mustUpload(t, "subs-only-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true}); got != want {
		t.Fatalf("minimal edit flags = %+v, want %+v", got, want)
	}
	if record.Summarize != "Original description" || !record.SummaryCustom ||
		len(record.Tags) != 1 || record.Tags[0] != "original-tag" || readSubtitle("subs-only-edit") != featureVTT {
		t.Fatalf("minimal edit changed content: %+v", record)
	}

	// Saving the editor unchanged (CRLF textarea line endings included) must
	// not enable either AI flag.
	form := editForm(true, url.Values{
		"title":           {"Subs Only"},
		"subtitle":        {featureVTT},
		"tags":            {"original-tag"},
		"summarize":       {"Original description\r\n"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "subs-only-edit")
	record = mustUpload(t, "subs-only-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true}); got != want {
		t.Fatalf("unchanged save flags = %+v, want %+v", got, want)
	}
	if record.Summarize != "Original description" || !record.SummaryCustom ||
		len(record.Tags) != 1 || record.Tags[0] != "original-tag" {
		t.Fatalf("unchanged save changed content: %+v", record)
	}

	// Editing the description while its AI flag is off stores the description
	// and auto-enables AI summary, without touching the tags flag.
	form = editForm(true, url.Values{
		"title":           {"Subs Only"},
		"subtitle":        {featureVTT},
		"tags":            {"original-tag"},
		"summarize":       {"Fresh description"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "subs-only-edit")
	record = mustUpload(t, "subs-only-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true}); got != want {
		t.Fatalf("description edit flags = %+v, want %+v", got, want)
	}
	if record.Summarize != "Fresh description" || !record.SummaryCustom {
		t.Fatalf("description = %q (custom=%v), want Fresh description custom", record.Summarize, record.SummaryCustom)
	}
	if len(record.Tags) != 1 || record.Tags[0] != "original-tag" {
		t.Fatalf("tags changed with the description edit: %v", record.Tags)
	}

	// Editing tags while their AI flag is off stores them and auto-enables AI
	// tags, preserving the already-enabled AI summary flag.
	form = editForm(true, url.Values{
		"title":           {"Subs Only"},
		"subtitle":        {featureVTT},
		"tags":            {"fresh-tag", "Second Tag"},
		"summarize":       {"Fresh description"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "subs-only-edit")
	record = mustUpload(t, "subs-only-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true}); got != want {
		t.Fatalf("tag edit flags = %+v, want %+v", got, want)
	}
	if got := record.Tags; len(got) != 2 || got[0] != "fresh-tag" || got[1] != "Second Tag" {
		t.Fatalf("tags = %v, want [fresh-tag Second Tag]", got)
	}

	// Clearing the tags keeps the stored AI tags flag (there is simply nothing
	// to show) and does not disturb the description.
	form = editForm(true, url.Values{
		"title":           {"Subs Only"},
		"subtitle":        {featureVTT},
		"tags":            {""},
		"summarize":       {"Fresh description"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "subs-only-edit")
	record = mustUpload(t, "subs-only-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true}); got != want {
		t.Fatalf("cleared tags flags = %+v, want %+v", got, want)
	}
	if len(record.Tags) != 0 {
		t.Fatalf("cleared tags = %v, want none", record.Tags)
	}

	// Clearing the description keeps its flag too, and stores the empty text.
	form = editForm(true, url.Values{
		"title":           {"Subs Only"},
		"subtitle":        {featureVTT},
		"tags":            {""},
		"summarize":       {""},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "subs-only-edit")
	record = mustUpload(t, "subs-only-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true}); got != want {
		t.Fatalf("cleared description flags = %+v, want %+v", got, want)
	}
	if record.Summarize != "" || record.SummaryCustom {
		t.Fatalf("cleared description = %q (custom=%v), want empty non-custom", record.Summarize, record.SummaryCustom)
	}

	// Content edits save even when both AI flags are off AND subtitles is off;
	// the changed content auto-enables the matching flags, so description and
	// tags appear on the player immediately while subtitles itself stays off.
	seedFeatureUpload(t, "dormant-edit", "Dormant", "owner", videoFeatures{})
	writeSubtitle("dormant-edit", featureVTT)
	form = editForm(false, url.Values{
		"title":           {"Dormant"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nignored while off\n"},
		"tags":            {"owner-tag"},
		"summarize":       {"Owner notes"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "dormant-edit")
	record = mustUpload(t, "dormant-edit")
	if got, want := featuresOf(record), (videoFeatures{AISummary: true, AITags: true}); got != want {
		t.Fatalf("dormant content edit flags = %+v, want %+v", got, want)
	}
	if record.Summarize != "Owner notes" || !record.SummaryCustom || len(record.Tags) != 1 || record.Tags[0] != "owner-tag" {
		t.Fatalf("content was not saved with AI flags off and subtitles off: %+v", record)
	}
	if got := readSubtitle("dormant-edit"); got != featureVTT {
		t.Fatalf("subtitle changed while subtitles were off: %q", got)
	}
	guest := env.newClient(t)
	_, body := env.request(t, guest, http.MethodGet, "/player/dormant-edit", "", nil)
	for _, shown := range []string{"Owner notes", "owner-tag", `id="tagsPanel"`} {
		if !strings.Contains(body, shown) {
			t.Fatalf("player did not show %q saved while subtitles are off", shown)
		}
	}
	for _, hidden := range []string{`id="videoSubtitleBtn"`, `id="askPanel"`} {
		if strings.Contains(body, hidden) {
			t.Fatalf("player showed %q while subtitles are off", hidden)
		}
	}

	// Enabling subtitles later surfaces the stored content without re-saving it.
	form = editForm(true, url.Values{
		"title":           {"Dormant"},
		"subtitle":        {featureVTT},
		"tags":            {"owner-tag"},
		"summarize":       {"Owner notes"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "dormant-edit")
	record = mustUpload(t, "dormant-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true}); got != want {
		t.Fatalf("surfaced flags = %+v, want %+v", got, want)
	}
	_, body = env.request(t, guest, http.MethodGet, "/player/dormant-edit", "", nil)
	for _, shown := range []string{"Owner notes", "owner-tag", `id="tagsPanel"`} {
		if !strings.Contains(body, shown) {
			t.Fatalf("player did not show %q after subtitles were enabled", shown)
		}
	}
}

func TestSaveVideoInfoFormLegacyFeatureFields(t *testing.T) {
	newFavoritesTestEnv(t)
	seedFeatureUpload(t, "legacy-edit", "Original Title", "owner", videoFeatures{Subtitles: true})
	writeSubtitle("legacy-edit", featureVTT)
	store.UpdateTags("legacy-edit", []string{"keep-tag"})
	store.UpdateSummaryWithSource("legacy-edit", "Original description", "English", true)

	// Legacy forms still post all four switches. Present fields are applied on
	// top of the stored flags, while unchanged content leaves flags alone.
	form := featureForm(videoFeatures{Subtitles: true, AITags: true, AIAsk: true}, url.Values{
		"title":           {"Legacy Title"},
		"subtitle":        {featureVTT},
		"tags":            {"keep-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "legacy-edit")
	record := mustUpload(t, "legacy-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("legacy form flags = %+v, want %+v", got, want)
	}
	if record.Title != "Legacy Title" {
		t.Fatalf("title = %q, want Legacy Title", record.Title)
	}

	// A legacy form that checks an AI switch while leaving subtitles unchecked
	// no longer forces subtitles on: the AI flag is stored as a dormant
	// preference and subtitle text edits are ignored until subtitles is on.
	form = featureForm(videoFeatures{AISummary: true, AIAsk: true}, url.Values{
		"title":           {"Legacy Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nlegacy cue\n"},
		"tags":            {"keep-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "legacy-edit")
	record = mustUpload(t, "legacy-edit")
	if got, want := featuresOf(record), (videoFeatures{AISummary: true, AIAsk: true}); got != want {
		t.Fatalf("legacy dormant flags = %+v, want %+v", got, want)
	}
	if got := readSubtitle("legacy-edit"); got != featureVTT {
		t.Fatalf("subtitle changed while legacy form posted subtitles off: %q", got)
	}

	// Re-enable subtitles with a legacy form; the pending subtitle edit saves.
	form = featureForm(videoFeatures{Subtitles: true, AISummary: true, AIAsk: true}, url.Values{
		"title":           {"Legacy Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nlegacy cue\n"},
		"tags":            {"keep-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	saveVideoInfoForm(newFormRequest(form), "legacy-edit")
	record = mustUpload(t, "legacy-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AIAsk: true}); got != want {
		t.Fatalf("legacy re-enabled flags = %+v, want %+v", got, want)
	}
	if got := readSubtitle("legacy-edit"); !strings.Contains(got, "legacy cue") {
		t.Fatalf("legacy subtitle edit was not saved after subtitles was enabled: %q", got)
	}

	// A direct POST without any feature fields preserves the stored flags.
	// Changed tags/description still save and auto-enable their flags, so keep
	// content unchanged here and change only the title.
	form = url.Values{
		"title":           {"Direct Title"},
		"subtitle":        {featureVTT},
		"tags":            {"keep-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	}
	saveVideoInfoForm(newFormRequest(form), "legacy-edit")
	record = mustUpload(t, "legacy-edit")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AIAsk: true}); got != want {
		t.Fatalf("absent feature keys must preserve flags, got %+v, want %+v", got, want)
	}
	if record.Title != "Direct Title" {
		t.Fatalf("title = %q, want Direct Title", record.Title)
	}
}

func TestGenerateSubtitleGuards(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "no-subs", "No Subtitles", "owner", videoFeatures{})
	writeSubtitle("no-subs", featureVTT)
	if err := store.InsertUpload(&store.Upload{
		Filename: "processing-video", Title: "Processing", Username: "owner", Date: store.Now(),
		Model: "small", Language: "English", SummaryLang: "English",
		Status: "processing", Progress: 30, Stage: "converting", Published: false,
		FeatureSubtitles: true, FeatureAISummary: true, FeatureAITags: true, FeatureAIAsk: true,
	}); err != nil {
		t.Fatal(err)
	}
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return "SHOULD NOT BE USED", nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "SHOULD NOT BE USED", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"SHOULD NOT BE USED"}, nil
	})

	// videoInfo mode with subtitles disabled: render the error, write nothing.
	form := featureForm(videoFeatures{}, url.Values{"filename": {"no-subs"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(body, want) {
		t.Fatalf("disabled generate response missing %q", want)
	}
	if len(genCalls) != 0 || len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("disabled generate called dependencies: gen=%d summary=%d tags=%d",
			len(genCalls), len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("no-subs"); got != featureVTT {
		t.Fatalf("disabled generate changed the subtitle file: %q", got)
	}

	// The same guard applies when the request comes from the subtitle editor.
	form = featureForm(videoFeatures{}, url.Values{"filename": {"no-subs"}, "from": {"addSubtitle"}})
	resp, body = env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled generate (editor) status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(body, want) {
		t.Fatalf("disabled generate (editor) response missing %q", want)
	}
	if len(genCalls) != 0 || len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("disabled generate (editor) called dependencies: gen=%d summary=%d tags=%d",
			len(genCalls), len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("no-subs"); got != featureVTT {
		t.Fatalf("disabled generate (editor) changed the subtitle file: %q", got)
	}

	// A video that is still processing cannot generate subtitles yet.
	form = featureForm(videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true},
		url.Values{"filename": {"processing-video"}})
	resp, body = env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("processing generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_not_ready"); !hasFlash(body, want) {
		t.Fatalf("processing generate response missing %q", want)
	}
	if hasFlash(body, i18n.T("en", "flash.subtitle_generated")) {
		t.Fatal("processing generate must not report generated subtitles")
	}
	if len(genCalls) != 0 {
		t.Fatalf("processing generate called the generator %d time(s), want 0", len(genCalls))
	}
}

func TestGenerateSubtitleFillsEmptyAIAndClearsStaleError(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	if err := store.InsertUpload(&store.Upload{
		Filename: "gen-video", Title: "Generated Video", Username: "owner", Date: store.Now(),
		Model: "medium", Language: "Chinese", SummaryLang: "Chinese",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
		FeatureSubtitles: true, FeatureAISummary: true, FeatureAITags: true, FeatureAIAsk: false,
	}); err != nil {
		t.Fatal(err)
	}
	// A previous automatic AI pass failed: a successful manual generation must
	// clear the stale warning shown on the edit page.
	store.FinishUpload("gen-video", "Generated Video", 42, "", "previous automatic AI failed")
	if record := mustUpload(t, "gen-video"); record.Error == "" {
		t.Fatal("test setup: stale upload error was not stored")
	}

	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nFresh AI subtitles\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "Fresh AI summary", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"fresh-tag", "second-tag"}, nil
	})

	form := featureForm(videoFeatures{Subtitles: true, AISummary: true, AITags: true},
		url.Values{"filename": {"gen-video"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		i18n.T("en", "flash.subtitle_generated"),
		i18n.T("en", "flash.summary_regenerated"),
		i18n.T("en", "flash.tags_regenerated"),
	} {
		if !hasFlash(body, want) {
			t.Errorf("generate response missing %q", want)
		}
	}
	if len(genCalls) != 1 {
		t.Fatalf("generator calls = %d, want 1", len(genCalls))
	}
	if call := <-genCalls; call.filename != "gen-video" || call.model != "medium" ||
		call.language != "Chinese" || !call.progressNil {
		t.Fatalf("generator args = %+v, want gen-video/medium/Chinese with nil progress", call)
	}
	if len(summaryCalls) != 1 || len(tagCalls) != 1 {
		t.Fatalf("AI calls: summary=%d tags=%d, want 1 each", len(summaryCalls), len(tagCalls))
	}
	summaryCall := <-summaryCalls
	tagCall := <-tagCalls
	if summaryCall != (aiTextCall{generated, "Generated Video", "Chinese"}) {
		t.Fatalf("summarize args = %+v, want generated VTT / Generated Video / Chinese", summaryCall)
	}
	if tagCall != (aiTextCall{generated, "Generated Video", "Chinese"}) {
		t.Fatalf("tag args = %+v, want generated VTT / Generated Video / Chinese", tagCall)
	}
	if got := readSubtitle("gen-video"); got != generated {
		t.Fatalf("base subtitle = %q, want generated VTT", got)
	}
	record := mustUpload(t, "gen-video")
	if record.Summarize != "Fresh AI summary" || record.SummaryLang != "Chinese" {
		t.Fatalf("summary = %q / %q, want Fresh AI summary / Chinese", record.Summarize, record.SummaryLang)
	}
	if len(record.Tags) != 2 || record.Tags[0] != "fresh-tag" || record.Tags[1] != "second-tag" {
		t.Fatalf("tags = %v, want [fresh-tag second-tag]", record.Tags)
	}
	if record.Error != "" {
		t.Fatalf("stale upload error = %q, want cleared after a successful generation", record.Error)
	}
}

func TestGenerateSubtitleKeepsExistingSummaryAndTags(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "keep-video", "Keep Video", "owner",
		videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true})
	store.FinishUpload("keep-video", "Keep Video", 10, "My own intro", "stale automatic warning")
	store.UpdateSummaryWithSource("keep-video", "My own intro", "English", true)
	store.UpdateTags("keep-video", []string{"keep-me"})
	writeSubtitle("keep-video", featureVTT)

	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nRegenerated subtitles\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "SHOULD NOT OVERWRITE", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"SHOULD NOT OVERWRITE"}, nil
	})

	form := featureForm(videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true},
		url.Values{"filename": {"keep-video"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitle_generated"); !hasFlash(body, want) {
		t.Fatalf("generate response missing %q", want)
	}
	for _, unwanted := range []string{
		i18n.T("en", "flash.summary_regenerated"),
		i18n.T("en", "flash.tags_regenerated"),
	} {
		if hasFlash(body, unwanted) {
			t.Errorf("generate response unexpectedly contains %q", unwanted)
		}
	}
	if len(genCalls) != 1 {
		t.Fatalf("generator calls = %d, want 1", len(genCalls))
	}
	if len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("existing content must not trigger AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("keep-video"); got != generated {
		t.Fatalf("base subtitle = %q, want generated VTT", got)
	}
	record := mustUpload(t, "keep-video")
	if record.Summarize != "My own intro" || !record.SummaryCustom || record.SummaryLang != "English" {
		t.Fatalf("existing summary was overwritten: %+v", record)
	}
	if len(record.Tags) != 1 || record.Tags[0] != "keep-me" {
		t.Fatalf("existing tags were overwritten: %v", record.Tags)
	}
	if record.Error != "" {
		t.Fatalf("stale upload error = %q, want cleared", record.Error)
	}
}

func TestGenerateSubtitleOnlyRunsEnabledAI(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "subs-only", "Subs Only", "owner", videoFeatures{Subtitles: true})
	writeSubtitle("subs-only", featureVTT)

	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nSubtitles only\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "SHOULD NOT RUN", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"SHOULD NOT RUN"}, nil
	})

	form := featureForm(videoFeatures{Subtitles: true}, url.Values{"filename": {"subs-only"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitle_generated"); !hasFlash(body, want) {
		t.Fatalf("generate response missing %q", want)
	}
	for _, unwanted := range []string{
		i18n.T("en", "flash.summary_regenerated"),
		i18n.T("en", "flash.tags_regenerated"),
	} {
		if hasFlash(body, unwanted) {
			t.Errorf("generate response unexpectedly contains %q", unwanted)
		}
	}
	if len(genCalls) != 1 {
		t.Fatalf("generator calls = %d, want 1", len(genCalls))
	}
	if len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("disabled AI features were called: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("subs-only"); got != generated {
		t.Fatalf("base subtitle = %q, want generated VTT", got)
	}
	record := mustUpload(t, "subs-only")
	if record.Summarize != "" || len(record.Tags) != 0 {
		t.Fatalf("disabled AI features stored content: summary=%q tags=%v", record.Summarize, record.Tags)
	}
	// Generating subtitles must never enable a dormant AI preference by itself.
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true}); got != want {
		t.Fatalf("generating subtitles changed flags = %+v, want %+v", got, want)
	}
}

func TestGenerateSubtitleUsesDormantAIFlagsWhenSubtitlesEnabled(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	// Upload-time AI choices kept dormant while subtitles is off.
	seedFeatureUpload(t, "dormant-gen", "Dormant Gen", "owner",
		videoFeatures{AISummary: true, AITags: true, AIAsk: true})
	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nDormant AI generated\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "Dormant summary", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"dormant-tag"}, nil
	})

	// The new edit form posts only the subtitles switch. The dormant AI flags
	// must survive the save and then drive the automatic fill after generation.
	form := editForm(true, url.Values{
		"filename":        {"dormant-gen"},
		"title":           {"Dormant Gen"},
		"summarize":       {""},
		"summaryLanguage": {"English"},
	})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		i18n.T("en", "flash.subtitle_generated"),
		i18n.T("en", "flash.summary_regenerated"),
		i18n.T("en", "flash.tags_regenerated"),
	} {
		if !hasFlash(body, want) {
			t.Errorf("generate response missing %q", want)
		}
	}
	if len(genCalls) != 1 || len(summaryCalls) != 1 || len(tagCalls) != 1 {
		t.Fatalf("calls: gen=%d summary=%d tags=%d, want 1 each", len(genCalls), len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("dormant-gen"); got != generated {
		t.Fatalf("base subtitle = %q, want generated VTT", got)
	}
	record := mustUpload(t, "dormant-gen")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("flags after dormant generate = %+v, want %+v", got, want)
	}
	if record.Summarize != "Dormant summary" || len(record.Tags) != 1 || record.Tags[0] != "dormant-tag" {
		t.Fatalf("dormant AI content = summary %q, tags %v; want Dormant summary / [dormant-tag]", record.Summarize, record.Tags)
	}
}

func TestGenerateSubtitleAIErrorsStillSaveSubtitles(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "ai-fail", "AI Fail", "owner",
		videoFeatures{Subtitles: true, AISummary: true, AITags: true})
	writeSubtitle("ai-fail", featureVTT)

	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nGenerated before AI failed\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "", errors.New("summary unavailable")
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return nil, errors.New("tags unavailable")
	})

	form := featureForm(videoFeatures{Subtitles: true, AISummary: true, AITags: true},
		url.Values{"filename": {"ai-fail"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		i18n.T("en", "flash.subtitle_generated"),
		i18n.T("en", "flash.ai_error", "error", "summary unavailable"),
		i18n.T("en", "flash.ai_error", "error", "tags unavailable"),
	} {
		if !hasFlash(body, want) {
			t.Errorf("generate response missing %q", want)
		}
	}
	if len(genCalls) != 1 || len(summaryCalls) != 1 || len(tagCalls) != 1 {
		t.Fatalf("calls: gen=%d summary=%d tags=%d, want 1 each", len(genCalls), len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("ai-fail"); got != generated {
		t.Fatalf("subtitles must be saved even when AI fails, got %q", got)
	}
	record := mustUpload(t, "ai-fail")
	if record.Summarize != "" || len(record.Tags) != 0 {
		t.Fatalf("failed AI must not store content: summary=%q tags=%v", record.Summarize, record.Tags)
	}
}

func TestGenerateSubtitleFailureKeepsBaseVTT(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "gen-fail", "Generate Fail", "owner",
		videoFeatures{Subtitles: true, AISummary: true, AITags: true})
	writeSubtitle("gen-fail", featureVTT)

	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return "", errors.New("whisper exploded")
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "SHOULD NOT RUN", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"SHOULD NOT RUN"}, nil
	})

	form := featureForm(videoFeatures{Subtitles: true, AISummary: true, AITags: true},
		url.Values{"filename": {"gen-fail"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate failure status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitle_generate_failed", "error", "whisper exploded"); !hasFlash(body, want) {
		t.Fatalf("failure response missing %q", want)
	}
	if unwanted := i18n.T("en", "flash.subtitle_generated"); hasFlash(body, unwanted) {
		t.Errorf("failure response must not report success (%q)", unwanted)
	}
	if len(genCalls) != 1 {
		t.Fatalf("generator calls = %d, want 1", len(genCalls))
	}
	if len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("AI ran after a subtitle failure: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	if got := readSubtitle("gen-fail"); got != featureVTT {
		t.Fatalf("failed generation overwrote the base VTT: %q", got)
	}
	record := mustUpload(t, "gen-fail")
	if record.Summarize != "" || len(record.Tags) != 0 {
		t.Fatalf("failed generation stored content: summary=%q tags=%v", record.Summarize, record.Tags)
	}
}

func TestGenerateSubtitleSavesVideoInfoFormFirst(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "save-first", "Old Title", "owner", videoFeatures{})
	writeSubtitle("save-first", featureVTT)
	store.UpdateTags("save-first", []string{"existing-tag"})
	store.UpdateSummaryWithSource("save-first", "Existing description", "English", true)

	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nGenerated after saving\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "Summary from saved form", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"SHOULD NOT RUN"}, nil
	})

	// The edit form posts its pending title, subtitle and feature toggles; the
	// request must persist them before the generated subtitles replace the text.
	form := featureForm(videoFeatures{Subtitles: true, AISummary: true}, url.Values{
		"filename":        {"save-first"},
		"title":           {"Edited Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nUnsaved manual edit\n"},
		"summarize":       {""},
		"summaryLanguage": {"English"},
	})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		i18n.T("en", "flash.subtitle_generated"),
		i18n.T("en", "flash.summary_regenerated"),
	} {
		if !hasFlash(body, want) {
			t.Errorf("generate response missing %q", want)
		}
	}
	if len(genCalls) != 1 || len(summaryCalls) != 1 || len(tagCalls) != 0 {
		t.Fatalf("calls: gen=%d summary=%d tags=%d, want 1/1/0", len(genCalls), len(summaryCalls), len(tagCalls))
	}
	summaryCall := <-summaryCalls
	if summaryCall != (aiTextCall{generated, "Edited Title", "English"}) {
		t.Fatalf("summarize args = %+v, want generated VTT / Edited Title / English", summaryCall)
	}
	if got := readSubtitle("save-first"); got != generated {
		t.Fatalf("base subtitle = %q, want generated VTT", got)
	}
	record := mustUpload(t, "save-first")
	if !record.FeatureSubtitles || !record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("form feature toggles were not saved: %+v", record)
	}
	if record.Title != "Edited Title" {
		t.Fatalf("form title was not saved before generating: %q", record.Title)
	}
	if record.Summarize != "Summary from saved form" {
		t.Fatalf("summary = %q, want Summary from saved form", record.Summarize)
	}
	if got := record.Tags; len(got) != 1 || got[0] != "existing-tag" {
		t.Fatalf("tags changed while AI tags were disabled: %v", got)
	}
}

func TestGenerateSubtitleFromSubtitleEditor(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "sub-edit", "Subtitle Editor Video", "owner",
		videoFeatures{Subtitles: true, AISummary: true})
	writeSubtitle("sub-edit", featureVTT)

	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nGenerated from editor\n"
	genCalls := make(chan genSubtitleCall, 4)
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		genCalls <- genSubtitleCall{filename, model, language, progress == nil}
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "Editor auto summary", nil
	})
	tagCalls := make(chan aiTextCall, 4)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"SHOULD NOT RUN"}, nil
	})

	form := url.Values{
		"filename": {"sub-edit"},
		"from":     {"addSubtitle"},
		"subtitle": {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nUnsaved editor text\n"},
		"subLang":  {"Chinese"},
	}
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("editor generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		i18n.T("en", "flash.subtitle_generated"),
		i18n.T("en", "flash.summary_regenerated"),
	} {
		if !hasFlash(body, want) {
			t.Errorf("editor generate response missing %q", want)
		}
	}
	if !strings.Contains(body, "Generated from editor") {
		t.Error("editor generate page should contain the generated subtitles")
	}
	if strings.Contains(body, "Unsaved editor text") {
		t.Error("subtitle editor page should show the generated subtitles, not the old editor text")
	}
	if len(genCalls) != 1 || len(summaryCalls) != 1 || len(tagCalls) != 0 {
		t.Fatalf("calls: gen=%d summary=%d tags=%d, want 1/1/0", len(genCalls), len(summaryCalls), len(tagCalls))
	}
	if summaryCall := <-summaryCalls; summaryCall != (aiTextCall{generated, "Subtitle Editor Video", "English"}) {
		t.Fatalf("summarize args = %+v, want generated VTT / Subtitle Editor Video / English", summaryCall)
	}
	if got := readSubtitle("sub-edit"); got != generated {
		t.Fatalf("base subtitle = %q, want generated VTT", got)
	}
	record := mustUpload(t, "sub-edit")
	if record.Summarize != "Editor auto summary" {
		t.Fatalf("summary = %q, want Editor auto summary", record.Summarize)
	}
	if len(record.Tags) != 0 {
		t.Fatalf("tags = %v, want none (AI tags disabled)", record.Tags)
	}
}

func TestGenerateSubtitleDefaultsSummaryLanguageToEnglish(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	// A legacy row may have an empty summary language: AI generation falls back
	// to English.
	if err := store.InsertUpload(&store.Upload{
		Filename: "empty-lang", Title: "Empty Lang", Username: "owner", Date: store.Now(),
		Model: "small", Language: "English", SummaryLang: "",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
		FeatureSubtitles: true, FeatureAISummary: true,
	}); err != nil {
		t.Fatal(err)
	}
	generated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nGenerated\n"
	stubGenerateSubtitles(t, func(filename, model, language string, progress func(int)) (string, error) {
		return generated, nil
	})
	summaryCalls := make(chan aiTextCall, 4)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "English summary", nil
	})

	form := featureForm(videoFeatures{Subtitles: true, AISummary: true},
		url.Values{"filename": {"empty-lang"}})
	resp, body := env.request(t, owner, http.MethodPost, "/generateSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status = %d, want 200: %s", resp.StatusCode, body)
	}
	if len(summaryCalls) != 1 {
		t.Fatalf("summary calls = %d, want 1", len(summaryCalls))
	}
	call := <-summaryCalls
	if call.lang != "English" {
		t.Fatalf("summary language = %q, want English fallback", call.lang)
	}
	record := mustUpload(t, "empty-lang")
	if record.Summarize != "English summary" || record.SummaryLang != "English" {
		t.Fatalf("summary = %q / %q, want English summary / English", record.Summarize, record.SummaryLang)
	}
}

func TestAIButtonsDependOnSubtitlesAndEnableTheirFlag(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	// Subtitles on, AI summary/tags off, AI ask on (must be preserved).
	seedFeatureUpload(t, "no-ai", "No AI", "owner", videoFeatures{Subtitles: true, AIAsk: true})
	writeSubtitle("no-ai", featureVTT)
	// A previous automatic AI pass left a warning on the ready row.
	store.FinishUpload("no-ai", "No AI", 5, "Original description", "stale automatic warning")
	store.UpdateSummaryWithSource("no-ai", "Original description", "English", true)
	store.UpdateTags("no-ai", []string{"original-tag"})
	summaryCalls := make(chan aiTextCall, 8)
	stubSummarize(t, func(vttText, title, lang string) (string, error) {
		summaryCalls <- aiTextCall{vttText, title, lang}
		return "Fresh summary", nil
	})
	tagCalls := make(chan aiTextCall, 8)
	stubGenerateVideoTags(t, func(vttText, title, lang string) ([]string, error) {
		tagCalls <- aiTextCall{vttText, title, lang}
		return []string{"fresh-tag"}, nil
	})

	// Subtitles on, AI tags off: the tags button still works. Regenerating
	// tags enables only AI tags, preserving the stored flags (AI ask stays on,
	// AI summary stays off).
	form := editForm(true, url.Values{
		"filename":        {"no-ai"},
		"title":           {"No AI"},
		"tags":            {"original-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	resp, body := env.request(t, owner, http.MethodPost, "/regenerateTags", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.tags_regenerated"); !hasFlash(body, want) {
		t.Fatalf("regenerateTags response missing %q", want)
	}
	if len(tagCalls) != 1 || len(summaryCalls) != 0 {
		t.Fatalf("regenerateTags AI calls: summary=%d tags=%d, want 0/1", len(summaryCalls), len(tagCalls))
	}
	record := mustUpload(t, "no-ai")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("flags after regenerateTags = %+v, want %+v", got, want)
	}
	if len(record.Tags) != 1 || record.Tags[0] != "fresh-tag" {
		t.Fatalf("regenerated tags = %v, want [fresh-tag]", record.Tags)
	}
	if record.Error != "" {
		t.Fatalf("successful tag regeneration left the stale upload warning: %q", record.Error)
	}

	// Regenerating the description likewise works with the AI summary flag off,
	// enabling it on success while preserving the AI tags/ask flags.
	form = editForm(true, url.Values{
		"filename":        {"no-ai"},
		"title":           {"No AI"},
		"tags":            {"fresh-tag"},
		"summarize":       {"Original description"},
		"summaryLanguage": {"English"},
	})
	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.summary_regenerated"); !hasFlash(body, want) {
		t.Fatalf("resummarize response missing %q", want)
	}
	if len(summaryCalls) != 1 || len(tagCalls) != 1 {
		t.Fatalf("resummarize AI calls: summary=%d tags=%d, want 1/1", len(summaryCalls), len(tagCalls))
	}
	record = mustUpload(t, "no-ai")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("flags after resummarize = %+v, want %+v", got, want)
	}
	if record.Summarize != "Fresh summary" || record.SummaryCustom {
		t.Fatalf("summary = %q (custom=%v), want Fresh summary non-custom", record.Summarize, record.SummaryCustom)
	}
	if record.Error != "" {
		t.Fatalf("successful regeneration left the stale upload warning: %q", record.Error)
	}

	// A legacy POST that still posts all four switches works too: with
	// subtitles on, the AI switches posted false do not block regeneration and
	// the generated content enables the matching flag (AI ask is preserved).
	store.UpdateFeatureFlags("no-ai", true, false, false, true)
	legacy := featureForm(videoFeatures{Subtitles: true, AIAsk: true}, url.Values{
		"filename": {"no-ai"}, "title": {"No AI"},
	})
	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", legacy.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legacy resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.summary_regenerated"); !hasFlash(body, want) {
		t.Fatalf("legacy resummarize response missing %q", want)
	}
	if len(summaryCalls) != 2 || len(tagCalls) != 1 {
		t.Fatalf("legacy resummarize AI calls: summary=%d tags=%d, want 2/1", len(summaryCalls), len(tagCalls))
	}
	record = mustUpload(t, "no-ai")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true, AISummary: true, AIAsk: true}); got != want {
		t.Fatalf("legacy resummarize flags = %+v, want %+v", got, want)
	}

	// Dormant AI flags with subtitles off: both buttons are refused with the
	// subtitles guard, call no AI, and keep the dormant flags and content.
	seedFeatureUpload(t, "dormant-buttons", "Dormant Buttons", "owner",
		videoFeatures{AISummary: true, AITags: true, AIAsk: true})
	writeSubtitle("dormant-buttons", featureVTT)
	store.UpdateSummaryWithSource("dormant-buttons", "Dormant description", "English", true)
	store.UpdateTags("dormant-buttons", []string{"dormant-tag"})
	dormant := editForm(false, url.Values{
		"filename":        {"dormant-buttons"},
		"title":           {"Dormant Buttons"},
		"tags":            {"dormant-tag"},
		"summarize":       {"Dormant description"},
		"summaryLanguage": {"English"},
	})
	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", dormant.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(body, want) {
		t.Fatalf("disabled resummarize response missing %q", want)
	}
	if len(summaryCalls) != 2 || len(tagCalls) != 1 {
		t.Fatalf("disabled resummarize called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	resp, body = env.request(t, owner, http.MethodPost, "/regenerateTags", dormant.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(body, want) {
		t.Fatalf("disabled regenerateTags response missing %q", want)
	}
	if len(summaryCalls) != 2 || len(tagCalls) != 1 {
		t.Fatalf("disabled regenerateTags called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	record = mustUpload(t, "dormant-buttons")
	if got, want := featuresOf(record), (videoFeatures{AISummary: true, AITags: true, AIAsk: true}); got != want {
		t.Fatalf("disabled buttons changed dormant flags = %+v, want %+v", got, want)
	}
	if record.Summarize != "Dormant description" || len(record.Tags) != 1 || record.Tags[0] != "dormant-tag" {
		t.Fatalf("disabled buttons changed content: %+v", record)
	}

	// Transcript requirement is unchanged: subtitles on but no usable cues
	// renders the transcript guard and calls no AI.
	seedFeatureUpload(t, "no-transcript", "No Transcript", "owner", videoFeatures{Subtitles: true})
	noVTT := editForm(true, url.Values{
		"filename":        {"no-transcript"},
		"title":           {"No Transcript"},
		"summarize":       {""},
		"summaryLanguage": {"English"},
	})
	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", noVTT.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("no-transcript resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.need_transcript"); !hasFlash(body, want) {
		t.Fatalf("no-transcript resummarize response missing %q", want)
	}
	resp, body = env.request(t, owner, http.MethodPost, "/regenerateTags", noVTT.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("no-transcript regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.tags_need_transcript"); !hasFlash(body, want) {
		t.Fatalf("no-transcript regenerateTags response missing %q", want)
	}
	if len(summaryCalls) != 2 || len(tagCalls) != 1 {
		t.Fatalf("no-transcript buttons called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	record = mustUpload(t, "no-transcript")
	if got, want := featuresOf(record), (videoFeatures{Subtitles: true}); got != want {
		t.Fatalf("failed transcript guard changed flags = %+v, want %+v", got, want)
	}

	// Subtitles off wins over the missing-transcript guard: both buttons report
	// the subtitles guard and leave the dormant flags alone.
	seedFeatureUpload(t, "dormant-empty", "Dormant Empty", "owner",
		videoFeatures{AISummary: true, AITags: true})
	noSubsNoVTT := editForm(false, url.Values{"filename": {"dormant-empty"}, "title": {"Dormant Empty"}})
	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", noSubsNoVTT.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subtitles-off empty resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(body, want) {
		t.Fatalf("subtitles-off empty resummarize response missing %q", want)
	}
	resp, body = env.request(t, owner, http.MethodPost, "/regenerateTags", noSubsNoVTT.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subtitles-off empty regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(body, want) {
		t.Fatalf("subtitles-off empty regenerateTags response missing %q", want)
	}
	if len(summaryCalls) != 2 || len(tagCalls) != 1 {
		t.Fatalf("subtitles-off empty buttons called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	record = mustUpload(t, "dormant-empty")
	if got, want := featuresOf(record), (videoFeatures{AISummary: true, AITags: true}); got != want {
		t.Fatalf("subtitles-off empty buttons changed flags = %+v, want %+v", got, want)
	}
}

func TestSubtitleEditorEndpointsRespectFeatureFlag(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "subs-off", "Subtitles Off", "owner", videoFeatures{})
	writeSubtitle("subs-off", featureVTT)
	seedFeatureUpload(t, "subs-on", "Subtitles On", "owner", videoFeatures{Subtitles: true})
	writeSubtitle("subs-on", featureVTT)

	// The editor itself is gated: redirect to the manage list with a flash and
	// leave the stored captions alone.
	resp, body := env.request(t, owner, http.MethodGet, "/addSubtitle?filename=subs-off", "", nil)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("disabled addSubtitle = %d %q, want 303 /manageVideo: %s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	_, manageBody := env.request(t, owner, http.MethodGet, "/manageVideo", "", nil)
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(manageBody, want) {
		t.Fatalf("disabled addSubtitle flash missing %q", want)
	}

	// Translation is gated before any AI call and writes no translated file.
	form := url.Values{
		"filename": {"subs-off"},
		"subtitle": {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nTranslate me\n"},
		"subLang":  {"Chinese"},
	}
	resp, body = env.request(t, owner, http.MethodPost, "/refreshSubtitle", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("disabled refreshSubtitle = %d %q, want 303 /manageVideo: %s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	if got := readSubtitle("subs-off_Chinese"); got != "" {
		t.Fatalf("disabled refreshSubtitle wrote a translated subtitle: %q", got)
	}
	if got := readSubtitle("subs-off"); got != featureVTT {
		t.Fatalf("disabled refreshSubtitle changed the base subtitle: %q", got)
	}

	// "Done" in the subtitle editor is gated too and persists no language variant.
	form = url.Values{
		"filename": {"subs-off"},
		"subtitle": {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nEdited while disabled\n"},
		"subLang":  {"Chinese"},
	}
	resp, body = env.request(t, owner, http.MethodPost, "/addSub", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("disabled addSub = %d %q, want 303 /manageVideo: %s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	if got := readSubtitle("subs-off_Chinese"); got != "" {
		t.Fatalf("disabled addSub wrote a translated subtitle: %q", got)
	}
	_, manageBody = env.request(t, owner, http.MethodGet, "/manageVideo", "", nil)
	if want := i18n.T("en", "flash.subtitles_disabled"); !hasFlash(manageBody, want) {
		t.Fatalf("disabled addSub flash missing %q", want)
	}

	// With the feature enabled the editor and saving behave as before.
	resp, body = env.request(t, owner, http.MethodGet, "/addSubtitle?filename=subs-on", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Hello from the transcript") {
		t.Fatalf("enabled addSubtitle = %d, want 200 with stored subtitles", resp.StatusCode)
	}
	translated := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nTranslated text\n"
	form = url.Values{
		"filename": {"subs-on"},
		"subtitle": {translated},
		"subLang":  {"Chinese"},
	}
	resp, body = env.request(t, owner, http.MethodPost, "/addSub", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("enabled addSub = %d %q, want 303 /manageVideo: %s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	if got := readSubtitle("subs-on_Chinese"); got != translated {
		t.Fatalf("enabled addSub wrote %q, want translated subtitle", got)
	}
}

func TestAskFeatureGate(t *testing.T) {
	env := newFavoritesTestEnv(t)
	guest := env.newClient(t)
	seedFeatureUpload(t, "ask-video", "Ask Video", "owner", videoFeatures{Subtitles: true})
	writeSubtitle("ask-video", featureVTT)
	seedFeatureUpload(t, "ask-empty", "Ask Empty", "owner", videoFeatures{Subtitles: true, AIAsk: true})
	seedFeatureUpload(t, "ask-disabled-empty", "Ask Disabled Empty", "owner", videoFeatures{Subtitles: true})
	// Dormant AI Ask preference: flag on while subtitles is off.
	seedFeatureUpload(t, "ask-dormant", "Ask Dormant", "owner", videoFeatures{AIAsk: true})
	writeSubtitle("ask-dormant", featureVTT)

	askCalls := make(chan askCall, 8)
	stubAskVideo(t, func(vttText, question string) (string, error) {
		askCalls <- askCall{vttText, question}
		return "Stub answer", nil
	})
	const question = `{"question":"What is this about?"}`

	// AI Q&A disabled while subtitles is on: 403 with the localized error and
	// no AI call.
	status, payload := askAbout(t, env, guest, "ask-video", question)
	if status != http.StatusForbidden {
		t.Fatalf("disabled ask status = %d, want 403: %v", status, payload)
	}
	if got := payload["error"]; got != i18n.T("en", "flash.ai_ask_disabled") {
		t.Fatalf("disabled ask error = %v, want %q", got, i18n.T("en", "flash.ai_ask_disabled"))
	}
	if len(askCalls) != 0 {
		t.Fatalf("disabled ask called AI %d time(s)", len(askCalls))
	}

	// Dormant AI Ask with subtitles off is still forbidden, and the gate wins
	// even before empty-question validation.
	status, payload = askAbout(t, env, guest, "ask-dormant", `{"question":""}`)
	if status != http.StatusForbidden {
		t.Fatalf("dormant ask with empty question status = %d, want 403: %v", status, payload)
	}
	if got := payload["error"]; got != i18n.T("en", "flash.ai_ask_disabled") {
		t.Fatalf("dormant ask error = %v, want %q", got, i18n.T("en", "flash.ai_ask_disabled"))
	}
	status, payload = askAbout(t, env, guest, "ask-dormant", question)
	if status != http.StatusForbidden {
		t.Fatalf("dormant ask status = %d, want 403: %v", status, payload)
	}
	if len(askCalls) != 0 {
		t.Fatalf("dormant ask called AI %d time(s)", len(askCalls))
	}

	// Turning subtitles back on activates the stored AI Ask preference.
	store.UpdateFeatureFlags("ask-dormant", true, false, false, true)
	status, payload = askAbout(t, env, guest, "ask-dormant", question)
	if status != http.StatusOK || payload["answer"] != "Stub answer" {
		t.Fatalf("restored ask = %d %v, want 200 Stub answer", status, payload)
	}
	if len(askCalls) != 1 {
		t.Fatalf("restored ask AI calls = %d, want 1", len(askCalls))
	}
	if call := <-askCalls; call.vttText != featureVTT || call.question != "What is this about?" {
		t.Fatalf("ask args = %+v, want transcript and question", call)
	}

	// Enabling AI Ask with subtitles on lets the question through to the AI
	// with the transcript.
	store.UpdateFeatureFlags("ask-video", true, false, false, true)
	status, payload = askAbout(t, env, guest, "ask-video", question)
	if status != http.StatusOK {
		t.Fatalf("enabled ask status = %d, want 200: %v", status, payload)
	}
	if got := payload["answer"]; got != "Stub answer" {
		t.Fatalf("enabled ask answer = %v, want Stub answer", got)
	}
	if len(askCalls) != 1 {
		t.Fatalf("enabled ask AI calls = %d, want 1", len(askCalls))
	}
	if call := <-askCalls; call.vttText != featureVTT || call.question != "What is this about?" {
		t.Fatalf("ask args = %+v, want transcript and question", call)
	}

	// The empty-transcript 400 behavior is unchanged when AI Ask is enabled.
	status, payload = askAbout(t, env, guest, "ask-empty", question)
	if status != http.StatusBadRequest {
		t.Fatalf("empty transcript ask status = %d, want 400: %v", status, payload)
	}
	if got := payload["error"]; got != "This video has no subtitle to answer from yet." {
		t.Fatalf("empty transcript ask error = %v", got)
	}
	if len(askCalls) != 0 {
		t.Fatalf("empty transcript ask called AI %d time(s)", len(askCalls))
	}

	// Disabled wins over empty transcript: no AI call in either case.
	status, payload = askAbout(t, env, guest, "ask-disabled-empty", question)
	if status != http.StatusForbidden {
		t.Fatalf("disabled empty ask status = %d, want 403: %v", status, payload)
	}
	if got := payload["error"]; got != i18n.T("en", "flash.ai_ask_disabled") {
		t.Fatalf("disabled empty ask error = %v, want %q", got, i18n.T("en", "flash.ai_ask_disabled"))
	}
	if len(askCalls) != 0 {
		t.Fatalf("disabled empty ask called AI %d time(s)", len(askCalls))
	}
}

func TestUploadHandlerStoresFeaturesAndPassesAutoProcess(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	pipelineCalls := stubStartPipeline(t)

	postUpload := func(fields map[string][]string, fileName string) (*store.Upload, pipelineParams) {
		t.Helper()
		body, contentType := multipartUploadBody(t, fields, "video", fileName, "fake video bytes")
		resp, respBody := env.request(t, owner, http.MethodPost, "/upload", body,
			map[string]string{"Content-Type": contentType})
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("upload %s status = %d, want 303: %s", fileName, resp.StatusCode, respBody)
		}
		location := resp.Header.Get("Location")
		if !strings.HasPrefix(location, "/player/") {
			t.Fatalf("upload %s redirect = %q, want /player/<filename>", fileName, location)
		}
		filename := strings.TrimPrefix(location, "/player/")
		if len(pipelineCalls) != 1 {
			t.Fatalf("upload %s pipeline starts = %d, want 1", fileName, len(pipelineCalls))
		}
		params := <-pipelineCalls
		if params.Filename != filename {
			t.Fatalf("upload %s pipeline filename = %q", fileName, params.Filename)
		}
		if params.Source != "upload" || params.RawPath == "" {
			t.Fatalf("upload %s pipeline params = %+v, want upload source and raw path", fileName, params)
		}
		return mustUpload(t, filename), params
	}

	// Only subtitles enabled, automatic processing left off.
	record, params := postUpload(map[string][]string{
		"title":            {"Quiet Upload"},
		"featureSubtitles": {"0", "1"},
		"featureAISummary": {"0"},
		"featureAITags":    {"0"},
		"featureAIAsk":     {"0"},
		"autoProcess":      {"0"},
	}, "quiet.mp4")
	if !record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("quiet upload flags = %+v, want only subtitles on", record)
	}
	if params.AutoProcess || params.AISummary || params.AITags {
		t.Fatalf("quiet upload pipeline params = %+v, want no automatic AI", params)
	}
	if record.Title != "Quiet Upload" || record.Model != "small" || record.Language != "Auto-Detect" || record.SummaryLang != "English" {
		t.Fatalf("quiet upload defaults changed: %+v", record)
	}

	// Automatic processing with summary+tags checked while subtitles is not:
	// AI implies subtitles and the pipeline receives the normalized flags.
	record, params = postUpload(map[string][]string{
		"title":            {"Auto Upload"},
		"featureSubtitles": {"0"},
		"featureAISummary": {"0", "1"},
		"featureAITags":    {"0", "1"},
		"featureAIAsk":     {"0"},
		"autoProcess":      {"0", "1"},
	}, "auto.mp4")
	if !record.FeatureSubtitles || !record.FeatureAISummary || !record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("auto upload flags = %+v, want subtitles/summary/tags on", record)
	}
	if !params.AutoProcess || !params.AISummary || !params.AITags {
		t.Fatalf("auto upload pipeline params = %+v, want AutoProcess/AISummary/AITags", params)
	}

	// No feature fields at all: new uploads default to all features off.
	record, params = postUpload(map[string][]string{
		"title": {"Bare Upload"},
	}, "bare.mp4")
	if record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("bare upload flags = %+v, want all off", record)
	}
	if params.AutoProcess || params.AISummary || params.AITags {
		t.Fatalf("bare upload pipeline params = %+v, want no automatic AI", params)
	}

	// Automatic processing alone forces subtitles on but leaves AI gaps off.
	record, params = postUpload(map[string][]string{
		"title":       {"Transcribe Only"},
		"autoProcess": {"1"},
	}, "transcribe.mp4")
	if !record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("transcribe-only flags = %+v, want subtitles on and AI off", record)
	}
	if !params.AutoProcess || params.AISummary || params.AITags {
		t.Fatalf("transcribe-only pipeline params = %+v, want AutoProcess only", params)
	}

	// AI Ask alone also implies subtitles; no automatic processing is started.
	record, params = postUpload(map[string][]string{
		"title":            {"Ask Only"},
		"featureAIAsk":     {"0", "1"},
		"featureSubtitles": {"0"},
	}, "ask-only.mp4")
	if !record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("ask-only flags = %+v, want subtitles+ask on", record)
	}
	if params.AutoProcess || params.AISummary || params.AITags {
		t.Fatalf("ask-only pipeline params = %+v, want no automatic AI", params)
	}
}

func TestYouTubeHandlerStoresFeaturesAndPassesAutoProcess(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	pipelineCalls := stubStartPipeline(t)
	lookupURLs := make(chan string, 4)
	stubLookupYouTube(t, func(url string) (string, string, error) {
		lookupURLs <- url
		return "dQw4w9WgXcQ", "YouTube Title", nil
	})

	form := url.Values{
		"url":              {"https://example.com/watch?v=dQw4w9WgXcQ"},
		"featureSubtitles": {"0"},
		"featureAISummary": {"0", "1"},
		"featureAITags":    {"0"},
		"featureAIAsk":     {"0", "1"},
		"autoProcess":      {"0", "1"},
		"model":            {"tiny"},
		"videoLanguage":    {"Chinese"},
		"summaryLanguage":  {"Chinese"},
	}
	resp, body := env.request(t, owner, http.MethodPost, "/youtube", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("youtube status = %d, want 303: %s", resp.StatusCode, body)
	}
	filename := strings.TrimPrefix(resp.Header.Get("Location"), "/player/")
	if filename != "yt-dQw4w9WgXcQ" {
		t.Fatalf("youtube redirect = %q, want /player/yt-dQw4w9WgXcQ", resp.Header.Get("Location"))
	}
	if len(lookupURLs) != 1 || len(pipelineCalls) != 1 {
		t.Fatalf("lookup calls = %d, pipeline starts = %d, want 1 each", len(lookupURLs), len(pipelineCalls))
	}
	params := <-pipelineCalls
	if params.Filename != filename || params.Source != "youtube" || params.SourceURL != form.Get("url") {
		t.Fatalf("youtube pipeline params = %+v", params)
	}
	if !params.AutoProcess || !params.AISummary || params.AITags {
		t.Fatalf("youtube pipeline AI params = %+v, want AutoProcess+AISummary only", params)
	}
	if params.Model != "tiny" || params.VideoLanguage != "Chinese" || params.SummaryLang != "Chinese" {
		t.Fatalf("youtube pipeline options = %+v", params)
	}
	record := mustUpload(t, filename)
	// AI flags imply subtitles even though featureSubtitles posted "0".
	if !record.FeatureSubtitles || !record.FeatureAISummary || record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("youtube flags = %+v, want subtitles/summary/ask on and tags off", record)
	}
	if record.Title != "YouTube Title" || record.Source != "youtube" || record.SourceURL != form.Get("url") {
		t.Fatalf("youtube record = %+v", record)
	}
	if record.Model != "tiny" || record.Language != "Chinese" || record.SummaryLang != "Chinese" {
		t.Fatalf("youtube record options = %+v", record)
	}
}
