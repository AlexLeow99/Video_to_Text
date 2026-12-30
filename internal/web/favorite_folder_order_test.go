package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// English and Chinese copy for the reorder failure (see i18n.go). Custom
// folder names stay verbatim; only the default folder name is localized.
const (
	folderOrderInvalidForTestEN = "Could not save the folder order. Please refresh and try again."
	folderOrderInvalidForTestZH = "无法保存收藏夹顺序，请刷新后重试。"
	defaultFolderNameForTestZH  = "默认收藏夹"
)

// reorderFavoriteFoldersOrderTest posts a reorder request through the public
// API. A nil ids slice encodes as {"folder_ids":null}, matching an omitted
// list's effect on the server.
func reorderFavoriteFoldersOrderTest(t *testing.T, env *favoritesTestEnv, client *http.Client, ids []int64) (int, favoriteFoldersResponseTest) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"folder_ids": ids})
	if err != nil {
		t.Fatal(err)
	}
	return favoriteFoldersAPIPost(t, env, client, "/api/favorite-folders/reorder", string(body), jsonHeaderForTest())
}

func favoriteFolderOrderIDsFromPayload(folders []favoriteFolderJSONTest) []int64 {
	ids := make([]int64, 0, len(folders))
	for _, folder := range folders {
		ids = append(ids, folder.ID)
	}
	return ids
}

func folderOrderStringsForTest(ids []int64) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, strconv.FormatInt(id, 10))
	}
	return out
}

// requireFavoriteFolderOrderForTest checks the persisted order exposed by
// GET /api/favorite-folders, including that the default folder is first and
// reported as default_id.
func requireFavoriteFolderOrderForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, want []int64) {
	t.Helper()
	status, payload := favoriteFoldersAPIGet(t, env, client)
	if status != http.StatusOK || payload.Error != "" {
		t.Fatalf("GET /api/favorite-folders = %d error=%q", status, payload.Error)
	}
	if got := favoriteFolderOrderIDsFromPayload(payload.Folders); !reflect.DeepEqual(got, want) {
		t.Fatalf("GET /api/favorite-folders order = %v, want %v (folders %+v)", got, want, payload.Folders)
	}
	if len(want) == 0 || payload.DefaultID != want[0] || !payload.Folders[0].IsDefault {
		t.Fatalf("GET /api/favorite-folders default_id = %d, first folder %+v; want default %d first", payload.DefaultID, payload.Folders[0], want[0])
	}
}

