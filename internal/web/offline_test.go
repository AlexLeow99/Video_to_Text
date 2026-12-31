package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestOfflineShellAndServiceWorkerRoutes(t *testing.T) {
	env := newFavoritesTestEnv(t)
	guest := env.newClient(t)

	resp, body := env.request(t, guest, http.MethodGet, "/offline", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /offline = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("offline content type = %q", ct)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("offline Cache-Control = %q, want no-cache", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("offline X-Content-Type-Options = %q", got)
	}
	for _, want := range []string{
		`id="offlineVideo"`,
		`id="offlineDanmakuLayer"`,
		`id="offlineDanmakuStatus"`,
		`id="offlineDanmakuUpdate"`,
		`id="offlineVideoControls"`,
		`id="offlinePlayBtn"`,
		`id="offlineSeek"`,
		`id="offlineSpeedBtn"`,
		`id="offlineSubtitleBtn"`,
		`id="offlineSubtitleMenu"`,
		`id="offlineMuteBtn"`,
		`id="offlineFullscreenBtn"`,
		`id="offlineDanmakuTools"`,
		`class="danmaku-bar offline-danmaku-bar"`,
		`id="i-danmaku"`,
		`id="i-danmaku-off"`,
		`id="i-refresh"`,
		`id="i-subtitles"`,
		`id="i-play"`,
		`id="i-pause"`,
		`id="offlineGrid"`,
		`id="emptyState"`,
		`mikufans.videoCache.v1`,
		`mikufans-media-v1`,
		`__mikufans_cache__/subtitle/`,
		`offline?video=`,
		`data-i18n="listTitle"`,
		`window.OfflineDanmaku`,
		`root.OfflineDanmaku`,
		`DanmakuFX`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("offline shell missing %q", want)
		}
	}
	if strings.Contains(body, "INLINE_DANMAKU_RUNTIME") {
		t.Fatal("offline shell still contains the unexpanded runtime placeholder")
	}
	// The cached player now uses the shared custom controls and icon danmaku bar
	// instead of the browser's native controls.
	if strings.Contains(body, `<video id="offlineVideo" controls`) {
		t.Fatal("offline video should not use native controls")
	}
	// The shell must be self-contained: no runtime request is needed for CSS,
	// JS, images or fonts when the network is gone.
	for _, unwanted := range []string{`src="/static`, `href="/static`, `<link rel="stylesheet"`, `<script src=`} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("offline shell should not depend on external assets (%q)", unwanted)
		}
	}

	resp, body = env.request(t, guest, http.MethodGet, "/sw.js", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sw.js = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
		t.Fatalf("service worker content type = %q", ct)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("service worker Cache-Control = %q, want no-cache", got)
	}
	if got := resp.Header.Get("Service-Worker-Allowed"); got != "/" {
		t.Fatalf("Service-Worker-Allowed = %q, want /", got)
	}
	for _, want := range []string{
		"mikufans-offline-shell-v11",
		"skipWaiting",
		"clients.claim",
		"request.mode !== 'navigate'",
		"/offline",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("service worker missing %q", want)
		}
	}
	// It must never intercept ordinary asset/API requests or touch media cache.
	if strings.Contains(body, "mikufans-media-v1") {
		t.Fatalf("service worker should not reference the media cache namespace")
	}
}
