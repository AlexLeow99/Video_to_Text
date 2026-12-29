package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"summavox/internal/config"
)

func useTestSessionSecret(t *testing.T) {
	t.Helper()
	old := config.SecretKey
	config.SecretKey = "unit-test-only-session-secret"
	t.Cleanup(func() { config.SecretKey = old })
}

func TestSessionCookieSigningAndSevenDayInactivityWindow(t *testing.T) {
	useTestSessionSecret(t)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cookie := sessionCookieValue("alice", now.Add(sessionTTL))
	if cookie.Name != sessionCookie || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("unexpected session cookie attributes: %+v", cookie)
	}
	if cookie.MaxAge != int((7 * 24 * time.Hour).Seconds()) {
		t.Fatalf("MaxAge = %d, want 7 days", cookie.MaxAge)
	}
	if !cookie.Expires.Equal(now.Add(sessionTTL)) {
		t.Fatalf("Expires = %v, want %v", cookie.Expires, now.Add(sessionTTL))
	}

	username, exp, ok := parseSessionValue(cookie.Value, now)
	if !ok || username != "alice" || exp != now.Add(sessionTTL).Unix() {
		t.Fatalf("fresh session invalid: user=%q exp=%d ok=%v", username, exp, ok)
	}
	if _, _, ok := parseSessionValue(cookie.Value, now.Add(sessionTTL)); !ok {
		t.Fatal("session should still be valid at exactly seven days")
	}
	if _, _, ok := parseSessionValue(cookie.Value, now.Add(sessionTTL).Add(time.Second)); ok {
		t.Fatal("session must expire after seven days without activity")
	}

	tampered := cookie.Value[:len(cookie.Value)-1] + "0"
	if tampered == cookie.Value {
		tampered = cookie.Value[:len(cookie.Value)-1] + "1"
	}
	if _, _, ok := parseSessionValue(tampered, now); ok {
		t.Fatal("tampered signature must be rejected")
	}

	// A token forged with the old publicly documented fallback key is rejected.
	payload := base64.RawURLEncoding.EncodeToString([]byte("alice|" + strconv.FormatInt(now.Add(time.Hour).Unix(), 10)))
	mac := hmac.New(sha256.New, []byte("summavox-dev-secret-change-me"))
	mac.Write([]byte(payload))
	forged := payload + "." + hex.EncodeToString(mac.Sum(nil))
	if _, _, ok := parseSessionValue(forged, now); ok {
		t.Fatal("old public fallback key must not sign a valid session")
	}
}

func TestActivityRenewsSevenDayWindowFromLastSeen(t *testing.T) {
	useTestSessionSecret(t)
	t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	issued := httptest.NewRecorder()
	setSessionAt(issued, "alice", t0)
	initial := issued.Result().Cookies()[0]

	// Six days later the session is still valid; visiting a page must push the
	// expiry out to seven days from this visit (not seven days from login).
	visitAt := t0.Add(6 * 24 * time.Hour)
	req := httptest.NewRequest(http.MethodGet, "/profile", nil)
	req.AddCookie(initial)
	refreshed := httptest.NewRecorder()
	renewSessionCookie(refreshed, req, visitAt)
	cookies := refreshed.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookie {
		t.Fatalf("expected one refreshed session cookie, got %+v", cookies)
	}
	renewed := cookies[0]
	if !renewed.Expires.Equal(visitAt.Add(sessionTTL)) {
		t.Fatalf("refreshed expiry = %v, want %v", renewed.Expires, visitAt.Add(sessionTTL))
	}
	if renewed.MaxAge != int(sessionTTL.Seconds()) {
		t.Fatalf("refreshed MaxAge = %d", renewed.MaxAge)
	}
	if user, exp, ok := parseSessionValue(renewed.Value, visitAt); !ok || user != "alice" || exp != visitAt.Add(sessionTTL).Unix() {
		t.Fatalf("refreshed cookie not valid at visit: user=%q exp=%d ok=%v", user, exp, ok)
	}
	if _, _, ok := parseSessionValue(renewed.Value, visitAt.Add(sessionTTL)); !ok {
		t.Fatal("refreshed session should remain valid for seven days after the visit")
	}
	if _, _, ok := parseSessionValue(renewed.Value, visitAt.Add(sessionTTL).Add(time.Second)); ok {
		t.Fatal("refreshed session must expire after seven idle days")
	}
	if _, _, ok := parseSessionValue(initial.Value, visitAt.Add(24*time.Hour+time.Second)); ok {
		t.Fatal("the unrefreshed cookie's old expiry must not remain valid")
	}

	// A cookie that was left idle for more than seven days is rejected and cleared.
	lateAt := t0.Add(sessionTTL + time.Second)
	lateReq := httptest.NewRequest(http.MethodGet, "/profile", nil)
	lateReq.AddCookie(initial)
	lateRec := httptest.NewRecorder()
	renewSessionCookie(lateRec, lateReq, lateAt)
	lateCookies := lateRec.Result().Cookies()
	if len(lateCookies) != 1 || lateCookies[0].Name != sessionCookie || lateCookies[0].MaxAge >= 0 {
		t.Fatalf("expired session should clear its cookie, got %+v", lateCookies)
	}
}

func TestSessionRefreshMiddlewareOnlyTouchesAuthActivity(t *testing.T) {
	useTestSessionSecret(t)
	issued := httptest.NewRecorder()
	setSession(issued, "alice")
	initial := issued.Result().Cookies()[0]

	called := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusNoContent)
	})
	handler := withSessionRefresh(next)

	// A dynamic page request refreshes the cookie.
	pageReq := httptest.NewRequest(http.MethodGet, "/player/demo", nil)
	pageReq.AddCookie(initial)
	pageRec := httptest.NewRecorder()
	handler.ServeHTTP(pageRec, pageReq)
	pageCookies := pageRec.Result().Cookies()
	if called != 1 || len(pageCookies) != 1 || pageCookies[0].Name != sessionCookie {
		t.Fatalf("dynamic request should refresh session: called=%d cookies=%+v", called, pageCookies)
	}
	if _, _, ok := parseSessionValue(pageCookies[0].Value, time.Now()); !ok {
		t.Fatal("refreshed cookie should be valid")
	}

	// Static assets do not need to re-issue cookies.
	staticReq := httptest.NewRequest(http.MethodGet, "/static/style.css", nil)
	staticReq.AddCookie(initial)
	staticRec := httptest.NewRecorder()
	handler.ServeHTTP(staticRec, staticReq)
	if len(staticRec.Result().Cookies()) != 0 {
		t.Fatalf("static request should not renew session: %+v", staticRec.Result().Cookies())
	}

	// Logout and login POST manage their own cookies.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/logout"},
		{http.MethodPost, "/login"},
		{http.MethodPost, "/register"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.AddCookie(initial)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("%s %s should not renew by middleware: %+v", tc.method, tc.path, rec.Result().Cookies())
		}
	}

	// An expired cookie on a dynamic page is cleared.
	expired := sessionValue("alice", time.Now().Add(-time.Hour).Unix())
	expReq := httptest.NewRequest(http.MethodGet, "/profile", nil)
	expReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: expired})
	expRec := httptest.NewRecorder()
	handler.ServeHTTP(expRec, expReq)
	expCookies := expRec.Result().Cookies()
	if len(expCookies) != 1 || expCookies[0].MaxAge >= 0 {
		t.Fatalf("expired cookie should be cleared on a dynamic request: %+v", expCookies)
	}
}
