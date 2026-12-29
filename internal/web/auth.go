package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log"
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

func sessionValue(username string, exp int64) string {
	payload := username + "|" + strconv.FormatInt(exp, 10)
	value := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return value + "." + signValue(value)
}

// parseSessionValue verifies the HMAC and expiry of a session cookie value.
// Sessions are valid for 7 days after their last refresh; middleware refreshes
// the printed expiry on activity, so the window is one of inactivity rather
// than seven days since login.
func parseSessionValue(cookieValue string, now time.Time) (string, int64, bool) {
	value, sig, found := strings.Cut(cookieValue, ".")
	if !found || !hmac.Equal([]byte(sig), []byte(signValue(value))) {
		return "", 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return "", 0, false
	}
	username, expText, found := strings.Cut(string(raw), "|")
	if !found {
		return "", 0, false
	}
	exp, err := strconv.ParseInt(expText, 10, 64)
	if err != nil || username == "" || now.Unix() > exp {
		return "", 0, false
	}
	return username, exp, true
}

// sessionUser returns the logged-in username or "".
func sessionUser(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	username, _, ok := parseSessionValue(cookie.Value, time.Now())
	if !ok {
		return ""
	}
	return username
}

func sessionCookieValue(username string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name: sessionCookie, Value: sessionValue(username, expires.Unix()),
		Path: "/", MaxAge: int(sessionTTL / time.Second), Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

func setSessionAt(w http.ResponseWriter, username string, now time.Time) {
	http.SetCookie(w, sessionCookieValue(username, now.Add(sessionTTL)))
}

func setSession(w http.ResponseWriter, username string) {
	setSessionAt(w, username, time.Now())
}

func clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		Expires: time.Unix(0, 0), HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

// renewSessionCookie re-issues a valid session with a fresh 7-day expiry. If a
// cookie is present but malformed, forged or expired, it is cleared instead.
func renewSessionCookie(w http.ResponseWriter, r *http.Request, now time.Time) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return
	}
	username, _, ok := parseSessionValue(cookie.Value, now)
	if !ok {
		clearSession(w)
		return
	}
	setSessionAt(w, username, now)
}

// withSessionRefresh slides the session window forward on authenticated
// activity. Static assets are not user activity worth a DB/cookie write; login
// and logout set or clear the cookie themselves. Every page view and API call
// re-issues the signed cookie with exp = now + 7 days, so the session only
// expires after seven full days with no request.
func withSessionRefresh(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !strings.HasPrefix(path, "/static/") {
			if path == "/logout" || ((path == "/login" || path == "/register") && r.Method == http.MethodPost) {
				// These handlers set or clear the session themselves; only
				// remove an already-invalid cookie so it cannot linger.
				if cookie, err := r.Cookie(sessionCookie); err == nil {
					if _, _, ok := parseSessionValue(cookie.Value, time.Now()); !ok {
						clearSession(w)
					}
				}
			} else {
				renewSessionCookie(w, r, time.Now())
			}
		}
		next.ServeHTTP(w, r)
	})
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
	ajax := strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json")
	status := http.StatusBadRequest
	var field, errMsg string
	switch {
	case !usernameRe.MatchString(username):
		field, errMsg = "username", T(r, "flash.reg_bad_username")
	case len(email) > maxEmailBytes || !emailRe.MatchString(email):
		field, errMsg = "email", T(r, "flash.reg_bad_email")
	case len(password) < 6:
		field, errMsg = "password", T(r, "flash.reg_short_pw")
	case password != repassword:
		field, errMsg = "repassword", T(r, "flash.reg_mismatch")
	case store.UsernameExists(username):
		field, errMsg, status = "username", T(r, "flash.reg_taken"), http.StatusConflict
	}
	// fail reports a registration problem either as JSON (the in-place modal)
	// or as the fallback full-page form. The field hint lets the modal focus
	// and select the input that needs attention.
	fail := func(status int, field, message string) {
		if ajax {
			writeJSON(w, status, map[string]any{"error": message, "field": field})
			return
		}
		addFlash(w, r, "error", message)
		renderPage(w, r, "register", T(r, "auth.register_title"),
			data{"username": username, "email": email})
	}
	if errMsg != "" {
		fail(status, field, errMsg)
		return
	}
	if err := store.CreateUser(username, email, store.HashPassword(password), store.Now()); err != nil {
		if store.UsernameExists(username) {
			fail(http.StatusConflict, "username", T(r, "flash.reg_taken"))
			return
		}
		log.Printf("create user %q: %v", username, err)
		fail(http.StatusInternalServerError, "", T(r, "flash.reg_failed"))
		return
	}
	// A successful registration signs the new account in immediately. The
	// modal keeps the current page and media playing; the full-page fallback
	// lands on the home page already signed in.
	setSession(w, username)
	if ajax {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "registered": true, "user": username,
			"avatar_url": freshAvatarURL(username),
		})
		return
	}
	addFlash(w, r, "message", T(r, "flash.reg_success", "name", username))
	http.Redirect(w, r, "/", http.StatusSeeOther)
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
