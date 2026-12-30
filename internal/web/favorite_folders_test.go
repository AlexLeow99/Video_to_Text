package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"summavox/internal/store"
)

// English error copy returned by the favorites folder APIs (see i18n.go).
const (
	testErrInvalidRequest    = "Invalid request. Refresh the page and try again."
	testErrPleaseLogin       = "Please log in first."
	testErrFolderNotFound    = "That favorites folder no longer exists."
	testErrFolderDefaultLock = "The default folder cannot be renamed or deleted."
	testErrFolderLimit       = "You can have at most 20 folders."
	testErrFolderInvalidName = "Folder names must be 1–30 characters."
	testErrFolderExists      = "A folder with that name already exists."
	testErrFavoriteNotReady  = "Favorites are available once processing finishes."
	testErrVideoNotFound     = "Video not found."
	testErrFavoriteFolderZh  = "收藏夹不存在或已被删除。"
	testErrDefaultFolderZh   = "默认收藏夹"
)

func TestFavoriteFoldersAPIGuestAuthAndStrictJSON(t *testing.T) {
	env := newFavoritesTestEnv(t)
	alice := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")

	// Guests are rejected by every folder endpoint before body validation; even
	// malformed JSON gets 401 rather than leaking request parsing behaviour.
	for _, tc := range []struct{ method, path, body, contentType string }{
		{http.MethodGet, "/api/favorite-folders", "", ""},
		{http.MethodPost, "/api/favorite-folders", `{"name":"Guest"}`, "application/json"},
		{http.MethodPost, "/api/favorite-folders", `{`, "application/json"},
		{http.MethodPost, "/api/favorite-folders/1/rename", `{"name":"Guest"}`, "application/json"},
		{http.MethodPost, "/api/favorite-folders/1/rename", `{"name":"Guest"}`, "text/plain"},
		{http.MethodPost, "/api/favorite-folders/1/delete", "", ""},
		{http.MethodPost, "/api/favorite-folders/1/delete", `{"folder_id":1}`, "application/json"},
	} {
		headers := map[string]string{}
		if tc.contentType != "" {
			headers["Content-Type"] = tc.contentType
		}
		resp, raw := env.request(t, guest, tc.method, tc.path, tc.body, headers)
		requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusUnauthorized, testErrPleaseLogin)
	}

	// The default folder is lazily created by the list endpoint.
	status, payload := favoriteFoldersAPIGet(t, env, alice)
	if status != http.StatusOK || payload.Error != "" {
		t.Fatalf("alice list = %d error=%q", status, payload.Error)
	}
	if len(payload.Folders) != 1 || payload.DefaultID <= 0 {
		t.Fatalf("alice initial folders = %+v", payload)
	}
	defaultFolder := payload.Folders[0]
	if defaultFolder.ID != payload.DefaultID || !defaultFolder.IsDefault || defaultFolder.Name != "Default favorites" {
		t.Fatalf("unexpected default folder payload: %+v", payload)
	}
	if payload.Folder.ID != 0 || payload.Folder.Name != "" || payload.Folder.IsDefault {
		t.Fatalf("list response should not contain a created folder: %+v", payload.Folder)
	}

	// A valid create returns the new folder and the refreshed folder list.
	status, created := favoriteFoldersAPIPost(t, env, alice, "/api/favorite-folders", `{"name":"Study"}`, jsonHeaderForTest())
	if status != http.StatusOK || created.Error != "" {
		t.Fatalf("create Study = %d error=%q", status, created.Error)
	}
	study := created.Folder
	if study.ID <= 0 || study.IsDefault || study.Name != "Study" {
		t.Fatalf("created folder payload = %+v", study)
	}
	if created.DefaultID != defaultFolder.ID || len(created.Folders) != 2 {
		t.Fatalf("create response folders = %+v", created)
	}
	if created.Folders[0].ID != defaultFolder.ID || !created.Folders[0].IsDefault || created.Folders[1].ID != study.ID {
		t.Fatalf("create response should list default first then the new folder: %+v", created.Folders)
	}

	assertCreateError := func(body string, headers map[string]string, wantStatus int, wantError string) {
		t.Helper()
		resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders", body, headers)
		requireJSONErrorForTest(t, raw, resp.StatusCode, wantStatus, wantError)
	}
	// Strict JSON: unknown fields, wrong types, malformed payloads and trailing
	// data are all rejected with the generic invalid-request message.
	assertCreateError(`{"name":"Bad","extra":1}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest)
	assertCreateError(`{"name":123}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest)
	assertCreateError(`{`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest)
	assertCreateError(`{"name":"Bad"}{"name":"Other"}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest)
	assertCreateError(`{"name":null}`, jsonHeaderForTest(), http.StatusBadRequest, testErrFolderInvalidName)
	// Missing/blank names pass JSON validation but fail folder-name validation.
	assertCreateError(`{}`, jsonHeaderForTest(), http.StatusBadRequest, testErrFolderInvalidName)
	assertCreateError(`{"name":""}`, jsonHeaderForTest(), http.StatusBadRequest, testErrFolderInvalidName)
	assertCreateError(`{"name":"   \t "}`, jsonHeaderForTest(), http.StatusBadRequest, testErrFolderInvalidName)
	// Same-origin is checked before the content type.
	assertCreateError(`{"name":"Bad"}`, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden, testErrInvalidRequest)
	assertCreateError(`not json`, map[string]string{"Content-Type": "text/plain", "Origin": "http://evil.example"}, http.StatusForbidden, testErrInvalidRequest)
	assertCreateError(`{"name":"Bad"}`, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType, testErrInvalidRequest)
	assertCreateError(`{"name":"Bad"}`, map[string]string{}, http.StatusUnsupportedMediaType, testErrInvalidRequest)
	// No failed attempt above may have created a folder.
	if _, folders := favoriteFoldersAPIGet(t, env, alice); len(folders.Folders) != 2 {
		t.Fatalf("failed create attempts changed folders: %+v", folders.Folders)
	}

	// A matching Origin passes the same-origin check, and the application/json
	// media type accepts a charset parameter.
	resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders", `{"name":"Same Origin"}`, map[string]string{
		"Content-Type": "application/json", "Origin": env.server.URL,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin create = %d %s", resp.StatusCode, raw)
	}
	var sameOrigin favoriteFoldersResponseTest
	decodeTestJSON(t, raw, "same-origin create", &sameOrigin)
	if sameOrigin.Folder.Name != "Same Origin" || sameOrigin.Folder.ID <= 0 || len(sameOrigin.Folders) != 3 {
		t.Fatalf("same-origin create payload = %+v", sameOrigin)
	}
	status, created = favoriteFoldersAPIPost(t, env, alice, "/api/favorite-folders", `{"name":"Charset"}`, map[string]string{
		"Content-Type": "application/json; charset=utf-8",
	})
	if status != http.StatusOK || created.Folder.Name != "Charset" {
		t.Fatalf("charset create = %d %+v", status, created)
	}
	// A cross-origin Origin with the wrong scheme is still rejected.
	assertCreateError(`{"name":"Bad"}`, map[string]string{"Content-Type": "application/json", "Origin": "ftp://" + strings.TrimPrefix(env.server.URL, "http://")}, http.StatusForbidden, testErrInvalidRequest)

	// Rename uses the same strict JSON and same-origin rules.
	renamePath := "/api/favorite-folders/" + fmt.Sprint(study.ID) + "/rename"
	for _, tc := range []struct {
		name       string
		body       string
		headers    map[string]string
		wantStatus int
		wantError  string
	}{
		{"unknown field", `{"name":"Okay","extra":1}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"malformed", `{`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"trailing payload", `{"name":"Okay"}{"name":"Again"}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"wrong type", `{"name":42}`, jsonHeaderForTest(), http.StatusBadRequest, testErrInvalidRequest},
		{"cross origin", `{"name":"Okay"}`, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden, testErrInvalidRequest},
		{"not json", `{"name":"Okay"}`, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType, testErrInvalidRequest},
		{"missing content type", `{"name":"Okay"}`, map[string]string{}, http.StatusUnsupportedMediaType, testErrInvalidRequest},
	} {
		t.Run("rename "+tc.name, func(t *testing.T) {
			resp, raw := env.request(t, alice, http.MethodPost, renamePath, tc.body, tc.headers)
			requireJSONErrorForTest(t, raw, resp.StatusCode, tc.wantStatus, tc.wantError)
		})
	}
	// Invalid folder ids in the path are rejected before the body is touched.
	for _, id := range []string{"abc", "0", "-1", "1.5"} {
		resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders/"+id+"/rename", `{"name":"Valid"}`, jsonHeaderForTest())
		requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusBadRequest, testErrInvalidRequest)
		resp, raw = env.request(t, alice, http.MethodPost, "/api/favorite-folders/"+id+"/delete", "", nil)
		requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusBadRequest, testErrInvalidRequest)
	}

	// Wrong HTTP methods are served as 405 by the router and must not mutate.
	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/api/favorite-folders"},
		{http.MethodDelete, "/api/favorite-folders"},
		{http.MethodGet, renamePath},
		{http.MethodGet, "/api/favorite-folders/" + fmt.Sprint(study.ID) + "/delete"},
		{http.MethodPatch, "/api/favorite-folders/" + fmt.Sprint(study.ID) + "/delete"},
		{http.MethodPut, renamePath},
	} {
		resp, _ := env.request(t, alice, tc.method, tc.path, "", nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s = %d, want 405", tc.method, tc.path, resp.StatusCode)
		}
	}
	if _, folders := favoriteFoldersAPIGet(t, env, alice); len(folders.Folders) != 4 {
		t.Fatalf("wrong-method requests changed folders: %+v", folders.Folders)
	}

	// Delete is same-origin checked and needs no JSON body.
	disposable := createFavoriteFolderForTest(t, env, alice, "Disposable")
	deletePath := "/api/favorite-folders/" + fmt.Sprint(disposable.ID) + "/delete"
	resp, raw = env.request(t, alice, http.MethodPost, deletePath, "", map[string]string{"Origin": "http://evil.example"})
	requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusForbidden, testErrInvalidRequest)
	if _, folders := favoriteFoldersAPIGet(t, env, alice); len(folders.Folders) != 5 {
		t.Fatalf("cross-origin delete should not remove the folder: %+v", folders.Folders)
	}
	resp, raw = env.request(t, alice, http.MethodPost, deletePath, "", map[string]string{"Origin": env.server.URL})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin delete = %d %s", resp.StatusCode, raw)
	}
	var afterDelete favoriteFoldersResponseTest
	decodeTestJSON(t, raw, "delete", &afterDelete)
	if afterDelete.Error != "" || len(afterDelete.Folders) != 4 || afterDelete.DefaultID != defaultFolder.ID {
		t.Fatalf("delete payload = %+v", afterDelete)
	}
	for _, folder := range afterDelete.Folders {
		if folder.ID == disposable.ID || folder.Name == "Disposable" {
			t.Fatalf("deleted folder still present: %+v", afterDelete.Folders)
		}
	}
	// Deleting an unknown folder or the default folder reports specific errors.
	resp, raw = env.request(t, alice, http.MethodPost, "/api/favorite-folders/999999/delete", "", nil)
	requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusNotFound, testErrFolderNotFound)
	resp, raw = env.request(t, alice, http.MethodPost, "/api/favorite-folders/"+fmt.Sprint(defaultFolder.ID)+"/delete", "", nil)
	requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusBadRequest, testErrFolderDefaultLock)
}

func TestFavoriteFoldersAPICreateRenameDeleteRules(t *testing.T) {
	env := newFavoritesTestEnv(t)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	aliceFolders := func() []favoriteFolderJSONTest {
		t.Helper()
		status, payload := favoriteFoldersAPIGet(t, env, alice)
		if status != http.StatusOK {
			t.Fatalf("alice folder list = %d (%s)", status, payload.Error)
		}
		return payload.Folders
	}

	// Duplicate names (case-insensitive and trimmed) and the reserved default
	// name are rejected with 409 and a specific message.
	for _, name := range []string{"study", "  STUDY  ", "Music", "默认收藏夹"} {
		body, _ := json.Marshal(map[string]string{"name": name})
		resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders", string(body), jsonHeaderForTest())
		requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusConflict, testErrFolderExists)
	}
	if folders := aliceFolders(); len(folders) != 3 {
		t.Fatalf("duplicate creates must not add folders: %+v", folders)
	}

	// Empty, whitespace-only, control-character and over-long names are rejected
	// with the folder-name error, both on create and on rename.
	invalidNames := []string{
		"", "   ", "bad\x00name", "line\nbreak", "del\x7fname", "bell\x07name",
		strings.Repeat("a", 31), strings.Repeat("藏", 31),
	}
	for _, name := range invalidNames {
		body, _ := json.Marshal(map[string]string{"name": name})
		resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders", string(body), jsonHeaderForTest())
		requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusBadRequest, testErrFolderInvalidName)

		status, payload := renameFavoriteFolderForTest(t, env, alice, music.ID, name)
		if status != http.StatusBadRequest || payload.Error != testErrFolderInvalidName {
			t.Fatalf("rename to %q = %d error=%q, want 400 %q", name, status, payload.Error, testErrFolderInvalidName)
		}
	}
	if folders := aliceFolders(); len(folders) != 3 {
		t.Fatalf("invalid names must not add folders: %+v", folders)
	}
	// Boundary names of exactly 30 runes are accepted, measured in runes (not
	// bytes) after trimming surrounding whitespace.
	bobBoundary := createFavoriteFolderForTest(t, env, bob, "  "+strings.Repeat("a", 30)+"  ")
	if bobBoundary.Name != strings.Repeat("a", 30) {
		t.Fatalf("30-rune ASCII name stored as %q", bobBoundary.Name)
	}

	// Rename trims the new name and returns the refreshed list.
	status, payload := renameFavoriteFolderForTest(t, env, alice, study.ID, "  Study Notes  ")
	if status != http.StatusOK || payload.Error != "" {
		t.Fatalf("rename Study = %d error=%q", status, payload.Error)
	}
	if payload.DefaultID != aliceDefault || len(payload.Folders) != 3 {
		t.Fatalf("rename response = %+v", payload)
	}
	if payload.Folders[0].ID != aliceDefault || !payload.Folders[0].IsDefault {
		t.Fatalf("default folder must stay first after rename: %+v", payload.Folders)
	}
	foundRenamed := false
	for _, folder := range payload.Folders {
		if folder.ID == study.ID {
			foundRenamed = folder.Name == "Study Notes" && !folder.IsDefault
		}
	}
	if !foundRenamed {
		t.Fatalf("rename did not persist Study Notes: %+v", payload.Folders)
	}

	// Rename errors: default folder, duplicate name, unknown id.
	status, payload = renameFavoriteFolderForTest(t, env, alice, aliceDefault, "Nope")
	if status != http.StatusBadRequest || payload.Error != testErrFolderDefaultLock {
		t.Fatalf("rename default = %d error=%q", status, payload.Error)
	}
	status, payload = renameFavoriteFolderForTest(t, env, alice, music.ID, "study notes")
	if status != http.StatusConflict || payload.Error != testErrFolderExists {
		t.Fatalf("rename duplicate = %d error=%q", status, payload.Error)
	}
	status, payload = renameFavoriteFolderForTest(t, env, alice, 999999, "Whatever")
	if status != http.StatusNotFound || payload.Error != testErrFolderNotFound {
		t.Fatalf("rename unknown = %d error=%q", status, payload.Error)
	}
	if folders := aliceFolders(); len(folders) != 3 {
		t.Fatalf("failed renames changed folders: %+v", folders)
	}
	for _, folder := range aliceFolders() {
		if folder.ID == music.ID && folder.Name != "Music" {
			t.Fatalf("failed renames changed Music to %q", folder.Name)
		}
	}

	// Folders are private to their owner.
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Folder")
	status, payload = renameFavoriteFolderForTest(t, env, alice, bobFolder.ID, "Hijacked")
	if status != http.StatusNotFound || payload.Error != testErrFolderNotFound {
		t.Fatalf("alice rename bob folder = %d error=%q", status, payload.Error)
	}
	status, payload = deleteFavoriteFolderForTest(t, env, alice, bobFolder.ID)
	if status != http.StatusNotFound || payload.Error != testErrFolderNotFound {
		t.Fatalf("alice delete bob folder = %d error=%q", status, payload.Error)
	}
	status, payload = renameFavoriteFolderForTest(t, env, bob, study.ID, "Hijacked")
	if status != http.StatusNotFound || payload.Error != testErrFolderNotFound {
		t.Fatalf("bob rename alice folder = %d error=%q", status, payload.Error)
	}
	status, payload = deleteFavoriteFolderForTest(t, env, bob, study.ID)
	if status != http.StatusNotFound || payload.Error != testErrFolderNotFound {
		t.Fatalf("bob delete alice folder = %d error=%q", status, payload.Error)
	}
	if folders := aliceFolders(); len(folders) != 3 {
		t.Fatalf("foreign mutations changed alice folders: %+v", folders)
	}
	bobStatus, bobList := favoriteFoldersAPIGet(t, env, bob)
	if bobStatus != http.StatusOK || len(bobList.Folders) != 3 {
		t.Fatalf("bob folders = %+v", bobList.Folders)
	}
	for _, folder := range bobList.Folders {
		if folder.ID == bobFolder.ID && folder.Name != "Bob Folder" {
			t.Fatalf("bob folder was renamed to %q", folder.Name)
		}
	}

	// The default folder cannot be deleted, and unknown ids return 404.
	status, payload = deleteFavoriteFolderForTest(t, env, alice, aliceDefault)
	if status != http.StatusBadRequest || payload.Error != testErrFolderDefaultLock {
		t.Fatalf("delete default = %d error=%q", status, payload.Error)
	}
	status, payload = deleteFavoriteFolderForTest(t, env, alice, 999999)
	if status != http.StatusNotFound || payload.Error != testErrFolderNotFound {
		t.Fatalf("delete unknown = %d error=%q", status, payload.Error)
	}

	// Bob can delete his own custom folder; the default remains.
	status, payload = deleteFavoriteFolderForTest(t, env, bob, bobFolder.ID)
	if status != http.StatusOK || payload.Error != "" {
		t.Fatalf("bob delete own folder = %d error=%q", status, payload.Error)
	}
	if len(payload.Folders) != 2 || payload.Folders[0].ID != bobList.DefaultID || !payload.Folders[0].IsDefault {
		t.Fatalf("bob folders after delete = %+v", payload.Folders)
	}
	for _, folder := range payload.Folders {
		if folder.ID == bobFolder.ID || folder.Name == "Bob Folder" {
			t.Fatalf("bob deleted folder still listed: %+v", payload.Folders)
		}
	}

	// Folder cap: the default counts toward the 20-folder limit, so 19 custom
	// folders are allowed and the 20th custom folder fails with 409.
	limit := env.newClient(t)
	env.register(t, limit, "limituser")
	limitDefault := defaultFolderIDForTest(t, env, limit)
	for i := 1; i < store.MaxFavoriteFolders; i++ {
		createFavoriteFolderForTest(t, env, limit, fmt.Sprintf("limit-%02d", i))
	}
	_, before := favoriteFoldersAPIGet(t, env, limit)
	if len(before.Folders) != store.MaxFavoriteFolders || before.DefaultID != limitDefault {
		t.Fatalf("limituser folders = %d (default %d), want %d", len(before.Folders), before.DefaultID, store.MaxFavoriteFolders)
	}
	body, _ := json.Marshal(map[string]string{"name": "limit-overflow"})
	resp, raw := env.request(t, limit, http.MethodPost, "/api/favorite-folders", string(body), jsonHeaderForTest())
	requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusConflict, testErrFolderLimit)
	if _, after := favoriteFoldersAPIGet(t, env, limit); len(after.Folders) != store.MaxFavoriteFolders {
		t.Fatalf("limit rejection changed folder count: %d", len(after.Folders))
	}
	// The limit is per user; Bob is nowhere near it.
	createFavoriteFolderForTest(t, env, bob, "Unaffected")
	// Deleting a folder frees a slot for another create.
	var victim favoriteFolderJSONTest
	for _, folder := range before.Folders {
		if folder.Name == "limit-01" {
			victim = folder
		}
	}
	if victim.ID == 0 {
		t.Fatalf("could not find limit-01 in %+v", before.Folders)
	}
	status, payload = deleteFavoriteFolderForTest(t, env, limit, victim.ID)
	if status != http.StatusOK || payload.Error != "" {
		t.Fatalf("limituser delete = %d error=%q", status, payload.Error)
	}
	createFavoriteFolderForTest(t, env, limit, "limit-refill")
	if _, after := favoriteFoldersAPIGet(t, env, limit); len(after.Folders) != store.MaxFavoriteFolders {
		t.Fatalf("limituser folders after refill = %d, want %d", len(after.Folders), store.MaxFavoriteFolders)
	}
}

func TestFavoriteWithFoldersAndCrossUserCounts(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "Video One", "alice", true, true)
	seedFavoriteUpload(t, "v2", "Video Two", "bob", true, true)
	seedFavoriteUpload(t, "hidden", "Alice Draft", "alice", true, false)
	seedFavoriteUpload(t, "proc", "Alice Processing", "alice", false, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	carol := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")
	env.register(t, carol, "carol")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	bobDefault := defaultFolderIDForTest(t, env, bob)
	carolDefault := defaultFolderIDForTest(t, env, carol)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Stuff")

	checkMutation := func(t *testing.T, status int, body favoriteMutationResponseTest, want favoriteMutationResponseTest) {
		t.Helper()
		if status != http.StatusOK {
			t.Fatalf("status = %d error=%q, want 200", status, body.Error)
		}
		if body.Error != "" || body.Filename != want.Filename || body.Favorited != want.Favorited ||
			body.FolderID != want.FolderID || body.FolderName != want.FolderName || body.Count != want.Count {
			t.Fatalf("mutation response = %+v, want %+v", body, want)
		}
	}

	// Baseline state for a video nobody favorited yet.
	status, state := favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", Count: 0})

	// Favoriting with an explicit folder stores the favorite there and reports
	// the localized folder name and total distinct-user count.
	status, body := setFavoriteInFolderForTest(t, env, alice, "v1", true, &study.ID)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", Count: 1})
	status, state = favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", Count: 1})

	// Omitting folder_id uses the default folder for a new favorite.
	status, body = setFavoriteInFolderForTest(t, env, alice, "v2", true, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v2", Favorited: true, FolderID: aliceDefault, FolderName: "Default favorites", Count: 1})
	// The owner may favorite their own ready unpublished preview.
	status, body = setFavoriteInFolderForTest(t, env, alice, "hidden", true, &study.ID)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "hidden", Favorited: true, FolderID: study.ID, FolderName: "Study", Count: 1})

	// Non-ready videos are 409 for the owner; another user's unpublished video
	// and guests keep the existing 404/401 conventions.
	status, body = setFavoriteInFolderForTest(t, env, alice, "proc", true, &study.ID)
	if status != http.StatusConflict || body.Error != testErrFavoriteNotReady {
		t.Fatalf("favorite processing = %d error=%q, want 409 %q", status, body.Error, testErrFavoriteNotReady)
	}
	status, body = favoriteStateForTest(t, env, alice, "proc")
	if status != http.StatusConflict || body.Error != testErrFavoriteNotReady {
		t.Fatalf("state processing = %d error=%q, want 409 %q", status, body.Error, testErrFavoriteNotReady)
	}
	status, body = setFavoriteInFolderForTest(t, env, bob, "hidden", true, nil)
	if status != http.StatusNotFound || body.Error != testErrVideoNotFound {
		t.Fatalf("bob favorite hidden = %d error=%q, want 404", status, body.Error)
	}
	status, body = favoriteStateForTest(t, env, guest, "v1")
	if status != http.StatusUnauthorized || body.Error != testErrPleaseLogin {
		t.Fatalf("guest favorite state = %d error=%q, want 401", status, body.Error)
	}
	status, body = setFavoriteInFolderForTest(t, env, guest, "v1", true, nil)
	if status != http.StatusUnauthorized || body.Error != testErrPleaseLogin {
		t.Fatalf("guest favorite write = %d error=%q, want 401", status, body.Error)
	}

	// Moving the favorite between folders keeps one favorite row and a count of
	// one; an explicit default id moves it back to the default folder.
	status, body = setFavoriteInFolderForTest(t, env, alice, "v1", true, &music.ID)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", Count: 1})
	status, state = favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", Count: 1})

	// A repeated request without folder_id keeps the existing folder.
	status, body = setFavoriteInFolderForTest(t, env, alice, "v1", true, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", Count: 1})
	// Moving back to the default uses the actual default folder id.
	status, body = setFavoriteInFolderForTest(t, env, alice, "v1", true, &aliceDefault)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: aliceDefault, FolderName: "Default favorites", Count: 1})

	// Invalid folder ids and malformed payloads are 400 and never mutate state.
	rawFavorite := func(t *testing.T, method, filename, payload string, headers map[string]string) (int, string) {
		t.Helper()
		resp, raw := env.request(t, alice, method, "/api/videos/"+filename+"/favorite", payload, headers)
		return resp.StatusCode, raw
	}
	missingID := int64(876543)
	for _, tc := range []struct {
		name       string
		body       string
		header     map[string]string
		wantStatus int
	}{
		{"unknown folder", fmt.Sprintf(`{"favorited":true,"folder_id":%d}`, missingID), jsonHeaderForTest(), http.StatusBadRequest},
		{"another user's folder", fmt.Sprintf(`{"favorited":true,"folder_id":%d}`, bobFolder.ID), jsonHeaderForTest(), http.StatusBadRequest},
		{"negative folder", `{"favorited":true,"folder_id":-1}`, jsonHeaderForTest(), http.StatusBadRequest},
		{"wrong folder type", `{"favorited":true,"folder_id":"Study"}`, jsonHeaderForTest(), http.StatusBadRequest},
		{"missing favorited", fmt.Sprintf(`{"folder_id":%d}`, study.ID), jsonHeaderForTest(), http.StatusBadRequest},
		{"unknown field", fmt.Sprintf(`{"favorited":true,"folder_id":%d,"extra":1}`, study.ID), jsonHeaderForTest(), http.StatusBadRequest},
		{"malformed", `{`, jsonHeaderForTest(), http.StatusBadRequest},
		{"trailing payload", `{"favorited":true}{"favorited":false}`, jsonHeaderForTest(), http.StatusBadRequest},
		{"not json", `{"favorited":true}`, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"cross origin", fmt.Sprintf(`{"favorited":true,"folder_id":%d}`, study.ID), map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden},
	} {
		t.Run("favorite validation "+tc.name, func(t *testing.T) {
			status, raw := rawFavorite(t, http.MethodPost, "v1", tc.body, tc.header)
			want := testErrInvalidRequest
			if tc.name == "unknown folder" || tc.name == "another user's folder" {
				want = testErrFolderNotFound
			}
			requireJSONErrorForTest(t, raw, status, tc.wantStatus, want)
		})
	}
	// Unfavoriting with an explicit folder id must validate that folder too and
	// must not delete the favorite when validation fails.
	for _, folderID := range []int64{missingID, bobFolder.ID} {
		status, raw := rawFavorite(t, http.MethodPost, "v1", fmt.Sprintf(`{"favorited":false,"folder_id":%d}`, folderID), jsonHeaderForTest())
		requireJSONErrorForTest(t, raw, status, http.StatusBadRequest, testErrFolderNotFound)
	}
	status, state = favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: aliceDefault, FolderName: "Default favorites", Count: 1})

	// Unfavoriting without a folder succeeds and clears folder metadata while
	// reporting the remaining distinct-user count.
	status, body = setFavoriteInFolderForTest(t, env, alice, "v1", false, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", Count: 0})
	status, state = favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", Count: 0})

	// A same-origin write with a matching Origin is accepted and re-adds v1 to
	// Music; Alice is the first user to favorite v1 again, so the count is 1.
	status, raw := rawFavorite(t, http.MethodPost, "v1", fmt.Sprintf(`{"favorited":true,"folder_id":%d}`, music.ID), map[string]string{
		"Content-Type": "application/json", "Origin": env.server.URL,
	})
	if status != http.StatusOK {
		t.Fatalf("same-origin favorite = %d %s", status, raw)
	}
	var sameOrigin favoriteMutationResponseTest
	decodeTestJSON(t, raw, "same-origin favorite", &sameOrigin)
	checkMutation(t, status, sameOrigin, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", Count: 1})

	// Bob favorites v1 in his default folder, then moves it into his own folder.
	status, body = setFavoriteInFolderForTest(t, env, bob, "v1", true, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: bobDefault, FolderName: "Default favorites", Count: 2})
	status, body = setFavoriteInFolderForTest(t, env, bob, "v1", true, &bobFolder.ID)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: bobFolder.ID, FolderName: "Bob Stuff", Count: 2})

	// Carol makes it three distinct users; moving folders never changes the count.
	status, body = setFavoriteInFolderForTest(t, env, carol, "v1", true, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: carolDefault, FolderName: "Default favorites", Count: 3})
	status, body = setFavoriteInFolderForTest(t, env, alice, "v1", true, &study.ID)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", Count: 3})
	status, state = favoriteStateForTest(t, env, bob, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: bobFolder.ID, FolderName: "Bob Stuff", Count: 3})
	status, state = favoriteStateForTest(t, env, carol, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: carolDefault, FolderName: "Default favorites", Count: 3})

	// Bob removes his favorite; Alice's and Carol's remain and the count is 2.
	status, body = setFavoriteInFolderForTest(t, env, bob, "v1", false, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", Count: 2})
	status, state = favoriteStateForTest(t, env, bob, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", Count: 2})
	status, state = favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", Count: 2})
	status, state = favoriteStateForTest(t, env, carol, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: carolDefault, FolderName: "Default favorites", Count: 2})

	// Removing an unnamed favorite with no other users reports a zero count.
	status, body = setFavoriteInFolderForTest(t, env, alice, "v2", false, nil)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v2", Favorited: false, FolderID: 0, FolderName: "", Count: 0})
	status, state = favoriteStateForTest(t, env, alice, "v2")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v2", Favorited: false, FolderID: 0, FolderName: "", Count: 0})

	// The favorites index exposes folders and per-video assignments for the
	// signed-in user only.
	status, index := favoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" {
		t.Fatalf("alice favorites index = %d error=%q", status, index.Error)
	}
	// v1 was removed and re-added, so its new favorite row is newer than the
	// untouched hidden row.
	if index.Count != 2 || strings.Join(index.Favorites, ",") != "v1,hidden" {
		t.Fatalf("alice favorites = %v count=%d, want v1,hidden count=2", index.Favorites, index.Count)
	}
	if index.DefaultID != aliceDefault || len(index.Folders) != 3 || index.Folders[0].ID != aliceDefault {
		t.Fatalf("alice index folders = %+v default=%d", index.Folders, index.DefaultID)
	}
	wantAssignments := map[string]int64{"hidden": study.ID, "v1": study.ID}
	if len(index.Assignments) != len(wantAssignments) {
		t.Fatalf("alice assignments = %v, want %v", index.Assignments, wantAssignments)
	}
	for filename, want := range wantAssignments {
		if index.Assignments[filename] != want {
			t.Fatalf("assignment %s = %d, want %d (all %v)", filename, index.Assignments[filename], want, index.Assignments)
		}
	}
	status, index = favoritesAPIGetForTest(t, env, bob)
	if status != http.StatusOK || index.Count != 0 || len(index.Favorites) != 0 || len(index.Assignments) != 0 || index.DefaultID != bobDefault {
		t.Fatalf("bob favorites index = %+v", index)
	}

	// JSON responses localize the default folder name and error messages using
	// the request language; custom folder names are kept verbatim.
	setClientLangForTest(t, env, alice, "zh")
	status, folders := favoriteFoldersAPIGet(t, env, alice)
	if status != http.StatusOK || len(folders.Folders) != 3 || folders.Folders[0].Name != testErrDefaultFolderZh || !folders.Folders[0].IsDefault {
		t.Fatalf("zh folder list = %+v", folders)
	}
	status, body = setFavoriteInFolderForTest(t, env, alice, "v2", true, &aliceDefault)
	checkMutation(t, status, body, favoriteMutationResponseTest{Filename: "v2", Favorited: true, FolderID: aliceDefault, FolderName: testErrDefaultFolderZh, Count: 1})
	status, state = favoriteStateForTest(t, env, alice, "v2")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v2", Favorited: true, FolderID: aliceDefault, FolderName: testErrDefaultFolderZh, Count: 1})
	status, body = setFavoriteInFolderForTest(t, env, alice, "v1", true, &missingID)
	if status != http.StatusBadRequest || body.Error != testErrFavoriteFolderZh {
		t.Fatalf("zh invalid folder = %d error=%q, want 400 %q", status, body.Error, testErrFavoriteFolderZh)
	}
	status, state = favoriteStateForTest(t, env, alice, "v1")
	checkMutation(t, status, state, favoriteMutationResponseTest{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", Count: 2})
	setClientLangForTest(t, env, alice, "en")
}
