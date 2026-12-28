package web

import (
	"net/http"
	"strings"

	"summavox/internal/ai"
	"summavox/internal/store"
)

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
	subtitle := r.FormValue("subtitle")
	if subtitle == "" {
		subtitle = readSubtitle(filename)
	}
	renderPage(w, r, "addSubtitle", T(r, "subs.title", "title", record.Title), data{
		"filename":       filename,
		"title":          record.Title,
		"subtitle":       subtitle,
		"subLang":        r.FormValue("subLang"),
		"languageList":   languagesList(),
		"languageTarget": languageTargets(filename),
		"hasTranscript":  ai.HasTranscript(subtitle),
	})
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
	renderPage(w, r, "addSubtitle", T(r, "subs.title", "title", title), data{
		"filename":       filename,
		"title":          title,
		"subtitle":       subtitle,
		"subLang":        subLang,
		"languageList":   languagesList(),
		"languageTarget": languageTargets(filename),
		"hasTranscript":  ai.HasTranscript(subtitle),
	})
}

// handleAddSub saves the edited subtitle ("Done" button).
func (s *server) handleAddSub(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	filename := r.FormValue("filename")
	if _, owned := ownedUpload(w, r, user, filename); !owned {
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
