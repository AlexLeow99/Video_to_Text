package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"summavox/internal/store"
)

const testErrWatchLaterNotReady = "Watch later is available once processing finishes."

func TestWatchLaterAPIAndPageLifecycle(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "pub1", "Public One", "alice", true, true)
	seedFavoriteUpload(t, "pub2", "Bob Public", "bob", true, true)
	seedFavoriteUpload(t, "hidden", "Alice Draft", "alice", true, false)
	seedFavoriteUpload(t, "proc", "Alice Processing", "alice", false, true)
	seedFavoriteUpload(t, "failed", "Bob Failed", "bob", false, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Two users favorite pub2 so the watch-later page can render a real
	// cross-user favorite count next to its cards.
	if status, body := setFavoriteInFolderForTest(t, env, alice, "pub2", true, nil); status != http.StatusOK || body.Count != 1 {
		t.Fatalf("alice favorite pub2 = %d %+v", status, body)
	}
	if status, body := setFavoriteInFolderForTest(t, env, bob, "pub2", true, nil); status != http.StatusOK || body.Count != 2 {
		t.Fatalf("bob favorite pub2 = %d %+v", status, body)
	}

	// Guests are redirected from the page and rejected by every API before any
	// body validation happens.
	resp, _ := env.request(t, guest, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
		t.Fatalf("guest /watch-later = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/watch-later", ""},
		{http.MethodGet, "/api/videos/pub1/watch-later", ""},
		{http.MethodPost, "/api/videos/pub1/watch-later", `{"watchLater":true}`},
		{http.MethodPost, "/api/videos/pub1/watch-later", `{`},
		{http.MethodPost, "/api/videos/missing/watch-later", `{"watchLater":true}`},
	} {
		headers := map[string]string{"Content-Type": "application/json"}
		resp, raw := env.request(t, guest, tc.method, tc.path, tc.body, headers)
		requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusUnauthorized, testErrPleaseLogin)
	}

	// Alice starts with an empty list and the page renders its empty state.
	status, names, count := watchLaterListForTest(t, env, alice)
	if status != http.StatusOK || count != 0 || names == nil || len(names) != 0 {
		t.Fatalf("alice initial watch later = %d %v count=%d", status, names, count)
	}
	status, state := watchLaterStateForTest(t, env, alice, "pub1")
	if status != http.StatusOK || state.Filename != "pub1" || state.WatchLater || state.Error != "" {
		t.Fatalf("alice initial state = %d %+v", status, state)
	}
	resp, emptyPage := env.request(t, alice, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice empty /watch-later = %d", resp.StatusCode)
	}
	for _, want := range []string{
		"Watch later", "Nothing saved for later",
		"Tap the clock on a video on the home page to save it here.",
		`id="watchLaterPage"`, `id="watchLaterCount">0 saved<`, `id="watchLaterEmptyState"`, `id="watchLaterGrid"`,
		`href="/favorites"`, `href="/watch-later"`, `/static/watch-later.js`,
	} {
		if !strings.Contains(emptyPage, want) {
			t.Errorf("empty watch-later page missing %q", want)
		}
	}
	for _, banned := range []string{`data-watch-later-card="`, `data-watch-later-filename="`, "/static/favorites.js", "/static/cache.js"} {
		if strings.Contains(emptyPage, banned) {
			t.Errorf("empty watch-later page should not contain %q", banned)
		}
	}
	if got := watchLaterCardOrderForTest(t, emptyPage); len(got) != 0 {
		t.Errorf("empty watch-later page cards = %v, want none", got)
	}
	if !tagHasHiddenForTest(t, emptyPage, "watchLaterGrid") {
		t.Error("watchLaterGrid should be hidden when the list is empty")
	}
	if tagHasHiddenForTest(t, emptyPage, "watchLaterEmptyState") {
		t.Error("watchLaterEmptyState should be visible when the list is empty")
	}

	// Alice saves pub1, her own unpublished preview and pub2, with a repeat save
	// to prove idempotency. Non-ready videos return 409 for their owner and 404
	// for other viewers; missing videos always return 404.
	for _, filename := range []string{"pub1", "hidden", "pub2", "pub1"} {
		status, body := setWatchLaterForTest(t, env, alice, filename, true)
		if status != http.StatusOK || body.Filename != filename || !body.WatchLater || body.Error != "" {
			t.Fatalf("alice save %s = %d %+v", filename, status, body)
		}
	}
	status, body := setWatchLaterForTest(t, env, alice, "proc", true)
	if status != http.StatusConflict || body.Error != testErrWatchLaterNotReady {
		t.Fatalf("alice save proc = %d error=%q, want 409 %q", status, body.Error, testErrWatchLaterNotReady)
	}
	status, body = watchLaterStateForTest(t, env, alice, "proc")
	if status != http.StatusConflict || body.Error != testErrWatchLaterNotReady {
		t.Fatalf("alice state proc = %d error=%q, want 409 %q", status, body.Error, testErrWatchLaterNotReady)
	}
	// Bob owns the failed upload, so he sees 409; Alice cannot see it at all.
	status, body = setWatchLaterForTest(t, env, bob, "failed", true)
	if status != http.StatusConflict || body.Error != testErrWatchLaterNotReady {
		t.Fatalf("bob save failed = %d error=%q, want 409 %q", status, body.Error, testErrWatchLaterNotReady)
	}
	status, body = setWatchLaterForTest(t, env, alice, "failed", true)
	if status != http.StatusNotFound || body.Error != testErrVideoNotFound {
		t.Fatalf("alice save failed = %d error=%q, want 404", status, body.Error)
	}
	if status, body := setWatchLaterForTest(t, env, alice, "missing", true); status != http.StatusNotFound || body.Error != testErrVideoNotFound {
		t.Fatalf("alice save missing = %d error=%q, want 404", status, body.Error)
	}
	for _, tc := range []struct{ filename string }{
		{"hidden"}, {"proc"}, {"missing"},
	} {
		status, body := setWatchLaterForTest(t, env, bob, tc.filename, true)
		if status != http.StatusNotFound || body.Error != testErrVideoNotFound {
			t.Fatalf("bob save %s = %d error=%q, want 404", tc.filename, status, body.Error)
		}
	}
	status, state = watchLaterStateForTest(t, env, alice, "pub1")
	if status != http.StatusOK || state.Filename != "pub1" || !state.WatchLater {
		t.Fatalf("alice state pub1 after saves = %d %+v", status, state)
	}
	status, names, count = watchLaterListForTest(t, env, alice)
	if status != http.StatusOK || count != 3 || strings.Join(names, ",") != "pub2,hidden,pub1" {
		t.Fatalf("alice watch later = %d %v count=%d, want pub2,hidden,pub1", status, names, count)
	}

	// The populated page lists newest saves first, keeps the owner's unpublished
	// preview, and never renders processing/failed/missing rows.
	resp, page := env.request(t, alice, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /watch-later = %d", resp.StatusCode)
	}
	if got := watchLaterCardOrderForTest(t, page); strings.Join(got, ",") != "pub2,hidden,pub1" {
		t.Fatalf("watch later card order = %v, want pub2,hidden,pub1", got)
	}
	for _, want := range []string{
		"Bob Public", "Alice Draft", "Public One", "Unpublished preview",
		`id="watchLaterCount">3 saved<`, `/static/watch-later.js`,
		`<span data-favorite-count-text="pub2">Favorited by 2</span>`,
		`<span data-favorite-count-text="pub1">Favorited by 0</span>`,
		`<span data-favorite-count-text="hidden">Favorited by 0</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("watch-later page missing %q", want)
		}
	}
	// The page reuses the favorites compact horizontal rows (same container,
	// thumbnail, title/meta and action classes) instead of the old big-card grid.
	for _, want := range []string{
		`class="favorites-list" id="watchLaterGrid"`,
		`class="cache-entry favorite-entry watch-later-entry" data-watch-later-card="pub2"`,
		`class="cache-entry-thumb favorite-entry-thumb"`,
		`class="cache-entry-title favorite-title"`,
		`class="favorite-meta"`,
		`class="cache-entry-actions favorite-entry-actions"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("watch-later page missing favorites-row markup %q", want)
		}
	}
	for _, banned := range []string{
		`class="favorites-grid"`, `class="favorite-card"`, `class="favorite-cover"`,
		`class="favorite-body"`, `class="favorite-actions"`, `data-favorite-card=`,
	} {
		if strings.Contains(page, banned) {
			t.Errorf("watch-later page should not use the old grid-card markup %q", banned)
		}
	}
	if tagHasHiddenForTest(t, page, "watchLaterGrid") {
		t.Error("watchLaterGrid should be visible with saved videos")
	}
	if !tagHasHiddenForTest(t, page, "watchLaterEmptyState") {
		t.Error("watchLaterEmptyState should be hidden with saved videos")
	}
	for _, banned := range []string{`data-watch-later-card="proc"`, `data-watch-later-card="failed"`, `data-watch-later-card="missing"`, "/static/favorites.js", "/static/cache.js"} {
		if strings.Contains(page, banned) {
			t.Errorf("watch-later page should not contain %q", banned)
		}
	}
	if got := strings.Count(page, `<span data-watch-later-label>Remove</span>`); got != 3 {
		t.Errorf("remove labels = %d, want 3", got)
	}
	for _, filename := range []string{"pub2", "hidden", "pub1"} {
		tag := indexWatchLaterButtonTagForTest(t, page, filename)
		if class := tagAttrForTest(t, tag, "class"); !strings.Contains(class, "watch-later-toggle") || !strings.Contains(class, "is-active") {
			t.Errorf("remove button for %s class = %q, want watch-later-toggle is-active", filename, class)
		}
		if tagAttrForTest(t, tag, "data-watch-later-remove") != "true" || tagAttrForTest(t, tag, "aria-pressed") != "true" {
			t.Errorf("remove button for %s should be marked active: %q", filename, tag)
		}
	}
	pub2Button := indexWatchLaterButtonTagForTest(t, page, "pub2")
	if got := tagAttrForTest(t, pub2Button, "aria-label"); got != "Remove Bob Public from Watch later" {
		t.Errorf("pub2 remove aria-label = %q", got)
	}

	// Chinese page localizes headings, counts, labels and remove aria text.
	setClientLangForTest(t, env, alice, "zh")
	resp, zhPage := env.request(t, alice, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice zh /watch-later = %d", resp.StatusCode)
	}
	for _, want := range []string{
		"稍后再看", "稍后再看的视频", "3 个", "移除", "2 人收藏", "还没有稍后再看的视频",
		`aria-label="将 Bob Public 从稍后再看移除"`,
	} {
		if !strings.Contains(zhPage, want) {
			t.Errorf("zh watch-later page missing %q", want)
		}
	}
	setClientLangForTest(t, env, alice, "en")

	// Bob's list is independent: Alice's saves do not show up for him, and his
	// own saves use his own ordering.
	status, state = watchLaterStateForTest(t, env, bob, "pub1")
	if status != http.StatusOK || state.WatchLater {
		t.Fatalf("bob state pub1 before saving = %d %+v", status, state)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 0 || names == nil || len(names) != 0 {
		t.Fatalf("bob initial watch later = %d %v count=%d", status, names, count)
	}
	for _, filename := range []string{"pub1", "pub2"} {
		status, body := setWatchLaterForTest(t, env, bob, filename, true)
		if status != http.StatusOK || !body.WatchLater {
			t.Fatalf("bob save %s = %d %+v", filename, status, body)
		}
	}
	status, names, count = watchLaterListForTest(t, env, bob)
	if status != http.StatusOK || count != 2 || strings.Join(names, ",") != "pub2,pub1" {
		t.Fatalf("bob watch later = %d %v count=%d, want pub2,pub1", status, names, count)
	}
	status, state = watchLaterStateForTest(t, env, bob, "pub1")
	if status != http.StatusOK || !state.WatchLater {
		t.Fatalf("bob state pub1 = %d %+v", status, state)
	}
	resp, bobPage := env.request(t, bob, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bob /watch-later = %d", resp.StatusCode)
	}
	if got := watchLaterCardOrderForTest(t, bobPage); strings.Join(got, ",") != "pub2,pub1" {
		t.Fatalf("bob watch later cards = %v, want pub2,pub1", got)
	}
	if strings.Contains(bobPage, `data-watch-later-card="hidden"`) || strings.Contains(bobPage, `data-watch-later-card="proc"`) {
		t.Error("bob page must not contain Alice's hidden/processing videos")
	}
	if !strings.Contains(bobPage, `id="watchLaterCount">2 saved<`) {
		t.Error("bob page should show 2 saved")
	}

	// Strict JSON validation on POST: unknown fields, null, wrong types,
	// malformed/trailing bodies, wrong media types and cross-origin requests are
	// all rejected without changing Alice's pub1 state.
	validBody := `{"watchLater":true}`
	for _, tc := range []struct {
		name       string
		body       string
		headers    map[string]string
		wantStatus int
		wantError  string
	}{
		{"missing field", `{}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"null field", `{"watchLater":null}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"wrong type", `{"watchLater":"yes"}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"unknown field", `{"watchLater":true,"extra":1}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"malformed", `{`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"trailing payload", `{"watchLater":true}{"watchLater":false}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"not json", validBody, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType, testErrInvalidRequest},
		{"missing content type", validBody, map[string]string{}, http.StatusUnsupportedMediaType, testErrInvalidRequest},
		{"cross origin", validBody, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden, testErrInvalidRequest},
		{"cross origin not json", `not json`, map[string]string{"Content-Type": "text/plain", "Origin": "http://evil.example"}, http.StatusForbidden, testErrInvalidRequest},
	} {
		t.Run("watch later validation "+tc.name, func(t *testing.T) {
			resp, raw := env.request(t, alice, http.MethodPost, "/api/videos/pub1/watch-later", tc.body, tc.headers)
			requireJSONErrorForTest(t, raw, resp.StatusCode, tc.wantStatus, tc.wantError)
		})
	}
	if status, state := watchLaterStateForTest(t, env, alice, "pub1"); status != http.StatusOK || !state.WatchLater {
		t.Fatalf("invalid writes must not change state: %d %+v", status, state)
	}
	// A matching Origin and a charset content type are accepted.
	resp, raw := env.request(t, alice, http.MethodPost, "/api/videos/pub1/watch-later", validBody, map[string]string{
		"Content-Type": "application/json; charset=utf-8", "Origin": env.server.URL,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin watch later = %d %s", resp.StatusCode, raw)
	}
	var sameOrigin watchLaterMutationResponseTest
	decodeTestJSON(t, raw, "same-origin watch later", &sameOrigin)
	if sameOrigin.Filename != "pub1" || !sameOrigin.WatchLater || sameOrigin.Error != "" {
		t.Fatalf("same-origin watch later response = %+v", sameOrigin)
	}

	// Removing is idempotent and only affects Alice; Bob keeps his rows.
	for i := 0; i < 2; i++ {
		status, body := setWatchLaterForTest(t, env, alice, "pub1", false)
		if status != http.StatusOK || body.Filename != "pub1" || body.WatchLater || body.Error != "" {
			t.Fatalf("alice remove pub1 #%d = %d %+v", i+1, status, body)
		}
	}
	status, state = watchLaterStateForTest(t, env, alice, "pub1")
	if status != http.StatusOK || state.WatchLater {
		t.Fatalf("alice state pub1 after remove = %d %+v", status, state)
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 2 || strings.Join(names, ",") != "pub2,hidden" {
		t.Fatalf("alice watch later after remove = %d %v count=%d", status, names, count)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 2 || strings.Join(names, ",") != "pub2,pub1" {
		t.Fatalf("bob watch later changed by alice's remove: %d %v count=%d", status, names, count)
	}
	if status, state := watchLaterStateForTest(t, env, bob, "pub1"); status != http.StatusOK || !state.WatchLater {
		t.Fatalf("bob state pub1 after alice's remove = %d %+v", status, state)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, `id="watchLaterCount">2 saved<`) || strings.Contains(page, `data-watch-later-card="pub1"`) {
		t.Fatalf("alice page after remove should show 2 saved without pub1 (status %d)", resp.StatusCode)
	}

	// Methods that are not registered are 405.
	for _, tc := range []struct{ method, path string }{
		{http.MethodDelete, "/api/videos/pub2/watch-later"},
		{http.MethodPut, "/api/videos/pub2/watch-later"},
		{http.MethodPost, "/api/watch-later"},
		{http.MethodPut, "/api/watch-later"},
		{http.MethodDelete, "/api/watch-later"},
	} {
		resp, _ := env.request(t, alice, tc.method, tc.path, "", nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s = %d, want 405", tc.method, tc.path, resp.StatusCode)
		}
	}

	// Re-add pub1, then unpublish it: Bob loses visibility of the public video
	// (404 + dropped from list/page) while Alice, its owner, keeps her preview.
	status, body = setWatchLaterForTest(t, env, alice, "pub1", true)
	if status != http.StatusOK || !body.WatchLater {
		t.Fatalf("alice re-add pub1 = %d %+v", status, body)
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 3 || strings.Join(names, ",") != "pub1,pub2,hidden" {
		t.Fatalf("alice watch later after re-add = %d %v count=%d, want pub1,pub2,hidden", status, names, count)
	}
	if err := store.SetPublished("pub1", false); err != nil {
		t.Fatal(err)
	}
	status, state = watchLaterStateForTest(t, env, bob, "pub1")
	if status != http.StatusNotFound || state.Error != testErrVideoNotFound {
		t.Fatalf("bob state pub1 after unpublish = %d %+v, want 404", status, state)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 1 || strings.Join(names, ",") != "pub2" {
		t.Fatalf("bob watch later after unpublish = %d %v count=%d, want pub2", status, names, count)
	}
	resp, bobPage = env.request(t, bob, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(bobPage, `data-watch-later-card="pub1"`) || !strings.Contains(bobPage, `id="watchLaterCount">1 saved<`) {
		t.Fatalf("bob page should drop unpublished pub1 (status %d)", resp.StatusCode)
	}
	status, state = watchLaterStateForTest(t, env, alice, "pub1")
	if status != http.StatusOK || !state.WatchLater {
		t.Fatalf("owner state pub1 after unpublish = %d %+v", status, state)
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 3 || strings.Join(names, ",") != "pub1,pub2,hidden" {
		t.Fatalf("owner watch later after unpublish = %d %v count=%d, want pub1,pub2,hidden", status, names, count)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, `data-watch-later-card="pub1"`) || !strings.Contains(page, `id="watchLaterCount">3 saved<`) {
		t.Fatalf("owner page should keep unpublished pub1 (status %d)", resp.StatusCode)
	}

	// Deleting pub1 as its owner clears watch-later rows for every user. The
	// upload row is then re-inserted with the same filename to prove rows were
	// deleted rather than merely hidden by the missing upload.
	resp, _ = env.request(t, alice, http.MethodPost, "/delete", url.Values{"filename": {"pub1"}}.Encode(),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("delete pub1 = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 2 || strings.Join(names, ",") != "pub2,hidden" {
		t.Fatalf("alice watch later after delete = %d %v count=%d, want pub2,hidden", status, names, count)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 1 || strings.Join(names, ",") != "pub2" {
		t.Fatalf("bob watch later after delete = %d %v count=%d, want pub2", status, names, count)
	}
	if status, state := watchLaterStateForTest(t, env, bob, "pub1"); status != http.StatusNotFound {
		t.Fatalf("bob state deleted pub1 = %d %+v, want 404", status, state)
	}
	if err := store.InsertUpload(&store.Upload{
		Filename: "pub1", Title: "Restored Public One", Username: "alice",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
	}); err != nil {
		t.Fatalf("re-insert pub1: %v", err)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 1 || strings.Contains(strings.Join(names, ","), "pub1") {
		t.Fatalf("bob watch later should not resurrect deleted pub1 rows: %d %v count=%d", status, names, count)
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 2 || strings.Contains(strings.Join(names, ","), "pub1") {
		t.Fatalf("alice watch later should not resurrect deleted pub1 rows: %d %v count=%d", status, names, count)
	}
	if status, state := watchLaterStateForTest(t, env, bob, "pub1"); status != http.StatusOK || state.WatchLater {
		t.Fatalf("restored pub1 should start unsaved for bob: %d %+v", status, state)
	}
	store.DeleteUpload("pub1")

	// Removing the remaining items updates counts and returns each empty list
	// to its empty state.
	status, body = setWatchLaterForTest(t, env, alice, "pub2", false)
	if status != http.StatusOK || body.WatchLater {
		t.Fatalf("alice remove pub2 = %d %+v", status, body)
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 1 || strings.Join(names, ",") != "hidden" {
		t.Fatalf("alice watch later after removing pub2 = %d %v count=%d, want hidden", status, names, count)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, `id="watchLaterCount">1 saved<`) || strings.Contains(page, `data-watch-later-card="pub2"`) || !strings.Contains(page, `data-watch-later-card="hidden"`) {
		t.Fatalf("alice page after removing pub2 should show only hidden (status %d)", resp.StatusCode)
	}
	// Bob still has pub2 in his own list even after Alice removed hers.
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 1 || strings.Join(names, ",") != "pub2" {
		t.Fatalf("bob watch later should keep pub2: %d %v count=%d", status, names, count)
	}
	status, body = setWatchLaterForTest(t, env, bob, "pub2", false)
	if status != http.StatusOK || body.WatchLater {
		t.Fatalf("bob remove pub2 = %d %+v", status, body)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 0 || names == nil || len(names) != 0 {
		t.Fatalf("bob watch later should be empty: %d %v count=%d", status, names, count)
	}
	resp, bobPage = env.request(t, bob, http.MethodGet, "/watch-later", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bob empty /watch-later = %d", resp.StatusCode)
	}
	if !strings.Contains(bobPage, `id="watchLaterCount">0 saved<`) || !strings.Contains(bobPage, "Nothing saved for later") {
		t.Error("bob empty page should show the zero count and empty title")
	}
	if !tagHasHiddenForTest(t, bobPage, "watchLaterGrid") || tagHasHiddenForTest(t, bobPage, "watchLaterEmptyState") {
		t.Error("bob empty page should hide the grid and show the empty state")
	}
	if got := watchLaterCardOrderForTest(t, bobPage); len(got) != 0 {
		t.Errorf("bob empty page cards = %v, want none", got)
	}
}
