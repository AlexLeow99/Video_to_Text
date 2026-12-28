package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"summavox/internal/config"
	"summavox/internal/store"
)

const sessionCookie = "sess"
const sessionTTL = 7 * 24 * time.Hour

var (
	usernameRe = regexp.MustCompile(`^[\w.-]{3,32}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	pathNameRe = regexp.MustCompile(`^[\w.-]{1,64}$`)
)

func signValue(value string) string {
	mac := hmac.New(sha256.New, []byte(config.SecretKey))
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

// sessionUser returns the logged-in username or "".
func sessionUser(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	value, sig, found := strings.Cut(cookie.Value, ".")
	if !found || !hmac.Equal([]byte(sig), []byte(signValue(value))) {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return ""
	}
	username, expText, found := strings.Cut(string(raw), "|")
	if !found {
		return ""
	}
	exp, err := strconv.ParseInt(expText, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return ""
	}
	return username
}

func setSession(w http.ResponseWriter, username string) {
	payload := username + "|" + strconv.FormatInt(time.Now().Add(sessionTTL).Unix(), 10)
	value := base64.RawURLEncoding.EncodeToString([]byte(payload))
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value + "." + signValue(value),
		Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
}

// requireLogin redirects to /login (with a flash) when not authenticated.
func requireLogin(w http.ResponseWriter, r *http.Request) (string, bool) {
	user := sessionUser(r)
	if user == "" {
		addFlash(w, r, "error", T(r, "flash.please_login"))
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return "", false
	}
	return user, true
}

// ownedUpload loads an upload and ensures the logged-in user owns it.
func ownedUpload(w http.ResponseWriter, r *http.Request, user, filename string) (*store.Upload, bool) {
	record, err := store.UploadByFilename(filename)
	if err != nil || record == nil {
		http.NotFound(w, r)
		return nil, false
	}
	if record.Username != user {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	return record, true
}

// ------------------------------------------------------------ handlers

func (s *server) handleSetLanguage(w http.ResponseWriter, r *http.Request) {
	lang := r.PathValue("lang")
	target := r.Header.Get("Referer")
	if target == "" || !strings.Contains(target, "://") {
		target = "/"
	}
	http.SetCookie(w, &http.Cookie{
		Name: "lang", Value: lang, Path: "/",
		MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		renderPage(w, r, "register", T(r, "auth.register_title"), data{"username": "", "email": ""})
		return
	}
	_ = r.ParseForm()
	username := strings.TrimSpace(r.FormValue("username"))
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	repassword := r.FormValue("repassword")
	var errMsg string
	switch {
	case !usernameRe.MatchString(username):
		errMsg = T(r, "flash.reg_bad_username")
	case !emailRe.MatchString(email):
		errMsg = T(r, "flash.reg_bad_email")
	case len(password) < 6:
		errMsg = T(r, "flash.reg_short_pw")
	case password != repassword:
		errMsg = T(r, "flash.reg_mismatch")
	case store.UsernameExists(username):
		errMsg = T(r, "flash.reg_taken")
	}
	if errMsg != "" {
		addFlash(w, r, "error", errMsg)
		renderPage(w, r, "register", T(r, "auth.register_title"),
			data{"username": username, "email": email})
		return
	}
	if err := store.CreateUser(username, email, store.HashPassword(password), store.Now()); err != nil {
		addFlash(w, r, "error", err.Error())
		renderPage(w, r, "register", T(r, "auth.register_title"),
			data{"username": username, "email": email})
		return
	}
	addFlash(w, r, "message", T(r, "flash.reg_success"))
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		renderPage(w, r, "login", T(r, "auth.login_title"), data{"username": ""})
		return
	}
	_ = r.ParseForm()
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	user, err := store.UserByUsername(username)
	if err != nil || user == nil || !store.CheckPassword(user.Password, password) {
		addFlash(w, r, "error", T(r, "flash.invalid_login"))
		renderPage(w, r, "login", T(r, "auth.login_title"), data{"username": username})
		return
	}
	setSession(w, username)
	addFlash(w, r, "message", T(r, "flash.welcome", "name", username))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	clearSession(w)
	addFlash(w, r, "message", T(r, "flash.logged_out"))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) handleProfile(w http.ResponseWriter, r *http.Request) {
	username, ok := requireLogin(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		s.handleProfileUpload(w, r, username)
		return
	}
	info, _ := store.UserByUsername(username)
	renderPage(w, r, "profile", T(r, "nav.profile"), data{
		"info":         info,
		"videoCount":   store.CountUploadsByUser(username),
		"commentCount": store.CountCommentsByUser(username),
	})
}

// handleProfileUpload stores a cropped avatar sent as a base64 data URL.
func (s *server) handleProfileUpload(w http.ResponseWriter, r *http.Request, username string) {
	var dataURL string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Image string `json:"image"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		dataURL = body.Image
	} else {
		_ = r.ParseForm()
		dataURL = r.FormValue("croppedImage")
	}
	if _, payload, found := strings.Cut(dataURL, ";base64,"); found {
		dataURL = payload
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL)
	if err != nil || len(raw) < 8 || !isPNG(raw) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid image data."})
		return
	}
	if err := os.WriteFile(filepath.Join(config.UserDir, username+".png"), raw, 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not save the avatar."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func isPNG(raw []byte) bool {
	return len(raw) > 8 && raw[0] == 0x89 && raw[1] == 'P' && raw[2] == 'N' && raw[3] == 'G'
}

// handleAvatar serves the uploaded avatar or a generated SVG initial.
func (s *server) handleAvatar(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	if !pathNameRe.MatchString(username) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(config.UserDir, username+".png")
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		http.ServeFile(w, r, path)
		return
	}
	palette := []string{"#fb7299", "#00a1d6", "#7bd88f", "#ffd166", "#c084fc", "#60a5fa"}
	sum := 0
	for _, ch := range username {
		sum += int(ch)
	}
	color := palette[sum%len(palette)]
	letter := strings.ToUpper(username[:1])
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96">`+
		`<rect width="96" height="96" rx="48" fill="%s"/>`+
		`<text x="48" y="62" font-family="Arial, sans-serif" font-size="42" fill="#ffffff" `+
		`text-anchor="middle">%s</text></svg>`, color, html.EscapeString(letter))
	w.Header().Set("Content-Type", "image/svg+xml")
	_, _ = w.Write([]byte(svg))
}
