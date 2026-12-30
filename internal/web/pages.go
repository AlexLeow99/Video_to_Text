package web

import (
	"log"
	"net/http"
	"slices"
	"strings"

	"summavox/internal/ai"
	"summavox/internal/config"
	"summavox/internal/store"
	"summavox/internal/tags"
)

const siteName = "MikuFans"

// ------------------------------------------------------------ index

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	search := strings.TrimSpace(r.FormValue("searchBox"))
	records, err := store.ListUploads(search)
	if err != nil {
		log.Printf("list uploads: %v", err)
	}
	applyFavoriteCounts(records)
	applyWatchLaterFlags(records, sessionUser(r))
	renderPage(w, r, "index", siteName,
		data{"records": records, "search": search})
}

// ------------------------------------------------------------ player

func (s *server) handlePlayer(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	record, err := store.UploadByFilename(filename)
	if err != nil || record == nil {
		http.NotFound(w, r)
		return
	}
	if !uploadVisibleTo(r, record) {
		http.NotFound(w, r)
		return
	}
	viewer := sessionUser(r)
	if record.Status == "ready" {
		if views, err := store.IncrementViews(filename); err == nil {
			record.Views = views
		} else {
			log.Printf("increment views %s: %v", filename, err)
		}
	}
	reaction, err := store.ReactionSummaryFor(filename, viewer)
	if err != nil {
		log.Printf("load reactions %s: %v", filename, err)
	}
	related, _ := store.RelatedUploads(filename, 12)
	// Read the revision before the query: if a mutation lands in between, the
	// embedded validator is merely older than the rows and the next refresh
	// returns a fresh 200 instead of a stale 304.
	commentEpoch, commentVersion := s.commentRevs.snapshot(filename)
	comments, err := store.ListCommentsFor(filename, viewer)
	commentEtag := ""
	if err != nil {
		log.Printf("load comments %s: %v", filename, err)
	} else {
		decorateComments(comments, viewer, record.Username)
		commentEtag = formatCommentETag(s.commentRevs.instance, commentEpoch, commentVersion, filename, viewer)
	}
	commentCount := store.CountComments(filename)
	favorited := false
	favoriteCount, _ := store.FavoriteCount(filename)
	favoriteFolders := []store.FavoriteFolder{}
	favoriteFolderID := int64(0)
	favoriteFolderIDs := []int64{}
	if viewer != "" {
		if value, err := store.IsFavorite(filename, viewer); err == nil {
			favorited = value
		} else {
			log.Printf("load favorite state %s: %v", filename, err)
		}
		if folders, err := store.ListFavoriteFolders(viewer); err == nil {
			favoriteFolders = localizedFavoriteFolders(r, folders)
		} else {
			log.Printf("load favorite folders %s: %v", viewer, err)
		}
		if favorited {
			if value, err := store.FavoriteFolderIDFor(filename, viewer); err == nil {
				favoriteFolderID = value
			}
			if ids, err := store.FavoriteFolderIDsFor(filename, viewer); err == nil {
				favoriteFolderIDs = ids
			} else {
				log.Printf("load favorite folder memberships %s: %v", filename, err)
			}
		}
	}
	applyFavoriteCounts(related)
	subtitle := readSubtitle(filename)
	hasTranscript := ai.HasTranscript(subtitle)
	// Subtitles are the master visibility switch: when they are off the
	// description is hidden even if a dormant AI summary flag is stored. Once
	// subtitles are on, the AI summary flag still has to be enabled, and AI
	// summaries still require a usable transcript (owner-written descriptions
	// stay grounded-free).
	showSummary := record.FeatureSubtitles && record.FeatureAISummary && strings.TrimSpace(record.Summarize) != "" && (hasTranscript || record.SummaryCustom)
	qualities, initialQuality := videoQualityOptions(r, filename)
	renderPage(w, r, "player", record.Title+" - "+siteName, data{
		"filename":            filename,
		"targets":             record,
		"records":             related,
		"languageList":        languageTargets(filename),
		"comments":            comments,
		"commentCount":        commentCount,
		"commentEtag":         commentEtag,
		"danmakuColors":       config.DanmakuColors,
		"reaction":            reaction,
		"favorited":           favorited,
		"favoriteCount":       favoriteCount,
		"favoriteFolders":     favoriteFolders,
		"favoriteFoldersData": favoriteFolderListJSON(r, favoriteFolders),
		"favoriteFolderID":    favoriteFolderID,
		"favoriteFolderIDs":   favoriteFolderIDs,
		"hasTranscript":       hasTranscript,
		"showSummary":         showSummary,
		"commentImageLimit":   config.MaxCommentImages,
		"commentImageBytes":   config.MaxCommentImageBytes,
		"commentImagePixels":  config.MaxCommentImagePixels,
		"videoQualities":      qualities,
		"initialVideoSrc":     initialQuality.Src,
		"initialQualityLabel": initialQuality.Label,
	})
}

