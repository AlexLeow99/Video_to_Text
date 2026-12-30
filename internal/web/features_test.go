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

func TestSaveVideoInfoFormFeatureGating(t *testing.T) {
	newFavoritesTestEnv(t)
	seedFeatureUpload(t, "edit-video", "Original Title", "owner",
		videoFeatures{Subtitles: true, AISummary: true, AITags: true, AIAsk: true})
	writeSubtitle("edit-video", featureVTT)
	store.UpdateTags("edit-video", []string{"keep-tag"})
	store.UpdateSummaryWithSource("edit-video", "Original description", "English", true)

	// Disabling every feature preserves the data of the disabled features and
	// still applies the title.
	form := featureForm(videoFeatures{}, url.Values{
		"title":           {"Updated Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nnew subtitle\n"},
		"tags":            {"new-tag"},
		"summarize":       {"New description"},
		"summaryLanguage": {"Chinese"},
	})
	saved := saveVideoInfoForm(newFormRequest(form), "edit-video")
	record := mustUpload(t, "edit-video")
	if record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("stored flags = %+v, want all off", record)
	}
	if record.Title != "Updated Title" {
		t.Fatalf("title = %q, want Updated Title", record.Title)
	}
	if got := readSubtitle("edit-video"); got != featureVTT {
		t.Fatalf("disabled subtitles must be preserved, got %q", got)
	}
	if saved.subtitle != featureVTT || !saved.hasTranscript {
		t.Fatalf("saved subtitle state = (%q, %v), want stored VTT with transcript", saved.subtitle, saved.hasTranscript)
	}
	if got := record.Tags; len(got) != 1 || got[0] != "keep-tag" {
		t.Fatalf("disabled tags must be preserved, got %v", got)
	}
	if record.Summarize != "Original description" || record.SummaryLang != "English" || !record.SummaryCustom {
		t.Fatalf("disabled summary must be preserved, got %+v", record)
	}

	// Re-enabling only subtitles saves subtitle edits but still ignores tags and
	// description.
	form = featureForm(videoFeatures{Subtitles: true}, url.Values{
		"title":           {"Updated Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nedited cue\n"},
		"tags":            {"ignored-tag"},
		"summarize":       {"Ignored description"},
		"summaryLanguage": {"Chinese"},
	})
	saved = saveVideoInfoForm(newFormRequest(form), "edit-video")
	record = mustUpload(t, "edit-video")
	if !record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("stored flags = %+v, want only subtitles on", record)
	}
	if got := readSubtitle("edit-video"); !strings.Contains(got, "edited cue") {
		t.Fatalf("enabled subtitles were not saved, got %q", got)
	}
	if got := record.Tags; len(got) != 1 || got[0] != "keep-tag" {
		t.Fatalf("tags changed while AI tags were disabled: %v", got)
	}
	if record.Summarize != "Original description" || record.SummaryLang != "English" {
		t.Fatalf("summary changed while AI summary was disabled: %+v", record)
	}

	// AI summary/tags posted without subtitles: the invariant keeps subtitles
	// enabled and the data updates.
	form = featureForm(videoFeatures{AISummary: true, AITags: true}, url.Values{
		"title":           {"Updated Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nAI cue\n"},
		"tags":            {"new-tag", "Second Tag"},
		"summarize":       {"AI style description"},
		"summaryLanguage": {"Chinese"},
	})
	saved = saveVideoInfoForm(newFormRequest(form), "edit-video")
	record = mustUpload(t, "edit-video")
	if !record.FeatureSubtitles || !record.FeatureAISummary || !record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("stored flags = %+v, want subtitles forced on with summary and tags", record)
	}
	if got := readSubtitle("edit-video"); !strings.Contains(got, "AI cue") {
		t.Fatalf("normalized subtitles were not saved, got %q", got)
	}
	if got := record.Tags; len(got) != 2 || got[0] != "new-tag" || got[1] != "Second Tag" {
		t.Fatalf("tags = %v, want [new-tag Second Tag]", got)
	}
	if record.Summarize != "AI style description" || record.SummaryLang != "Chinese" {
		t.Fatalf("summary = %q / %q, want AI style description / Chinese", record.Summarize, record.SummaryLang)
	}

	// A legacy direct POST without any feature key preserves the stored flags.
	store.UpdateFeatureFlags("edit-video", true, true, false, true)
	writeSubtitle("edit-video", featureVTT)
	store.UpdateTags("edit-video", []string{"keep-tag"})
	store.UpdateSummaryWithSource("edit-video", "Original description", "English", true)
	form = url.Values{
		"title":           {"Legacy Title"},
		"subtitle":        {"WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nlegacy cue\n"},
		"tags":            {"should-not-save"},
		"summarize":       {"Legacy new description"},
		"summaryLanguage": {"English"},
	}
	saved = saveVideoInfoForm(newFormRequest(form), "edit-video")
	record = mustUpload(t, "edit-video")
	if !record.FeatureSubtitles || !record.FeatureAISummary || record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("absent feature keys must preserve flags, got %+v", record)
	}
	if record.Title != "Legacy Title" {
		t.Fatalf("title = %q, want Legacy Title", record.Title)
	}
	if got := readSubtitle("edit-video"); !strings.Contains(got, "legacy cue") {
		t.Fatalf("subtitles were not saved with preserved flags, got %q", got)
	}
	if got := record.Tags; len(got) != 1 || got[0] != "keep-tag" {
		t.Fatalf("tags changed while the preserved AI tags flag is off: %v", got)
	}
	if record.Summarize != "Legacy new description" {
		t.Fatalf("summary = %q, want Legacy new description", record.Summarize)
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

func TestAIButtonsRespectFeatureFlags(t *testing.T) {
	env := newFavoritesTestEnv(t)
	owner := env.newClient(t)
	env.register(t, owner, "owner")
	seedFeatureUpload(t, "no-ai", "No AI", "owner", videoFeatures{Subtitles: true})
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

	// AI summary disabled in the posted form: the button renders the guard and
	// never calls the AI; existing content stays untouched.
	form := featureForm(videoFeatures{Subtitles: true}, url.Values{"filename": {"no-ai"}, "title": {"No AI"}})
	resp, body := env.request(t, owner, http.MethodPost, "/resummarize", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.ai_summary_disabled"); !hasFlash(body, want) {
		t.Fatalf("disabled resummarize response missing %q", want)
	}
	if len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("disabled resummarize called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	if record := mustUpload(t, "no-ai"); record.Summarize != "Original description" || !record.SummaryCustom || record.Error != "stale automatic warning" {
		t.Fatalf("disabled resummarize changed the summary: %+v", record)
	}

	// AI tags disabled: the tags button renders its guard and never calls AI.
	resp, body = env.request(t, owner, http.MethodPost, "/regenerateTags", form.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.ai_tags_disabled"); !hasFlash(body, want) {
		t.Fatalf("disabled regenerateTags response missing %q", want)
	}
	if len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("disabled regenerateTags called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}
	if record := mustUpload(t, "no-ai"); len(record.Tags) != 1 || record.Tags[0] != "original-tag" || record.Error != "stale automatic warning" {
		t.Fatalf("disabled regenerateTags changed the tags: %v", record.Tags)
	}

	// A legacy POST without feature keys preserves the stored (disabled) flags.
	legacy := url.Values{"filename": {"no-ai"}, "title": {"No AI"}}
	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", legacy.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legacy resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.ai_summary_disabled"); !hasFlash(body, want) {
		t.Fatalf("legacy resummarize response missing %q", want)
	}
	resp, body = env.request(t, owner, http.MethodPost, "/regenerateTags", legacy.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legacy regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.ai_tags_disabled"); !hasFlash(body, want) {
		t.Fatalf("legacy regenerateTags response missing %q", want)
	}
	if len(summaryCalls) != 0 || len(tagCalls) != 0 {
		t.Fatalf("legacy disabled buttons called AI: summary=%d tags=%d", len(summaryCalls), len(tagCalls))
	}

	// Enabling both AI features makes the same buttons call AI and store results.
	enabled := featureForm(videoFeatures{Subtitles: true, AISummary: true, AITags: true},
		url.Values{"filename": {"no-ai"}, "title": {"No AI"}})
	resp, body = env.request(t, owner, http.MethodPost, "/regenerateTags", enabled.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enabled regenerateTags status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.tags_regenerated"); !hasFlash(body, want) {
		t.Fatalf("enabled regenerateTags response missing %q", want)
	}
	if len(tagCalls) != 1 || len(summaryCalls) != 0 {
		t.Fatalf("enabled regenerateTags AI calls: summary=%d tags=%d, want 0/1", len(summaryCalls), len(tagCalls))
	}
	if record := mustUpload(t, "no-ai"); len(record.Tags) != 1 || record.Tags[0] != "fresh-tag" {
		t.Fatalf("enabled regenerateTags tags = %v, want [fresh-tag]", record.Tags)
	}
	if record := mustUpload(t, "no-ai"); record.Error != "" {
		t.Fatalf("successful tag regeneration left the stale upload warning: %q", record.Error)
	}

	resp, body = env.request(t, owner, http.MethodPost, "/resummarize", enabled.Encode(), formHeaders())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enabled resummarize status = %d, want 200: %s", resp.StatusCode, body)
	}
	if want := i18n.T("en", "flash.summary_regenerated"); !hasFlash(body, want) {
		t.Fatalf("enabled resummarize response missing %q", want)
	}
	if len(summaryCalls) != 1 || len(tagCalls) != 1 {
		t.Fatalf("enabled resummarize AI calls: summary=%d tags=%d, want 1/1", len(summaryCalls), len(tagCalls))
	}
	if record := mustUpload(t, "no-ai"); record.Summarize != "Fresh summary" || !record.FeatureAISummary || !record.FeatureAITags {
		t.Fatalf("enabled resummarize record = %+v, want Fresh summary with AI features on", record)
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

	type askCall struct{ vttText, question string }
	askCalls := make(chan askCall, 8)
	stubAskVideo(t, func(vttText, question string) (string, error) {
		askCalls <- askCall{vttText, question}
		return "Stub answer", nil
	})
	ask := func(filename string) (int, map[string]any) {
		t.Helper()
		resp, body := env.request(t, guest, http.MethodPost, "/api/ask/"+filename,
			`{"question":"What is this about?"}`,
			map[string]string{"Content-Type": "application/json"})
		return resp.StatusCode, decodeJSONBody(t, body)
	}

	// AI Q&A disabled: 403 with the localized error and no AI call.
	status, payload := ask("ask-video")
	if status != http.StatusForbidden {
		t.Fatalf("disabled ask status = %d, want 403: %v", status, payload)
	}
	if got := payload["error"]; got != i18n.T("en", "flash.ai_ask_disabled") {
		t.Fatalf("disabled ask error = %v, want %q", got, i18n.T("en", "flash.ai_ask_disabled"))
	}
	if len(askCalls) != 0 {
		t.Fatalf("disabled ask called AI %d time(s)", len(askCalls))
	}

	// Enabling AI Ask lets the question through to the AI with the transcript.
	store.UpdateFeatureFlags("ask-video", true, false, false, true)
	status, payload = ask("ask-video")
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
	status, payload = ask("ask-empty")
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
	status, payload = ask("ask-disabled-empty")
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
