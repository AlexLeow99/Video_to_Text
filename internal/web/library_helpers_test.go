package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Shared response shapes and helpers for the favorites folder, watch-later and
// video quality tests. They decode into typed structs so every new JSON field
// is checked with its real JSON type instead of float64 map assertions.

type favoriteFolderJSONTest struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
}

type favoriteFoldersResponseTest struct {
	Folder    favoriteFolderJSONTest   `json:"folder"`
	Folders   []favoriteFolderJSONTest `json:"folders"`
	DefaultID int64                    `json:"default_id"`
	Error     string                   `json:"error"`
}

type favoriteMutationResponseTest struct {
	Filename   string `json:"filename"`
	Favorited  bool   `json:"favorited"`
	FolderID   int64  `json:"folder_id"`
	FolderName string `json:"folder_name"`
	Count      int    `json:"count"`
	Error      string `json:"error"`
}

type favoritesIndexResponseTest struct {
	Favorites   []string                 `json:"favorites"`
	Count       int                      `json:"count"`
	Folders     []favoriteFolderJSONTest `json:"folders"`
	Assignments map[string]int64         `json:"assignments"`
	DefaultID   int64                    `json:"default_id"`
	Error       string                   `json:"error"`
}

type watchLaterMutationResponseTest struct {
	Filename   string `json:"filename"`
	WatchLater bool   `json:"watchLater"`
	Error      string `json:"error"`
}

type watchLaterListResponseTest struct {
	WatchLater []string `json:"watchLater"`
	Count      int      `json:"count"`
	Error      string   `json:"error"`
}

func jsonHeaderForTest() map[string]string {
	return map[string]string{"Content-Type": "application/json"}
}

func decodeTestJSON(t *testing.T, raw, what string, dst any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		t.Fatalf("decode %s JSON %q: %v", what, raw, err)
	}
}

func requireJSONErrorForTest(t *testing.T, raw string, status, wantStatus int, wantError string) {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("status = %d body %q, want %d", status, raw, wantStatus)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("decode error response %q: %v", raw, err)
	}
	if body.Error != wantError {
		t.Fatalf("error = %q, want %q (body %q)", body.Error, wantError, raw)
	}
}

func setClientLangForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, lang string) {
	t.Helper()
	u, err := url.Parse(env.server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	client.Jar.SetCookies(u, []*http.Cookie{{Name: "lang", Value: lang, Path: "/"}})
}

// ------------------------------------------------------------ folders API

func favoriteFoldersAPIGet(t *testing.T, env *favoritesTestEnv, client *http.Client) (int, favoriteFoldersResponseTest) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodGet, "/api/favorite-folders", "", nil)
	var out favoriteFoldersResponseTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "favorite folders", &out)
	}
	return resp.StatusCode, out
}

func favoriteFoldersAPIPost(t *testing.T, env *favoritesTestEnv, client *http.Client, path, body string, headers map[string]string) (int, favoriteFoldersResponseTest) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodPost, path, body, headers)
	var out favoriteFoldersResponseTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "favorite folder", &out)
	}
	return resp.StatusCode, out
}

func defaultFolderIDForTest(t *testing.T, env *favoritesTestEnv, client *http.Client) int64 {
	t.Helper()
	status, payload := favoriteFoldersAPIGet(t, env, client)
	if status != http.StatusOK {
		t.Fatalf("GET /api/favorite-folders = %d (%s)", status, payload.Error)
	}
	if payload.DefaultID <= 0 || len(payload.Folders) == 0 {
		t.Fatalf("favorite folders payload has no default: %+v", payload)
	}
	if payload.Folders[0].ID != payload.DefaultID || !payload.Folders[0].IsDefault {
		t.Fatalf("default folder must be listed first and flagged: %+v", payload)
	}
	return payload.DefaultID
}

func createFavoriteFolderForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, name string) favoriteFolderJSONTest {
	t.Helper()
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		t.Fatal(err)
	}
	status, payload := favoriteFoldersAPIPost(t, env, client, "/api/favorite-folders", string(body), jsonHeaderForTest())
	if status != http.StatusOK || payload.Error != "" {
		t.Fatalf("create folder %q = %d error=%q", name, status, payload.Error)
	}
	if want := strings.TrimSpace(name); payload.Folder.ID <= 0 || payload.Folder.IsDefault || payload.Folder.Name != want {
		t.Fatalf("create folder %q returned unexpected folder %+v", name, payload.Folder)
	}
	return payload.Folder
}

func renameFavoriteFolderForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, folderID int64, name string) (int, favoriteFoldersResponseTest) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		t.Fatal(err)
	}
	return favoriteFoldersAPIPost(t, env, client, "/api/favorite-folders/"+strconv.FormatInt(folderID, 10)+"/rename", string(body), jsonHeaderForTest())
}

func deleteFavoriteFolderForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, folderID int64) (int, favoriteFoldersResponseTest) {
	t.Helper()
	return favoriteFoldersAPIPost(t, env, client, "/api/favorite-folders/"+strconv.FormatInt(folderID, 10)+"/delete", "", nil)
}

// ------------------------------------------------------------ favorite API

func favoriteMutationRequestForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, method, filename string, payload any) (int, favoriteMutationResponseTest) {
	t.Helper()
	body := ""
	headers := map[string]string{}
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = string(encoded)
	}
	if method == http.MethodPost {
		headers["Content-Type"] = "application/json"
	}
	resp, raw := env.request(t, client, method, "/api/videos/"+url.PathEscape(filename)+"/favorite", body, headers)
	var out favoriteMutationResponseTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "favorite mutation", &out)
	}
	return resp.StatusCode, out
}

func setFavoriteInFolderForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, favorited bool, folderID *int64) (int, favoriteMutationResponseTest) {
	t.Helper()
	payload := map[string]any{"favorited": favorited}
	if folderID != nil {
		payload["folder_id"] = *folderID
	}
	return favoriteMutationRequestForTest(t, env, client, http.MethodPost, filename, payload)
}

func favoriteStateForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string) (int, favoriteMutationResponseTest) {
	t.Helper()
	return favoriteMutationRequestForTest(t, env, client, http.MethodGet, filename, nil)
}

func favoritesAPIGetForTest(t *testing.T, env *favoritesTestEnv, client *http.Client) (int, favoritesIndexResponseTest) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodGet, "/api/favorites", "", nil)
	var out favoritesIndexResponseTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "favorites index", &out)
	}
	return resp.StatusCode, out
}

// ------------------------------------------------------------ watch later API

func watchLaterMutationRequestForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, method, filename string, payload any) (int, watchLaterMutationResponseTest) {
	t.Helper()
	body := ""
	headers := map[string]string{}
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = string(encoded)
	}
	if method == http.MethodPost {
		headers["Content-Type"] = "application/json"
	}
	resp, raw := env.request(t, client, method, "/api/videos/"+url.PathEscape(filename)+"/watch-later", body, headers)
	var out watchLaterMutationResponseTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "watch later mutation", &out)
	}
	return resp.StatusCode, out
}

func setWatchLaterForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, saved bool) (int, watchLaterMutationResponseTest) {
	t.Helper()
	return watchLaterMutationRequestForTest(t, env, client, http.MethodPost, filename, map[string]any{"watchLater": saved})
}

func watchLaterStateForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string) (int, watchLaterMutationResponseTest) {
	t.Helper()
	return watchLaterMutationRequestForTest(t, env, client, http.MethodGet, filename, nil)
}

func watchLaterListForTest(t *testing.T, env *favoritesTestEnv, client *http.Client) (int, []string, int) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodGet, "/api/watch-later", "", nil)
	var out watchLaterListResponseTest
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "watch later list", &out)
	}
	return resp.StatusCode, out.WatchLater, out.Count
}

// ------------------------------------------------------------ HTML assertions

func elementTagByID(t *testing.T, page, id string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<[a-zA-Z][^>]*\bid="` + regexp.QuoteMeta(id) + `"[^>]*>`)
	tag := re.FindString(page)
	if tag == "" {
		t.Fatalf("element #%s not found", id)
	}
	return tag
}

func tagAttrForTest(t *testing.T, tag, attr string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)\b` + regexp.QuoteMeta(attr) + `="([^"]*)"`)
	match := re.FindStringSubmatch(tag)
	if match == nil {
		t.Fatalf("attribute %s not found in tag %q", attr, tag)
	}
	return match[1]
}

func tagHasHiddenForTest(t *testing.T, page, id string) bool {
	t.Helper()
	tag := elementTagByID(t, page, id)
	return regexp.MustCompile(`\shidden(\s|>)`).MatchString(tag)
}

func favoriteButtonTagForTest(t *testing.T, page string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<button[^>]*\bid="favoriteBtn"[^>]*>`)
	tag := re.FindString(page)
	if tag == "" {
		t.Fatalf("player favorite button #favoriteBtn not found")
	}
	return tag
}

func playerFavoriteLabelForTest(t *testing.T, page string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<span data-favorite-label>(.*?)</span>`)
	match := re.FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("player [data-favorite-label] not found")
	}
	return strings.TrimSpace(match[1])
}

