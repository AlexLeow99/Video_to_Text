package web

import (
	"log"
	"net/http"
	"strings"

	"summavox/internal/ai"
	"summavox/internal/config"
	"summavox/internal/store"
)

const siteName = "MikuFans"

// ------------------------------------------------------------ index

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	search := strings.TrimSpace(r.FormValue("searchBox"))
	records, err := store.ListUploads(search)
	if err != nil {
		log.Printf("list uploads: %v", err)
	}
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
	comments, _ := store.ListCommentsFor(filename, viewer)
	decorateComments(comments, viewer, record.Username)
	commentCount := store.CountComments(filename)
	subtitle := readSubtitle(filename)
	hasTranscript := ai.HasTranscript(subtitle)
	showSummary := hasTranscript && (strings.TrimSpace(record.Summarize) != "" || strings.TrimSpace(record.Error) != "")
	renderPage(w, r, "player", record.Title+" - "+siteName, data{
		"filename":      filename,
		"targets":       record,
		"records":       related,
		"languageList":  languageTargets(filename),
		"comments":      comments,
		"commentCount":  commentCount,
		"danmakuColors": config.DanmakuColors,
		"reaction":      reaction,
		"hasTranscript": hasTranscript,
		"showSummary":   showSummary,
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
	renderPage(w, r, "manageVideo", T(r, "manage.title"),
		data{"targets": targets})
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

// saveVideoInfoForm applies the shared editor fields. Summary text is only kept
// when the saved subtitle contains usable cues; metadata-only/empty VTT clears
// stale AI output instead of showing a title-only or outdated summary.
func saveVideoInfoForm(r *http.Request, filename string) videoInfoSave {
	record, _ := store.UploadByFilename(filename)
	result := videoInfoSave{record: record, subtitle: readSubtitle(filename)}
	if record == nil {
		return result
	}
	hadTranscript := ai.HasTranscript(result.subtitle)
	if title := strings.TrimSpace(r.FormValue("title")); title != "" {
		store.UpdateTitle(filename, title)
	}
	if values, present := r.PostForm["subtitle"]; present {
		result.subtitle = values[0]
		writeSubtitle(filename, result.subtitle)
	}
	result.hasTranscript = ai.HasTranscript(result.subtitle)
	if values, present := r.PostForm["tags"]; present {
		store.UpdateTags(filename, values)
	}
	lang := r.FormValue("summaryLanguage")
	switch {
	case !result.hasTranscript:
		store.UpdateSummary(filename, "", lang)
	case hasPostValue(r, "summarize"):
		store.UpdateSummary(filename, r.PostForm.Get("summarize"), lang)
	case !hadTranscript:
		// Subtitles were just added in this request; any previously stored
		// summary came from an empty/header-only file and is stale.
		store.UpdateSummary(filename, "", lang)
	case lang != "":
		store.UpdateSummary(filename, record.Summarize, lang)
	}
	updated, _ := store.UploadByFilename(filename)
	result.record = updated
	return result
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
	if !saved.hasTranscript {
		renderVideoInfoPage(w, r, record, subtitle, [][2]string{{"error", T(r, "flash.need_transcript")}})
		return
	}
	lang := r.FormValue("summaryLanguage")
	if lang == "" {
		lang = "English"
	}
	var pending [][2]string
	if summary, err := ai.Summarize(subtitle, record.Title, lang); err != nil {
		pending = append(pending, [2]string{"error", T(r, "flash.ai_error", "error", err.Error())})
	} else {
		store.UpdateSummary(filename, summary, lang)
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
	if !saved.hasTranscript {
		renderVideoInfoPage(w, r, record, subtitle, [][2]string{{"error", T(r, "flash.tags_need_transcript")}})
		return
	}
	lang := r.FormValue("summaryLanguage")
	if lang == "" {
		lang = "English"
	}
	var pending [][2]string
	if generated, err := ai.GenerateTags(subtitle, record.Title, lang); err != nil {
		pending = append(pending, [2]string{"error", T(r, "flash.ai_error", "error", err.Error())})
	} else {
		store.UpdateTags(filename, generated)
		pending = append(pending, [2]string{"message", T(r, "flash.tags_regenerated")})
	}
	reloaded, _ := store.UploadByFilename(filename)
	renderVideoInfoPage(w, r, reloaded, subtitle, pending)
}
