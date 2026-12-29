// Package web is the HTTP layer: routing, sessions, page handlers and JSON
// APIs. All pages share one template set per (language, page) pair.
package web

import (
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"summavox/internal/config"
	"summavox/internal/i18n"
)

type data map[string]any

var templateCache sync.Map // "lang/page" -> *template.Template

// loadTemplate parses layout.html + <page>.html once per (language, page).
func loadTemplate(lang, page string) (*template.Template, error) {
	key := lang + "/" + page
	if cached, ok := templateCache.Load(key); ok {
		return cached.(*template.Template), nil
	}
	funcs := template.FuncMap{
		"T": func(k string, pairs ...any) string { return i18n.T(lang, k, pairs...) },
		"asset": func(name string) string {
			// Version CSS/JS URLs by their file modification time so a normal
			// refresh after a deployment never keeps a stale script cached.
			base := filepath.Base(name)
			if info, err := os.Stat(filepath.Join(config.StaticDir, base)); err == nil {
				return "/static/" + base + "?v=" + strconv.FormatInt(info.ModTime().UnixNano(), 36)
			}
			return "/static/" + base
		},
		"js": func(v any) template.JS {
			encoded, err := json.Marshal(v)
			if err != nil {
				return template.JS(`""`)
			}
			return template.JS(encoded)
		},
		"add": func(a, b int) int { return a + b },
	}
	tpl := template.New("layout").Funcs(funcs)
	files := []string{
		filepath.Join(config.TemplatesDir, "layout.html"),
		filepath.Join(config.TemplatesDir, page+".html"),
	}
	if _, err := tpl.ParseFiles(files...); err != nil {
		return nil, err
	}
	templateCache.Store(key, tpl)
	return tpl, nil
}

// langFromRequest picks the UI language: cookie first, then browser hint.
func langFromRequest(r *http.Request) string {
	if cookie, err := r.Cookie("lang"); err == nil && i18n.Valid(cookie.Value) {
		return cookie.Value
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept-Language")), "zh") {
		return "zh"
	}
	return i18n.DefaultLang
}

// T translates a key for the request's current language.
func T(r *http.Request, key string, pairs ...any) string {
	return i18n.T(langFromRequest(r), key, pairs...)
}

// renderPage executes layout+page with the common data filled in.
func renderPage(w http.ResponseWriter, r *http.Request, page, title string, extra data) {
	lang := langFromRequest(r)
	tpl, err := loadTemplate(lang, page)
	if err != nil {
		log.Printf("template error (%s): %v", page, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	d := data{}
	for k, v := range extra {
		d[k] = v
	}
	d["title"] = title
	d["lang"] = lang
	d["languages"] = i18n.Languages
	d["accentPresets"] = config.AccentPresets
	d["user"] = sessionUser(r)
	if _, ok := d["search"]; !ok {
		d["search"] = ""
	}
	flashes := takeFlashes(w, r)
	if v, ok := d["pendingFlashes"]; ok {
		if pending, ok := v.([][2]string); ok {
			flashes = append(flashes, pending...)
		}
	}
	delete(d, "pendingFlashes")
	d["flashes"] = flashes
	encoded, _ := json.Marshal(i18n.Dict(lang))
	d["i18nJSON"] = template.JS(encoded)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tpl.Execute(w, d); err != nil {
		log.Printf("render error (%s): %v", page, err)
	}
}

// ------------------------------------------------------------ flash cookies

const flashCookie = "flash"

func readFlashes(r *http.Request) [][2]string {
	cookie, err := r.Cookie(flashCookie)
	if err != nil {
		return nil
	}
	decoded, err := url.QueryUnescape(cookie.Value)
	if err != nil {
		return nil
	}
	var items [][2]string
	if json.Unmarshal([]byte(decoded), &items) != nil {
		return nil
	}
	return items
}

// addFlash appends one flash message to the pending cookie queue.
func addFlash(w http.ResponseWriter, r *http.Request, category, message string) {
	items := append(readFlashes(r), [2]string{category, message})
	encoded, _ := json.Marshal(items)
	http.SetCookie(w, &http.Cookie{
		Name: flashCookie, Value: url.QueryEscape(string(encoded)),
		Path: "/", MaxAge: 300, SameSite: http.SameSiteLaxMode,
	})
}

// takeFlashes returns pending messages and clears the cookie.
func takeFlashes(w http.ResponseWriter, r *http.Request) [][2]string {
	items := readFlashes(r)
	if len(items) > 0 {
		http.SetCookie(w, &http.Cookie{
			Name: flashCookie, Value: "", Path: "/", MaxAge: -1,
		})
	}
	return items
}

// ------------------------------------------------------------ json helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
