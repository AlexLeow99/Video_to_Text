package web

import (
	"net/http"
	"strings"

	"summavox/internal/ai"
	"summavox/internal/store"
)

// renderAddSubtitlePage renders the subtitle editor with any pending messages.
func renderAddSubtitlePage(w http.ResponseWriter, r *http.Request, filename, title, subtitle, subLang string, pending [][2]string) {
	extra := data{
		"filename":       filename,
		"title":          title,
		"subtitle":       subtitle,
		"newSubtitle":    subtitle,
		"subLang":        subLang,
		"languageList":   languagesList(),
		"languageTarget": languageTargets(filename),
		"hasTranscript":  ai.HasTranscript(subtitle),
	}
	if len(pending) > 0 {
		extra["pendingFlashes"] = pending
	}
	renderPage(w, r, "addSubtitle", T(r, "subs.title", "title", title), extra)
}

// handleAddSubtitle renders the subtitle editor (GET or POST with filename).
func (s *server) handleAddSubtitle(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	if !record.FeatureSubtitles {
		addFlash(w, r, "error", T(r, "flash.subtitles_disabled"))
		http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
		return
	}
	subtitle := r.FormValue("subtitle")
	if subtitle == "" {
		subtitle = readSubtitle(filename)
	}
	renderAddSubtitlePage(w, r, filename, record.Title, subtitle, r.FormValue("subLang"), nil)
}

// handleRefreshSubtitle translates the subtitle with DeepSeek and saves it.
func (s *server) handleRefreshSubtitle(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	if !record.FeatureSubtitles {
		addFlash(w, r, "error", T(r, "flash.subtitles_disabled"))
		http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
		return
	}
	title := r.FormValue("title")
	if title == "" {
		title = record.Title
	}
	subtitle := r.FormValue("subtitle")
	if subtitle == "" {
		subtitle = readSubtitle(filename)
	}
	subLang := strings.TrimSpace(r.FormValue("subLang"))
	if subLang == "" {
		addFlash(w, r, "error", T(r, "flash.select_sub_lang"))
	} else if translated, err := ai.TranslateVTT(subtitle, subLang); err != nil {
		addFlash(w, r, "error", T(r, "flash.ai_error", "error", err.Error()))
	} else {
		writeSubtitle(filename+"_"+subLang, translated)
		subtitle = translated
		addFlash(w, r, "message", T(r, "flash.translated_saved", "lang", subLang))
	}
	renderAddSubtitlePage(w, r, filename, title, subtitle, subLang, nil)
}

// handleAddSub saves the edited subtitle ("Done" button).
func (s *server) handleAddSub(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	filename := r.FormValue("filename")
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	if !record.FeatureSubtitles {
		addFlash(w, r, "error", T(r, "flash.subtitles_disabled"))
		http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
		return
	}
	subtitle := r.FormValue("subtitle")
	subLang := strings.TrimSpace(r.FormValue("subLang"))
	if subLang != "" {
		writeSubtitle(filename+"_"+subLang, subtitle)
	} else {
		addFlash(w, r, "error", T(r, "flash.select_sub_lang2"))
	}
	http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
}

var _ = store.Now