// The page helpers below intentionally read only the long-standing hooks that
// the favorites template has always exposed for tabs, manager rows and the
// per-card move select, so the order assertions survive styling/markup tweaks.
func favoriteFolderTabOrderFromPage(t *testing.T, page string) []string {
	t.Helper()
	re := regexp.MustCompile(`\bdata-folder-tab="([^"]+)"`)
	matches := re.FindAllStringSubmatch(page, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

func favoriteFolderManageRowOrderFromPage(t *testing.T, page string) []string {
	t.Helper()
	re := regexp.MustCompile(`\bdata-folder-row="([^"]+)"`)
	matches := re.FindAllStringSubmatch(page, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

// The favorites page renders the folder control as a multi-select trigger
// button (not a <select>) and exposes the membership set on the card as
// data-favorite-folders. The helpers below assert that server-rendered
// contract; the menu itself is built client-side from favoriteFoldersData.

// favoriteCardTagForTest returns the opening <article> tag of one favorite card.
func favoriteCardTagForTest(t *testing.T, page, filename string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<article[^>]*\bdata-favorite-card="` + regexp.QuoteMeta(filename) + `"[^>]*>`)
	tag := re.FindString(page)
	if tag == "" {
		t.Fatalf("favorite card %q not found in page", filename)
	}
	return tag
}

// favoriteCardFoldersFromPage returns the card's data-favorite-folders ids in
// rendered (server display) order.
func favoriteCardFoldersFromPage(t *testing.T, page, filename string) []string {
	t.Helper()
	value := tagAttrForTest(t, favoriteCardTagForTest(t, page, filename), "data-favorite-folders")
	if value == "" {
		return []string{}
	}
	return strings.Split(value, ",")
}

// favoriteCardTriggerTagForTest returns the card's folder trigger button tag.
func favoriteCardTriggerTagForTest(t *testing.T, page, filename string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<button[^>]*\bdata-favorite-folder-trigger="` + regexp.QuoteMeta(filename) + `"[^>]*>`)
	tag := re.FindString(page)
	if tag == "" {
		t.Fatalf("favorite folder trigger for %q not found in page", filename)
	}
	return tag
}

// favoriteCardTriggerTextForTest returns the localized primary folder label
// rendered inside the card's folder trigger.
func favoriteCardTriggerTextForTest(t *testing.T, page, filename string) string {
	t.Helper()
	buttonRe := regexp.MustCompile(`(?s)<button[^>]*\bdata-favorite-folder-trigger="` + regexp.QuoteMeta(filename) + `"[^>]*>.*?</button>`)
	button := buttonRe.FindString(page)
	if button == "" {
		t.Fatalf("favorite folder trigger for %q not found in page", filename)
	}
	textRe := regexp.MustCompile(`(?s)<span[^>]*\bdata-favorite-folder-trigger-text[^>]*>(.*?)</span>`)
	match := textRe.FindStringSubmatch(button)
	if match == nil {
		t.Fatalf("favorite folder trigger text for %q not found in page", filename)
	}
	return strings.TrimSpace(match[1])
}

func TestFavoriteFolderReorderAPIGuestAuthAndRequestValidation(t *testing.T) {
	env := newFavoritesTestEnv(t)
	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Guests are rejected by the reorder route before any body validation.
	for _, tc := range []struct{ name, body, contentType string }{
		{"valid body", `{"folder_ids":[1,2]}`, "application/json"},
		{"malformed body", `{`, "application/json"},
		{"empty body", ``, ""},
	} {
		t.Run("guest "+tc.name, func(t *testing.T) {
			headers := map[string]string{}
			if tc.contentType != "" {
				headers["Content-Type"] = tc.contentType
			}
			resp, raw := env.request(t, guest, http.MethodPost, "/api/favorite-folders/reorder", tc.body, headers)
			requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusUnauthorized, testErrPleaseLogin)
		})
	}

	defaultID := defaultFolderIDForTest(t, env, alice)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	books := createFavoriteFolderForTest(t, env, alice, "Books")
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Folder")
	initialOrder := []int64{defaultID, study.ID, music.ID, books.ID}
	requireFavoriteFolderOrderForTest(t, env, alice, initialOrder)

	bodyFor := func(ids ...int64) string {
		encoded, err := json.Marshal(map[string]any{"folder_ids": ids})
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}

	// Same-origin, content-type and strict JSON failures follow the sibling
	// folder endpoints and never touch the stored order.
	for _, tc := range []struct {
		name       string
		body       string
		headers    map[string]string
		wantStatus int
	}{
		{"cross origin", bodyFor(music.ID, study.ID, books.ID), map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden},
		{"cross origin malformed", `{`, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden},
		{"text/plain", bodyFor(music.ID, study.ID, books.ID), map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"missing content type", bodyFor(music.ID, study.ID, books.ID), map[string]string{}, http.StatusUnsupportedMediaType},
		{"malformed json", `{`, jsonHeaderForTest(), http.StatusBadRequest},
		{"wrong top-level type", `[]`, jsonHeaderForTest(), http.StatusBadRequest},
		{"wrong field type", fmt.Sprintf(`{"folder_ids":"%d,%d,%d"}`, music.ID, study.ID, books.ID), jsonHeaderForTest(), http.StatusBadRequest},
		{"wrong element type", fmt.Sprintf(`{"folder_ids":[%d,"%d",%d]}`, music.ID, study.ID, books.ID), jsonHeaderForTest(), http.StatusBadRequest},
		{"unknown field", fmt.Sprintf(`{"folder_ids":[%d,%d,%d],"extra":1}`, music.ID, study.ID, books.ID), jsonHeaderForTest(), http.StatusBadRequest},
		{"trailing payload", bodyFor(music.ID, study.ID, books.ID) + `{"folder_ids":[]}`, jsonHeaderForTest(), http.StatusBadRequest},
		{"object instead of list", fmt.Sprintf(`{"folder_ids":%d}`, music.ID), jsonHeaderForTest(), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders/reorder", tc.body, tc.headers)
			requireJSONErrorForTest(t, raw, resp.StatusCode, tc.wantStatus, testErrInvalidRequest)
		})
	}
	requireFavoriteFolderOrderForTest(t, env, alice, initialOrder)

	// Valid JSON that does not list exactly the user's custom folders is a
	// localized 400 folder-order error.
	for _, tc := range []struct{ name, body string }{
		{"missing field", `{}`},
		{"null list", `{"folder_ids":null}`},
		{"empty list", `{"folder_ids":[]}`},
		{"missing folder", bodyFor(music.ID, study.ID)},
		{"extra unknown folder", bodyFor(books.ID, study.ID, music.ID, 987654)},
		{"duplicate folder", bodyFor(study.ID, books.ID, books.ID)},
		{"default included", bodyFor(defaultID, books.ID, study.ID)},
		{"foreign folder", bodyFor(bobFolder.ID, books.ID, study.ID)},
		{"non-positive id", bodyFor(0, books.ID, study.ID)},
		{"valid prefix then invalid", bodyFor(books.ID, study.ID, 0)},
	} {
		t.Run("invalid order "+tc.name, func(t *testing.T) {
			resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders/reorder", tc.body, jsonHeaderForTest())
			requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusBadRequest, folderOrderInvalidForTestEN)
		})
	}
	requireFavoriteFolderOrderForTest(t, env, alice, initialOrder)

	// The literal route is not captured by the {id}/rename or {id}/delete
	// patterns: wrong methods are 405, and other folder routes keep working.
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		resp, _ := env.request(t, alice, method, "/api/favorite-folders/reorder", "", nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s /api/favorite-folders/reorder = %d, want 405", method, resp.StatusCode)
		}
	}
	resp, raw := env.request(t, alice, http.MethodPost, "/api/favorite-folders/reorder/rename", `{"name":"Nope"}`, jsonHeaderForTest())
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("reorder/rename unexpectedly succeeded: %s", raw)
	}
	if status, payload := favoriteFoldersAPIGet(t, env, alice); status != http.StatusOK || len(payload.Folders) != 4 || payload.Folders[0].ID != defaultID {
		t.Fatalf("wrong-method/probe requests changed folders: %+v", payload.Folders)
	}

	// A matching Origin passes the same-origin check and returns the refreshed
	// list in the new order with the standard payload shape.
	resp, raw = env.request(t, alice, http.MethodPost, "/api/favorite-folders/reorder",
		bodyFor(books.ID, music.ID, study.ID),
		map[string]string{"Content-Type": "application/json", "Origin": env.server.URL})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin reorder = %d %s", resp.StatusCode, raw)
	}
	var reordered favoriteFoldersResponseTest
	decodeTestJSON(t, raw, "reorder", &reordered)
	wantOrder := []int64{defaultID, books.ID, music.ID, study.ID}
	if reordered.Error != "" || reordered.DefaultID != defaultID || reordered.Folder.ID != 0 {
		t.Fatalf("reorder response = %+v, want no error, default_id %d and no created folder", reordered, defaultID)
	}
	if got := favoriteFolderOrderIDsFromPayload(reordered.Folders); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("reorder response order = %v, want %v", got, wantOrder)
	}
	if reordered.Folders[0].Name != "Default favorites" || !reordered.Folders[0].IsDefault {
		t.Fatalf("reorder response default folder = %+v", reordered.Folders[0])
	}
	for i, wantName := range []string{"Books", "Music", "Study"} {
		if reordered.Folders[i+1].Name != wantName || reordered.Folders[i+1].IsDefault {
			t.Errorf("reorder response folder %d = %+v, want custom %q", i+1, reordered.Folders[i+1], wantName)
		}
	}
	requireFavoriteFolderOrderForTest(t, env, alice, wantOrder)
	status, index := favoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" || index.DefaultID != defaultID || !reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(index.Folders), wantOrder) {
		t.Fatalf("GET /api/favorites after reorder = %d %+v, want order %v default %d", status, index, wantOrder, defaultID)
	}

	// Chinese requests get the localized error and localized default folder
	// name; custom folder names stay verbatim and the order persists.
	setClientLangForTest(t, env, alice, "zh")
	resp, raw = env.request(t, alice, http.MethodPost, "/api/favorite-folders/reorder", `{"folder_ids":[]}`, jsonHeaderForTest())
	requireJSONErrorForTest(t, raw, resp.StatusCode, http.StatusBadRequest, folderOrderInvalidForTestZH)

	status, zhReordered := reorderFavoriteFoldersOrderTest(t, env, alice, []int64{music.ID, study.ID, books.ID})
	zhOrder := []int64{defaultID, music.ID, study.ID, books.ID}
	if status != http.StatusOK || zhReordered.Error != "" || zhReordered.DefaultID != defaultID {
		t.Fatalf("zh reorder = %d %+v", status, zhReordered)
	}
	if got := favoriteFolderOrderIDsFromPayload(zhReordered.Folders); !reflect.DeepEqual(got, zhOrder) {
		t.Fatalf("zh reorder order = %v, want %v", got, zhOrder)
	}
	if zhReordered.Folders[0].Name != defaultFolderNameForTestZH || !zhReordered.Folders[0].IsDefault {
		t.Fatalf("zh reorder default folder = %+v, want localized default first", zhReordered.Folders[0])
	}
	if zhReordered.Folders[1].Name != "Music" || zhReordered.Folders[2].Name != "Study" || zhReordered.Folders[3].Name != "Books" {
		t.Fatalf("zh reorder custom names = %+v, want verbatim Music, Study, Books", zhReordered.Folders[1:])
	}

	// Back in English, the GET payload localizes the default name again while
	// the persisted order and default_id stay stable.
	setClientLangForTest(t, env, alice, "en")
	requireFavoriteFolderOrderForTest(t, env, alice, zhOrder)
	_, enList := favoriteFoldersAPIGet(t, env, alice)
	if enList.Folders[0].Name != "Default favorites" {
		t.Fatalf("en default folder name after zh reorder = %q", enList.Folders[0].Name)
	}
}