func playerFavoriteCountForTest(t *testing.T, page, filename string) (int, string) {
	t.Helper()
	tagRe := regexp.MustCompile(`(?s)<span[^>]*\bdata-favorite-count-filename="` + regexp.QuoteMeta(filename) + `"[^>]*>`)
	tag := tagRe.FindString(page)
	if tag == "" {
		t.Fatalf("player count span for %s not found", filename)
	}
	aria := tagAttrForTest(t, tag, "aria-label")
	valueRe := regexp.MustCompile(`(?s)data-favorite-count-filename="` + regexp.QuoteMeta(filename) + `"[^>]*>(\d+)</span>`)
	match := valueRe.FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("player favorite count value for %s not found", filename)
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatalf("player favorite count for %s = %q: %v", filename, match[1], err)
	}
	return value, aria
}

func favoriteFoldersDataFromPageForTest(t *testing.T, page string) []favoriteFolderJSONTest {
	t.Helper()
	const marker = `<script type="application/json" id="favoriteFoldersData">`
	start := strings.Index(page, marker)
	if start < 0 {
		t.Fatalf("favoriteFoldersData script not found in page")
	}
	rest := page[start+len(marker):]
	end := strings.Index(rest, "</script>")
	if end < 0 {
		t.Fatalf("favoriteFoldersData script is not closed")
	}
	raw := strings.TrimSpace(rest[:end])
	var folders []favoriteFolderJSONTest
	if err := json.Unmarshal([]byte(raw), &folders); err != nil {
		t.Fatalf("decode favoriteFoldersData %q: %v", raw, err)
	}
	return folders
}

func indexWatchLaterButtonTagForTest(t *testing.T, page, filename string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<button[^>]*\bdata-watch-later-filename="` + regexp.QuoteMeta(filename) + `"[^>]*>`)
	tag := re.FindString(page)
	if tag == "" {
		t.Fatalf("index watch-later button for %s not found", filename)
	}
	return tag
}

func indexFavoriteCountForTest(t *testing.T, page, filename string) (int, string) {
	t.Helper()
	tagRe := regexp.MustCompile(`(?s)<span[^>]*\bdata-favorite-count-filename="` + regexp.QuoteMeta(filename) + `"[^>]*>`)
	tag := tagRe.FindString(page)
	if tag == "" {
		t.Fatalf("index favorite count span for %s not found", filename)
	}
	aria := tagAttrForTest(t, tag, "aria-label")
	valueRe := regexp.MustCompile(`(?s)data-favorite-count-filename="` + regexp.QuoteMeta(filename) + `"[^>]*>.*?<span aria-hidden="true">(\d+)</span>`)
	match := valueRe.FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("index favorite count value for %s not found", filename)
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatalf("index favorite count for %s = %q: %v", filename, match[1], err)
	}
	return value, aria
}

func watchLaterCardOrderForTest(t *testing.T, page string) []string {
	t.Helper()
	return cardOrderForTest(t, page, "data-watch-later-card")
}

func favoriteCardOrderForTest(t *testing.T, page string) []string {
	t.Helper()
	return cardOrderForTest(t, page, "data-favorite-card")
}

func cardOrderForTest(t *testing.T, page, attr string) []string {
	t.Helper()
	re := regexp.MustCompile(`\b` + regexp.QuoteMeta(attr) + `="([^"]+)"`)
	matches := re.FindAllStringSubmatch(page, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

func favoriteFolderCountValueForTest(t *testing.T, page, folderID string) int {
	t.Helper()
	re := regexp.MustCompile(`data-folder-count="` + regexp.QuoteMeta(folderID) + `"[^>]*>\s*(\d+)\s*<`)
	match := re.FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("folder count for %s not found", folderID)
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatalf("folder count for %s = %q: %v", folderID, match[1], err)
	}
	return value
}

func folderTabTagForTest(t *testing.T, page, tab string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<button[^>]*\bdata-folder-tab="` + regexp.QuoteMeta(tab) + `"[^>]*>`)
	tag := re.FindString(page)
	if tag == "" {
		t.Fatalf("folder tab %q not found", tab)
	}
	return tag
}

func folderManageRowForTest(t *testing.T, page, folderID string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<div[^>]*\bdata-folder-row="` + regexp.QuoteMeta(folderID) + `"[^>]*>(.*?)</div>`)
	match := re.FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("folder manage row for %s not found", folderID)
	}
	return match[1]
}