// ------------------------------------------------------------ manage / edit

func (s *server) handleManage(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost { // "Edit" button -> video info editor
		filename := r.FormValue("filename")
		record, owned := ownedUpload(w, r, user, filename)
		if !owned {
			return
		}
		renderVideoInfoPage(w, r, record, readSubtitle(filename), nil)
		return
	}
	targets, _ := store.UploadsByUser(user)
	totalViews := 0
	for _, target := range targets {
		totalViews += target.Views
	}
	renderPage(w, r, "manageVideo", T(r, "manage.title"),
		data{"targets": targets, "manageCount": len(targets), "manageViews": totalViews})
}

func renderVideoInfoPage(w http.ResponseWriter, r *http.Request, record *store.Upload, subtitle string, pending [][2]string) {
	if record == nil {
		http.NotFound(w, r)
		return
	}
	extra := data{
		"targets":          record,
		"subtitle":         subtitle,
		"summaryLanguages": languagesList(),
		"hasTranscript":    ai.HasTranscript(subtitle),
		"hasCustomCover":   hasCustomCover(record.Filename),
	}
	if len(pending) > 0 {
		extra["pendingFlashes"] = pending
	}
	renderPage(w, r, "videoInfo", T(r, "edit.title")+" - "+record.Title, extra)
}

type videoInfoSave struct {
	record        *store.Upload
	subtitle      string
	hasTranscript bool
}

// saveVideoInfoForm applies the shared editor fields. The edit form posts only
// the subtitles switch; legacy forms may still post the AI switches. Posted
// switches are overlaid on the stored flags, so AI flags stay true as dormant
// preferences while subtitles is off and are never normalized back on.
//
// Subtitles gate the subtitle text only. Description and tags are always
// editable and saved: changing non-empty description/tags enables the matching
// AI flag so the new content becomes visible once subtitles is on (and AI
// generation buttons become available). Clearing content keeps the stored
// flag. Flags are persisted once after the content edits are resolved.
func saveVideoInfoForm(r *http.Request, filename string) videoInfoSave {
	record, _ := store.UploadByFilename(filename)
	result := videoInfoSave{record: record, subtitle: readSubtitle(filename)}
	if record == nil {
		return result
	}
	hadTranscript := ai.HasTranscript(result.subtitle)
	features := applyEditVideoFeatures(r, featuresOf(record))
	if title := strings.TrimSpace(r.FormValue("title")); title != "" {
		store.UpdateTitle(filename, title)
	}
	if features.Subtitles {
		if values, present := r.PostForm["subtitle"]; present {
			result.subtitle = values[0]
			writeSubtitle(filename, result.subtitle)
		}
	}
	result.hasTranscript = ai.HasTranscript(result.subtitle)

	// Description: always process the posted field (legacy guesses are still
	// cleared by resolveSummaryUpdate when captions are added). Enabling the
	// AI summary flag is limited to real content changes with a non-empty
	// result, so saving an unchanged or cleared description leaves it alone.
	oldSummary := normalizeDescription(record.Summarize)
	oldCustom := record.SummaryCustom
	lang := r.FormValue("summaryLanguage")
	if lang == "" {
		lang = record.SummaryLang
	}
	summary, custom := resolveSummaryUpdate(record, hadTranscript, result.hasTranscript,
		r.PostForm.Get("summarize"), hasPostValue(r, "summarize"))
	descriptionChanged := summary != oldSummary || custom != oldCustom
	if descriptionChanged && strings.TrimSpace(summary) != "" {
		features.AISummary = true
	}
	if hasPostValue(r, "summarize") || descriptionChanged {
		store.UpdateSummaryWithSource(filename, summary, lang, custom)
	}

	// Tags: always process the posted field. A non-empty edit enables AI tags;
	// clearing the list keeps whatever flag was stored (nothing is shown).
	if values, present := r.PostForm["tags"]; present {
		normalized := tags.NormalizeList(values)
		if len(normalized) > 0 && !slices.Equal(normalized, record.Tags) {
			features.AITags = true
		}
		store.UpdateTags(filename, normalized)
	}

	store.UpdateFeatureFlags(filename, features.Subtitles, features.AISummary, features.AITags, features.AIAsk)
	updated, _ := store.UploadByFilename(filename)
	result.record = updated
	return result
}