func TestFavoriteFolderReorderAPIPersistsAndRespectsOwnership(t *testing.T) {
	env := newFavoritesTestEnv(t)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	books := createFavoriteFolderForTest(t, env, alice, "Books")
	later := createFavoriteFolderForTest(t, env, alice, "Later")
	bobDefault := defaultFolderIDForTest(t, env, bob)
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Folder")

	requireFavoriteFolderOrderForTest(t, env, alice, []int64{aliceDefault, study.ID, music.ID, books.ID, later.ID})
	requireFavoriteFolderOrderForTest(t, env, bob, []int64{bobDefault, bobFolder.ID})

	// Reorder returns the new order and default_id; GET persists it.
	aliceOrder := []int64{aliceDefault, later.ID, books.ID, study.ID, music.ID}
	status, reordered := reorderFavoriteFoldersOrderTest(t, env, alice, []int64{later.ID, books.ID, study.ID, music.ID})
	if status != http.StatusOK || reordered.Error != "" || reordered.DefaultID != aliceDefault {
		t.Fatalf("reorder alice = %d %+v", status, reordered)
	}
	if got := favoriteFolderOrderIDsFromPayload(reordered.Folders); !reflect.DeepEqual(got, aliceOrder) {
		t.Fatalf("reorder alice order = %v, want %v", got, aliceOrder)
	}
	requireFavoriteFolderOrderForTest(t, env, alice, aliceOrder)

	// The favorites index used by client-side refreshes reports the same order.
	status, index := favoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" || index.DefaultID != aliceDefault || !reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(index.Folders), aliceOrder) {
		t.Fatalf("GET /api/favorites after reorder = %d %+v, want order %v default %d", status, index, aliceOrder, aliceDefault)
	}

	// Rename keeps the folder's slot.
	status, renamed := renameFavoriteFolderForTest(t, env, alice, later.ID, "Later Renamed")
	if status != http.StatusOK || renamed.Error != "" || !reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(renamed.Folders), aliceOrder) {
		t.Fatalf("rename after reorder = %d %+v, want order %v", status, renamed, aliceOrder)
	}
	if renamed.Folders[1].ID != later.ID || renamed.Folders[1].Name != "Later Renamed" {
		t.Fatalf("renamed folder payload = %+v, want Later Renamed in slot 1", renamed.Folders)
	}
	requireFavoriteFolderOrderForTest(t, env, alice, aliceOrder)

	// Delete keeps the remaining relative order.
	afterDelete := []int64{aliceDefault, later.ID, study.ID, music.ID}
	status, deleted := deleteFavoriteFolderForTest(t, env, alice, books.ID)
	if status != http.StatusOK || deleted.Error != "" || !reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(deleted.Folders), afterDelete) {
		t.Fatalf("delete after reorder = %d %+v, want order %v", status, deleted, afterDelete)
	}
	requireFavoriteFolderOrderForTest(t, env, alice, afterDelete)

	// A folder created after a reorder is appended at the end.
	fresh := createFavoriteFolderForTest(t, env, alice, "Fresh")
	afterCreate := []int64{aliceDefault, later.ID, study.ID, music.ID, fresh.ID}
	requireFavoriteFolderOrderForTest(t, env, alice, afterCreate)

	// A second reorder after delete+create persists again.
	finalOrder := []int64{aliceDefault, fresh.ID, music.ID, study.ID, later.ID}
	status, reordered = reorderFavoriteFoldersOrderTest(t, env, alice, []int64{fresh.ID, music.ID, study.ID, later.ID})
	if status != http.StatusOK || reordered.Error != "" || reordered.DefaultID != aliceDefault ||
		!reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(reordered.Folders), finalOrder) {
		t.Fatalf("second reorder = %d %+v, want order %v", status, reordered, finalOrder)
	}
	requireFavoriteFolderOrderForTest(t, env, alice, finalOrder)

	// Foreign, default, duplicate, missing and non-positive ids are rejected
	// for both users without touching either stored order.
	for _, tc := range []struct {
		name   string
		client *http.Client
		ids    []int64
	}{
		{"bob with alice folder", bob, []int64{study.ID}},
		{"bob with own and alice folder", bob, []int64{bobFolder.ID, study.ID}},
		{"bob with all alice folders", bob, []int64{fresh.ID, music.ID, study.ID, later.ID}},
		{"alice with bob folder", alice, []int64{fresh.ID, music.ID, bobFolder.ID, later.ID}},
		{"alice including default", alice, []int64{aliceDefault, fresh.ID, music.ID, study.ID, later.ID}},
		{"alice with duplicate", alice, []int64{fresh.ID, music.ID, music.ID, later.ID}},
		{"alice missing folder", alice, []int64{fresh.ID, music.ID, study.ID}},
		{"alice non-positive", alice, []int64{0, music.ID, study.ID, later.ID}},
		{"alice empty", alice, []int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, payload := reorderFavoriteFoldersOrderTest(t, env, tc.client, tc.ids)
			if status != http.StatusBadRequest || payload.Error != folderOrderInvalidForTestEN {
				t.Fatalf("reorder = %d error=%q, want 400 %q", status, payload.Error, folderOrderInvalidForTestEN)
			}
		})
	}
	requireFavoriteFolderOrderForTest(t, env, alice, finalOrder)
	requireFavoriteFolderOrderForTest(t, env, bob, []int64{bobDefault, bobFolder.ID})

	// Bob can reorder his own single custom folder; alice's order is untouched.
	status, bobReordered := reorderFavoriteFoldersOrderTest(t, env, bob, []int64{bobFolder.ID})
	if status != http.StatusOK || bobReordered.Error != "" || bobReordered.DefaultID != bobDefault ||
		!reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(bobReordered.Folders), []int64{bobDefault, bobFolder.ID}) {
		t.Fatalf("bob reorder = %d %+v", status, bobReordered)
	}
	requireFavoriteFolderOrderForTest(t, env, bob, []int64{bobDefault, bobFolder.ID})
	requireFavoriteFolderOrderForTest(t, env, alice, finalOrder)
}

