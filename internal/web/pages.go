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
	comments, _ := store.ListComments(filename)
	renderPage(w, r, "player", record.Title+" - "+siteName, data{
		"filename":      filename,
		"targets":       record,
		"records":       related,
		"languageList":  languageTargets(filename),
		"comments":      comments,
		"danmakuColors": config.DanmakuColors,
		"reaction":      reaction,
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
		renderPage(w, r, "videoInfo", T(r, "edit.title")+" - "+record.Title, data{
			"targets":          record,
			"subtitle":         readSubtitle(filename),
			"summaryLanguages": languagesList(),
		})
		return
	}
	targets, _ := store.UploadsByUser(user)
	renderPage(w, r, "manageVideo", T(r, "manage.title"),
		data{"targets": targets})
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
	if title := strings.TrimSpace(r.FormValue("title")); title != "" {
		store.UpdateTitle(filename, title)
	}
	if values, present := r.PostForm["subtitle"]; present {
		writeSubtitle(filename, values[0])
	}
	lang := r.FormValue("summaryLanguage")
	if values, present := r.PostForm["summarize"]; present {
		store.UpdateSummary(filename, values[0], lang)
	} else if lang != "" {
		if record, _ := store.UploadByFilename(filename); record != nil {
			store.UpdateSummary(filename, record.Summarize, lang)
		}
	}
	addFlash(w, r, "message", T(r, "flash.changes_saved"))
	http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
}

func (s *server) handleResummarize(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = record.Title
	}
	lang := r.FormValue("summaryLanguage")
	if lang == "" {
		lang = "English"
	}
	subtitle := r.FormValue("subtitle")
	if subtitle == "" {
		subtitle = readSubtitle(filename)
	}
	if summary, err := ai.Summarize(subtitle, title, lang); err != nil {
		addFlash(w, r, "error", T(r, "flash.ai_error", "error", err.Error()))
	} else {
		store.UpdateSummary(filename, summary, lang)
		addFlash(w, r, "message", T(r, "flash.summary_regenerated"))
	}
	reloaded, _ := store.UploadByFilename(filename)
	renderPage(w, r, "videoInfo", T(r, "edit.title")+" - "+title, data{
		"targets":          reloaded,
		"subtitle":         subtitle,
		"summaryLanguages": languagesList(),
	})
}