// resolveSummaryUpdate decides whether an edit is a user-written description
// or an AI summary. Custom descriptions may be kept without any subtitles;
// unchanged legacy AI guesses are cleared while there is no usable transcript
// and are also cleared when captions are first added.
func resolveSummaryUpdate(record *store.Upload, hadTranscript, hasTranscript bool, posted string, present bool) (string, bool) {
	old, oldCustom := "", false
	if record != nil {
		old = normalizeDescription(record.Summarize)
		oldCustom = record.SummaryCustom
	}
	if !present {
		if !oldCustom && !hadTranscript && hasTranscript {
			return "", false
		}
		return old, oldCustom
	}
	summary := normalizeDescription(posted)
	if summary == "" {
		return "", false
	}
	changed := summary != old
	if !hasTranscript || !hadTranscript {
		if changed || oldCustom {
			return summary, true
		}
		return "", false
	}
	if changed {
		return summary, true
	}
	return summary, oldCustom
}

// normalizeDescription makes browser textarea line endings (CRLF) compare
// equal to text stored in the database (LF) and trims surrounding blank space.
func normalizeDescription(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.TrimSpace(text)
}

func hasPostValue(r *http.Request, key string) bool {
	_, present := r.PostForm[key]
	return present
}

func (s *server) handleVideoInfo(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	filename := r.FormValue("filename")
	if _, owned := ownedUpload(w, r, user, filename); !owned {
		return
	}
	saveVideoInfoForm(r, filename)
	addFlash(w, r, "message", T(r, "flash.changes_saved"))
	http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
}

func (s *server) handleResummarize(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	saved := saveVideoInfoForm(r, filename)
	record = saved.record
	subtitle := saved.subtitle
	if record == nil {
		http.NotFound(w, r)
		return
	}
	// Regenerating a description depends on subtitles being enabled, not on
	// the AI summary flag: a subtitles-on video can generate a description even
	// when its AI summary flag is off, and the successful retry turns the flag
	// on. Dormant AI flags are preserved.
	if !record.FeatureSubtitles {
		renderVideoInfoPage(w, r, record, subtitle, [][2]string{{"error", T(r, "flash.subtitles_disabled")}})
		return
	}
	if !saved.hasTranscript {
		renderVideoInfoPage(w, r, record, subtitle, [][2]string{{"error", T(r, "flash.need_transcript")}})
		return
	}
	lang := r.FormValue("summaryLanguage")
	if lang == "" {
		lang = "English"
	}
	var pending [][2]string
	if summary, err := summarizeVideo(subtitle, record.Title, lang); err != nil {
		pending = append(pending, [2]string{"error", T(r, "flash.ai_error", "error", err.Error())})
	} else {
		store.UpdateSummary(filename, summary, lang)
		store.UpdateFeatureFlags(filename, record.FeatureSubtitles, true, record.FeatureAITags, record.FeatureAIAsk)
		// A successful manual retry supersedes the automatic-pass warning that
		// the edit page shows from uploads.error.
		store.ClearUploadError(filename)
		pending = append(pending, [2]string{"message", T(r, "flash.summary_regenerated")})
	}
	reloaded, _ := store.UploadByFilename(filename)
	renderVideoInfoPage(w, r, reloaded, subtitle, pending)
}