func TestFavoritesPageRendersPersistedFolderOrder(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "alpha", "Alpha Video", "alice", true, true)
	seedFavoriteUpload(t, "beta", "Beta Video", "bob", true, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	books := createFavoriteFolderForTest(t, env, alice, "Books")
	bobDefault := defaultFolderIDForTest(t, env, bob)
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Folder")

	// Both users have one favorite so the page renders a folder select per card.
	for _, tc := range []struct {
		client   *http.Client
		filename string
		folderID int64
	}{
		{alice, "alpha", study.ID},
		{bob, "beta", bobFolder.ID},
	} {
		status, mutation := setFavoriteInFolderForTest(t, env, tc.client, tc.filename, true, &tc.folderID)
		if status != http.StatusOK || mutation.Error != "" || mutation.FolderID != tc.folderID || !mutation.Favorited {
			t.Fatalf("favorite %s = %d %+v, want folder %d", tc.filename, status, mutation, tc.folderID)
		}
	}

	// Persist Books, Study, Music for alice.
	status, reordered := reorderFavoriteFoldersOrderTest(t, env, alice, []int64{books.ID, study.ID, music.ID})
	if status != http.StatusOK || reordered.Error != "" {
		t.Fatalf("reorder alice = %d %+v", status, reordered)
	}
	aliceOrder := []int64{aliceDefault, books.ID, study.ID, music.ID}
	aliceOrderStrings := folderOrderStringsForTest(aliceOrder)
	requireFavoriteFolderOrderForTest(t, env, alice, aliceOrder)

	resp, page := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /favorites = %d", resp.StatusCode)
	}

	// Folder tabs: "All" first, then the default and custom folders in the
	// persisted order.
	wantTabs := append([]string{"all"}, aliceOrderStrings...)
	if got := favoriteFolderTabOrderFromPage(t, page); !reflect.DeepEqual(got, wantTabs) {
		t.Fatalf("folder tabs order = %v, want %v", got, wantTabs)
	}
	// Folder manager rows use the same persisted order (default row first).
	if got := favoriteFolderManageRowOrderFromPage(t, page); !reflect.DeepEqual(got, aliceOrderStrings) {
		t.Fatalf("folder manager row order = %v, want %v", got, aliceOrderStrings)
	}
	// The card's multi-folder control reflects the favorite's actual primary
	// folder and full membership set; the menu is built client-side from
	// favoriteFoldersData, whose persisted order is asserted here and below.
	alphaCard := favoriteCardTagForTest(t, page, "alpha")
	if got := tagAttrForTest(t, alphaCard, "data-favorite-folder"); got != strconv.FormatInt(study.ID, 10) {
		t.Fatalf("alpha card primary folder = %q, want Study %d", got, study.ID)
	}
	if got := favoriteCardFoldersFromPage(t, page, "alpha"); !reflect.DeepEqual(got, []string{strconv.FormatInt(study.ID, 10)}) {
		t.Fatalf("alpha card membership set = %v, want [%d]", got, study.ID)
	}
	alphaTrigger := favoriteCardTriggerTagForTest(t, page, "alpha")
	if tagAttrForTest(t, alphaTrigger, "data-favorite-folder-trigger-title") != "Alpha Video" ||
		tagAttrForTest(t, alphaTrigger, "aria-haspopup") != "menu" ||
		tagAttrForTest(t, alphaTrigger, "aria-expanded") != "false" ||
		!strings.Contains(alphaTrigger, `id="favoriteFolderTrigger-alpha"`) {
		t.Fatalf("alpha folder trigger attributes are wrong: %q", alphaTrigger)
	}
	if got := favoriteCardTriggerTextForTest(t, page, "alpha"); got != "Study" {
		t.Fatalf("alpha folder trigger text = %q, want Study", got)
	}
	// The embedded JSON that drives client-side tabs/manager/menus matches.
	wantFolders := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "Default favorites", IsDefault: true},
		{ID: books.ID, Name: "Books", IsDefault: false},
		{ID: study.ID, Name: "Study", IsDefault: false},
		{ID: music.ID, Name: "Music", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, page); !reflect.DeepEqual(got, wantFolders) {
		t.Fatalf("alice favoriteFoldersData = %+v, want %+v", got, wantFolders)
	}
	// The JSON index used for client refreshes agrees with the rendered page.
	status, index := favoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" || index.DefaultID != aliceDefault ||
		!reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(index.Folders), aliceOrder) ||
		index.Assignments["alpha"] != study.ID {
		t.Fatalf("alice /api/favorites = %d %+v, want order %v assignment alpha=%d", status, index, aliceOrder, study.ID)
	}

	// Renaming keeps the slot and the page reflects the new name in place.
	status, renamed := renameFavoriteFolderForTest(t, env, alice, books.ID, "Reading")
	if status != http.StatusOK || renamed.Error != "" || !reflect.DeepEqual(favoriteFolderOrderIDsFromPayload(renamed.Folders), aliceOrder) {
		t.Fatalf("rename Books = %d %+v, want order %v", status, renamed, aliceOrder)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /favorites after rename = %d", resp.StatusCode)
	}
	if got := favoriteFolderTabOrderFromPage(t, page); !reflect.DeepEqual(got, wantTabs) {
		t.Fatalf("folder tabs after rename = %v, want %v (same slot)", got, wantTabs)
	}
	wantRenamed := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "Default favorites", IsDefault: true},
		{ID: books.ID, Name: "Reading", IsDefault: false},
		{ID: study.ID, Name: "Study", IsDefault: false},
		{ID: music.ID, Name: "Music", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, page); !reflect.DeepEqual(got, wantRenamed) {
		t.Fatalf("favoriteFoldersData after rename = %+v, want %+v", got, wantRenamed)
	}
	if !strings.Contains(page, `<span class="folder-tab-name">Reading</span>`) {
		t.Fatalf("renamed folder Reading missing from page tabs")
	}

	// Deleting a folder removes its tab/row/option while preserving the order
	// of the remaining folders.
	status, deleted := deleteFavoriteFolderForTest(t, env, alice, books.ID)
	if status != http.StatusOK || deleted.Error != "" {
		t.Fatalf("delete Reading = %d %+v", status, deleted)
	}
	afterDelete := []int64{aliceDefault, study.ID, music.ID}
	afterDeleteStrings := folderOrderStringsForTest(afterDelete)
	requireFavoriteFolderOrderForTest(t, env, alice, afterDelete)
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /favorites after delete = %d", resp.StatusCode)
	}
	if got := favoriteFolderTabOrderFromPage(t, page); !reflect.DeepEqual(got, append([]string{"all"}, afterDeleteStrings...)) {
		t.Fatalf("folder tabs after delete = %v, want all + %v", got, afterDeleteStrings)
	}
	if got := favoriteFolderManageRowOrderFromPage(t, page); !reflect.DeepEqual(got, afterDeleteStrings) {
		t.Fatalf("folder manager rows after delete = %v, want %v", got, afterDeleteStrings)
	}
	if got := favoriteCardFoldersFromPage(t, page, "alpha"); !reflect.DeepEqual(got, []string{strconv.FormatInt(study.ID, 10)}) {
		t.Fatalf("alpha card membership set after delete = %v, want [%d]", got, study.ID)
	}
	if strings.Contains(page, `data-folder-tab="`+strconv.FormatInt(books.ID, 10)+`"`) || strings.Contains(page, `data-folder-row="`+strconv.FormatInt(books.ID, 10)+`"`) {
		t.Fatalf("deleted folder %d is still rendered", books.ID)
	}

	// Creating a folder after a reorder appends it at the end on the page too.
	later := createFavoriteFolderForTest(t, env, alice, "Later")
	wantAfterCreate := append(append([]int64{}, afterDelete...), later.ID)
	wantAfterCreateStrings := folderOrderStringsForTest(wantAfterCreate)
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /favorites after create = %d", resp.StatusCode)
	}
	if got := favoriteFolderTabOrderFromPage(t, page); !reflect.DeepEqual(got, append([]string{"all"}, wantAfterCreateStrings...)) {
		t.Fatalf("folder tabs after create = %v, want all + %v", got, wantAfterCreateStrings)
	}
	if got := favoriteFolderManageRowOrderFromPage(t, page); !reflect.DeepEqual(got, wantAfterCreateStrings) {
		t.Fatalf("folder manager rows after create = %v, want %v", got, wantAfterCreateStrings)
	}
	if got := favoriteCardFoldersFromPage(t, page, "alpha"); !reflect.DeepEqual(got, []string{strconv.FormatInt(study.ID, 10)}) {
		t.Fatalf("alpha card membership set after create = %v, want [%d]", got, study.ID)
	}
	if got := favoriteCardTriggerTextForTest(t, page, "alpha"); got != "Study" {
		t.Fatalf("alpha folder trigger text after create = %q, want Study", got)
	}

	// Bob's page only shows Bob's folders, pinned default first, and is
	// unaffected by alice's reorder.
	resp, bobPage := env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /favorites (bob) = %d", resp.StatusCode)
	}
	bobOrder := []int64{bobDefault, bobFolder.ID}
	bobOrderStrings := folderOrderStringsForTest(bobOrder)
	if got := favoriteFolderTabOrderFromPage(t, bobPage); !reflect.DeepEqual(got, append([]string{"all"}, bobOrderStrings...)) {
		t.Fatalf("bob folder tabs = %v, want all + %v", got, bobOrderStrings)
	}
	if got := favoriteFolderManageRowOrderFromPage(t, bobPage); !reflect.DeepEqual(got, bobOrderStrings) {
		t.Fatalf("bob folder manager rows = %v, want %v", got, bobOrderStrings)
	}
	if got := favoriteCardFoldersFromPage(t, bobPage, "beta"); !reflect.DeepEqual(got, []string{strconv.FormatInt(bobFolder.ID, 10)}) {
		t.Fatalf("bob card membership set = %v, want [%d]", got, bobFolder.ID)
	}
	if got := favoriteCardTriggerTextForTest(t, bobPage, "beta"); got != "Bob Folder" {
		t.Fatalf("bob folder trigger text = %q, want Bob Folder", got)
	}
	wantBobFolders := []favoriteFolderJSONTest{
		{ID: bobDefault, Name: "Default favorites", IsDefault: true},
		{ID: bobFolder.ID, Name: "Bob Folder", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, bobPage); !reflect.DeepEqual(got, wantBobFolders) {
		t.Fatalf("bob favoriteFoldersData = %+v, want %+v", got, wantBobFolders)
	}
	for _, name := range []string{"Study", "Music", "Later", "Reading"} {
		if strings.Contains(bobPage, ">"+name+"<") {
			t.Fatalf("bob's favorites page must not expose alice's folder %q", name)
		}
	}
}
