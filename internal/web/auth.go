package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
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
	case len(email) > maxEmailBytes || !emailRe.MatchString(email):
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
	ajax := strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json")
	user, err := store.UserByUsername(username)
	if err != nil || user == nil || !store.CheckPassword(user.Password, password) {
		if ajax {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.invalid_login")})
			return
		}
		addFlash(w, r, "error", T(r, "flash.invalid_login"))
		renderPage(w, r, "login", T(r, "auth.login_title"), data{"username": username})
		return
	}
	setSession(w, username)
	if ajax {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "user": username, "avatar_url": freshAvatarURL(username),
		})
		return
	}
	addFlash(w, r, "message", T(r, "flash.welcome", "name", username))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	clearSession(w)
	addFlash(w, r, "message", T(r, "flash.logged_out"))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