func (s *server) handleRegenerateTags(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	saved := saveVideoInfoForm(r, filename)
	record = saved.record
	subtitle := saved.subtitle
	if record == nil {
		http.NotFound(w, r)
		return
	}
	// Tag generation likewise depends on subtitles, not the AI tags flag, and
	// enables AI tags only after a successful regeneration.
	if !record.FeatureSubtitles {
		renderVideoInfoPage(w, r, record, subtitle, [][2]string{{"error", T(r, "flash.subtitles_disabled")}})
		return
	}
	if !saved.hasTranscript {
		renderVideoInfoPage(w, r, record, subtitle, [][2]string{{"error", T(r, "flash.tags_need_transcript")}})
		return
	}
	lang := r.FormValue("summaryLanguage")
	if lang == "" {
		lang = "English"
	}
	var pending [][2]string
	if generated, err := generateVideoTags(subtitle, record.Title, lang); err != nil {
		pending = append(pending, [2]string{"error", T(r, "flash.ai_error", "error", err.Error())})
	} else {
		store.UpdateTags(filename, generated)
		store.UpdateFeatureFlags(filename, record.FeatureSubtitles, record.FeatureAISummary, true, record.FeatureAIAsk)
		store.ClearUploadError(filename)
		pending = append(pending, [2]string{"message", T(r, "flash.tags_regenerated")})
	}
	reloaded, _ := store.UploadByFilename(filename)
	renderVideoInfoPage(w, r, reloaded, subtitle, pending)
}

// handleGenerateSubtitle is the manual "AI generate subtitles" action. It is
// the only way subtitles are produced when automatic processing was off at
// upload time, and it requires the subtitles feature to be on. After
// generating, it fills still-empty description/tags only for AI flags that are
// already stored on the video (for example upload-time choices kept dormant
// while subtitles was off, or flags enabled by editing that content); merely
// generating subtitles never enables an AI flag. Existing content is kept.
func (s *server) handleGenerateSubtitle(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	fromSubtitleEditor := r.FormValue("from") == "addSubtitle"
	var subtitle, title, subLang string
	if fromSubtitleEditor {
		title = strings.TrimSpace(r.FormValue("title"))
		if title == "" {
			title = record.Title
		}
		subtitle = r.FormValue("subtitle")
		if subtitle == "" {
			subtitle = readSubtitle(filename)
		}
		subLang = r.FormValue("subLang")
	} else {
		// Saving first persists pending feature toggles, title and subtitle
		// edits from the edit form before the generated subtitles replace them.
		saved := saveVideoInfoForm(r, filename)
		record = saved.record
		subtitle = saved.subtitle
		if record != nil {
			title = record.Title
		}
	}
	if record == nil {
		http.NotFound(w, r)
		return
	}
	fail := func(message string) {
		pending := [][2]string{{"error", message}}
		if fromSubtitleEditor {
			renderAddSubtitlePage(w, r, filename, title, subtitle, subLang, pending)
		} else {
			renderVideoInfoPage(w, r, record, subtitle, pending)
		}
	}
	if !record.FeatureSubtitles {
		fail(T(r, "flash.subtitles_disabled"))
		return
	}
	if record.Status != "ready" {
		fail(T(r, "flash.subtitles_not_ready"))
		return
	}
	generated, err := generateSubtitles(filename, record.Model, record.Language, nil)
	if err != nil {
		log.Printf("generate subtitles %s: %v", filename, err)
		fail(T(r, "flash.subtitle_generate_failed", "error", err.Error()))
		return
	}
	writeSubtitle(filename, generated)
	store.ClearUploadError(filename)
	pending := [][2]string{{"message", T(r, "flash.subtitle_generated")}}
	summaryLang := strings.TrimSpace(record.SummaryLang)
	if summaryLang == "" {
		summaryLang = "English"
	}
	if record.FeatureAISummary && strings.TrimSpace(record.Summarize) == "" {
		if summary, err := summarizeVideo(generated, record.Title, summaryLang); err != nil {
			pending = append(pending, [2]string{"error", T(r, "flash.ai_error", "error", err.Error())})
		} else {
			store.UpdateSummary(filename, summary, summaryLang)
			pending = append(pending, [2]string{"message", T(r, "flash.summary_regenerated")})
		}
	}
	if record.FeatureAITags && len(record.Tags) == 0 {
		if generatedTags, err := generateVideoTags(generated, record.Title, summaryLang); err != nil {
			pending = append(pending, [2]string{"error", T(r, "flash.ai_error", "error", err.Error())})
		} else {
			store.UpdateTags(filename, generatedTags)
			pending = append(pending, [2]string{"message", T(r, "flash.tags_regenerated")})
		}
	}
	reloaded, _ := store.UploadByFilename(filename)
	if fromSubtitleEditor {
		renderAddSubtitlePage(w, r, filename, title, generated, subLang, pending)
		return
	}
	renderVideoInfoPage(w, r, reloaded, generated, pending)
}
